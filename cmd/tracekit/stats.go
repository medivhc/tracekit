package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
)

type statsResult struct {
	Segments     int              `json:"segments"`
	Events       int64            `json:"events"`
	Bytes        int64            `json:"bytes"`
	Truncated    int64            `json:"truncated"`
	FromNS       int64            `json:"from_ns"`
	ToNS         int64            `json:"to_ns"`
	Levels       map[string]int64 `json:"levels"`
	EventsByName map[string]int64 `json:"events_by_name"`
	By           string           `json:"by,omitempty"`
	Groups       map[string]int64 `json:"groups,omitempty"`
}

func runStats(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o filterOptions
	addSourceFlags(fs, &o)
	addFilterFlags(fs, &o)
	fs.StringVar(&o.index, "index", "", `segment index path ("auto" = <dir>/.tracekit-index.json)`)
	by := fs.String("by", "", "group by level|event|span|trace|parent|kv:KEY|none")
	top := fs.Int("top", 10, "limit event/group rows (0 = all)")
	asJSON := fs.Bool("json", false, "emit one JSON object")
	var outOpts outputOptions
	addOutputFlags(fs, &outOpts)
	if stop, err := parseSubcommand(fs, args); err != nil {
		return err
	} else if stop {
		return nil
	}
	o.files = append(o.files, fs.Args()...)

	groupBy, err := normalizeStatsBy(*by)
	if err != nil {
		return err
	}
	if err := outOpts.validate(); err != nil {
		return err
	}

	f, err := o.queryFilter()
	if err != nil {
		return err
	}
	if err := o.attachIndex(&f); err != nil {
		return err
	}
	if err := validateQuerySources(f); err != nil {
		return err
	}

	files, err := tracekit.Files(f)
	if err != nil {
		return err
	}
	// An existing but empty directory is a valid "no data yet" result, just
	// like `query`; a missing --dir/--file is rejected above.

	res := statsResult{
		Segments:     len(files),
		Levels:       make(map[string]int64),
		EventsByName: make(map[string]int64),
	}
	for _, name := range files {
		info, err := statFile(name)
		if err != nil {
			return err
		}
		res.Bytes += info
	}
	groups := make(map[string]int64)
	err = tracekit.Scan(f, func(ev tracekit.Event) error {
		res.Events++
		res.Levels[ev.Level.String()]++
		res.EventsByName[ev.Name]++
		if ev.Truncated {
			res.Truncated++
		}
		if ev.TimeNS != 0 {
			if res.FromNS == 0 || ev.TimeNS < res.FromNS {
				res.FromNS = ev.TimeNS
			}
			if ev.TimeNS > res.ToNS {
				res.ToNS = ev.TimeNS
			}
		}
		if statsGroupDimension(groupBy) {
			// Same renderer as `query --agg --group-by`, so id/kv group keys
			// stay byte-identical between the two summaries.
			groups[groupKey(ev, groupBy)]++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if statsGroupDimension(groupBy) {
		res.By = groupBy
		res.Groups = topGroups(groups, *top)
	}
	res.EventsByName = topGroups(res.EventsByName, *top)

	sink, err := openOutput(stdout, outOpts)
	if err != nil {
		return err
	}
	defer sink.Abort()
	w := sink.Writer()
	if *asJSON {
		enc := json.NewEncoder(w)
		if err := enc.Encode(&res); err != nil {
			return err
		}
	} else if err := printStats(w, &res, groupBy, *top); err != nil {
		return err
	}
	return sink.Commit()
}

// normalizeStatsBy validates the `stats --by` dimension and returns its
// canonical spelling. Built-in dimensions keep their historical names; the
// id and kv dimensions accepted by `query --agg --group-by` (parent, kv:KEY)
// are also valid here so the two summaries cannot drift apart.
func normalizeStatsBy(by string) (string, error) {
	by = strings.TrimSpace(by)
	switch by {
	case "", "level", "event", "span", "trace", "parent", "none":
		return by, nil
	}
	if strings.HasPrefix(by, "kv:") {
		key := strings.TrimSpace(strings.TrimPrefix(by, "kv:"))
		if key == "" {
			return "", fmt.Errorf("unknown --by %s (want level|event|span|trace|parent|kv:KEY|none)", quoteDiag(by))
		}
		return "kv:" + key, nil
	}
	return "", fmt.Errorf("unknown --by %s (want level|event|span|trace|parent|kv:KEY|none)", quoteDiag(by))
}

// statsGroupDimension reports whether by selects an extra group row beyond the
// level/event distributions. level, event and none keep their existing rows.
func statsGroupDimension(by string) bool {
	switch by {
	case "span", "trace", "parent":
		return true
	}
	return strings.HasPrefix(by, "kv:")
}

func printStats(w io.Writer, res *statsResult, by string, top int) error {
	if _, err := fmt.Fprintf(w, "segments\t%d\n", res.Segments); err != nil {
		return err
	}
	fmt.Fprintf(w, "events\t%d\n", res.Events)
	fmt.Fprintf(w, "bytes\t%d\n", res.Bytes)
	fmt.Fprintf(w, "range\t%s\n", statsRange(res.FromNS, res.ToNS))
	fmt.Fprintf(w, "truncated\t%d\n", res.Truncated)

	if by == "" || by == "level" {
		fmt.Fprintf(w, "level\t%s\n", formatCounts(res.Levels, 0, levelOrder))
	}
	if by == "" || by == "event" {
		fmt.Fprintf(w, "event\t%s\n", formatCounts(res.EventsByName, top, keyOrder))
	}
	if res.Groups != nil {
		fmt.Fprintf(w, "%s\t%s\n", res.By, formatCounts(res.Groups, top, keyOrder))
	}
	return nil
}

func statsRange(from, to int64) string {
	if from == 0 && to == 0 {
		return "-"
	}
	return time.Unix(0, from).UTC().Format(time.RFC3339Nano) + " .. " +
		time.Unix(0, to).UTC().Format(time.RFC3339Nano)
}

// levelOrder keeps severity order in the human-readable summary.
func levelOrder(key string) int {
	switch key {
	case "trace":
		return 0
	case "debug":
		return 1
	case "info":
		return 2
	case "warn":
		return 3
	case "error":
		return 4
	case "fatal":
		return 5
	}
	return 6
}

func keyOrder(key string) int { return 0 }

type countPair struct {
	Key   string
	Count int64
}

func sortCounts(m map[string]int64, order func(string) int) []countPair {
	pairs := make([]countPair, 0, len(m))
	for k, v := range m {
		pairs = append(pairs, countPair{k, v})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Count != pairs[j].Count {
			return pairs[i].Count > pairs[j].Count
		}
		if oi, oj := order(pairs[i].Key), order(pairs[j].Key); oi != oj {
			return oi < oj
		}
		return pairs[i].Key < pairs[j].Key
	})
	return pairs
}

func formatCounts(m map[string]int64, top int, order func(string) int) string {
	pairs := sortCounts(m, order)
	if top > 0 && len(pairs) > top {
		pairs = pairs[:top]
	}
	out := ""
	for i, p := range pairs {
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%s=%d", p.Key, p.Count)
	}
	if out == "" {
		return "-"
	}
	return out
}

func topGroups(m map[string]int64, top int) map[string]int64 {
	pairs := sortCounts(m, keyOrder)
	if top > 0 && len(pairs) > top {
		pairs = pairs[:top]
	}
	out := make(map[string]int64, len(pairs))
	for _, p := range pairs {
		out[p.Key] = p.Count
	}
	return out
}

func statFile(name string) (int64, error) {
	info, err := os.Stat(name)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
