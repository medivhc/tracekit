package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"medivhc/tracekit"
)

// filterOptions holds the selection flags shared by query, stats and tail.
type filterOptions struct {
	dir     string
	files   stringList
	trace   string
	span    string
	parent  string
	event   string
	kvs     stringList
	since   string
	until   string
	level   string
	levels  stringList
	last    string
	skipBad bool
	index   string
}

func addSourceFlags(fs *flag.FlagSet, o *filterOptions) {
	fs.StringVar(&o.dir, "dir", "", "segment directory")
	fs.Var(&o.files, "file", "segment file or directory (repeatable/comma-separated)")
}

func addFilterFlags(fs *flag.FlagSet, o *filterOptions) {
	fs.StringVar(&o.trace, "trace", "", "trace id (decimal or 0x hex)")
	fs.StringVar(&o.span, "span", "", "span id")
	fs.StringVar(&o.parent, "parent", "", "parent span id")
	fs.StringVar(&o.event, "event", "", "event name or glob")
	fs.Var(&o.kvs, "kv", "kv filter (k=v, k!=v, k~substr, k>=n, k exists, repeatable)")
	fs.StringVar(&o.since, "since", "", "lower time bound (RFC3339/date/unix/relative like 10m)")
	fs.StringVar(&o.until, "until", "", "upper time bound")
	fs.StringVar(&o.last, "last", "", "shorthand for --since now-D --until now")
	fs.StringVar(&o.level, "level", "", "minimum level")
	fs.Var(&o.levels, "levels", "exact level set (comma-separated or repeatable; --level remains a minimum)")
	fs.BoolVar(&o.skipBad, "skip-bad", false, "skip malformed lines instead of failing")
}

func (o *filterOptions) filter() (tracekit.QueryFilter, error) {
	f := tracekit.QueryFilter{
		Dir:     o.dir,
		Files:   o.files,
		Event:   o.event,
		SkipBad: o.skipBad,
	}
	var err error
	if f.Trace, err = optionalID(o.trace); err != nil {
		return f, fmt.Errorf("--trace: %w", err)
	}
	if f.Span, err = optionalID(o.span); err != nil {
		return f, fmt.Errorf("--span: %w", err)
	}
	if f.Parent, err = optionalID(o.parent); err != nil {
		return f, fmt.Errorf("--parent: %w", err)
	}
	if o.event != "" && strings.ContainsAny(o.event, "*?[") {
		if _, err := path.Match(o.event, ""); err != nil {
			return f, fmt.Errorf("--event %s: invalid glob: %w", quoteDiag(o.event), err)
		}
	}
	if f.Since, err = parseCLITime(o.since); err != nil {
		return f, fmt.Errorf("--since: %w", err)
	}
	if f.Until, err = parseCLITime(o.until); err != nil {
		return f, fmt.Errorf("--until: %w", err)
	}
	if o.last != "" {
		if o.since != "" || o.until != "" {
			return f, errors.New("--last cannot be combined with --since or --until")
		}
		back, err := parseAgo(o.last)
		if err != nil {
			return f, fmt.Errorf("--last: %w", err)
		}
		now := time.Now()
		f.Since = now.Add(-back)
		f.Until = now
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && f.Since.After(f.Until) {
		return f, fmt.Errorf("--since %s is after --until %s",
			f.Since.Format(time.RFC3339Nano), f.Until.Format(time.RFC3339Nano))
	}
	if o.level != "" {
		lvl, ok := tracekit.ParseLevel(strings.ToLower(o.level))
		if !ok {
			return f, fmt.Errorf("unknown level %s (want trace|debug|info|warn|error|fatal)", quoteDiag(o.level))
		}
		f.MinLevel = &lvl
	}
	if len(o.levels) > 0 {
		seen := make(map[tracekit.Level]bool, len(o.levels))
		for _, raw := range o.levels {
			lvl, ok := tracekit.ParseLevel(strings.ToLower(raw))
			if !ok {
				return f, fmt.Errorf("--levels: unknown level %s (want trace|debug|info|warn|error|fatal)", quoteDiag(raw))
			}
			if !seen[lvl] {
				seen[lvl] = true
				f.Levels = append(f.Levels, lvl)
			}
		}
	}
	for _, kv := range o.kvs {
		kf, err := parseKVFilter(kv)
		if err != nil {
			return f, fmt.Errorf("--kv %s: %w", quoteDiag(kv), err)
		}
		f.KV = append(f.KV, kf)
	}
	return f, nil
}

// queryFilter builds a filter for the NDJSON commands and requires a source.
func (o *filterOptions) queryFilter() (tracekit.QueryFilter, error) {
	f, err := o.filter()
	if err != nil {
		return f, err
	}
	if f.Dir == "" && len(f.Files) == 0 {
		return f, errors.New("provide --dir DIR or --file FILE")
	}
	return f, nil
}

// validateQuerySources turns silently empty results from a typo'd --dir or
// --file into an actionable error before scanning starts. Directories may be
// empty: "no segments yet" is a valid query result, but a missing path is not.
func validateQuerySources(f tracekit.QueryFilter) error {
	if f.Dir != "" {
		info, err := os.Stat(f.Dir)
		if err != nil {
			return fmt.Errorf("--dir %q: %w", f.Dir, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("--dir %q is not a directory (use --file for one segment)", f.Dir)
		}
	}
	for _, name := range f.Files {
		if name == "-" {
			continue
		}
		if _, err := os.Stat(name); err != nil {
			return fmt.Errorf("--file %q: %w", name, err)
		}
	}
	return nil
}

// attachIndex loads the optional segment cache named by --index. "auto" uses
// the default path inside --dir. A missing or invalid index is an error so a
// typo does not silently turn into a slow full scan.
func (o *filterOptions) attachIndex(f *tracekit.QueryFilter) error {
	if o.index == "" {
		return nil
	}
	path := o.index
	if path == "auto" {
		if f.Dir == "" {
			return errors.New("--index auto requires --dir")
		}
		path = tracekit.DefaultSegmentIndexPath(f.Dir)
	}
	idx, err := tracekit.LoadSegmentIndex(path)
	if err != nil {
		return fmt.Errorf("--index: %w", err)
	}
	f.Index = idx
	return nil
}

// parseCLITime accepts absolute forms understood by tracekit.ParseTime plus
// relative durations ("10m", "1h30m") and the keywords now/today/yesterday.
// Relative durations mean "that long ago", so --since 5m is the last 5
// minutes.
func parseCLITime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	now := time.Now()
	switch strings.ToLower(s) {
	case "now":
		return now, nil
	case "today":
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()), nil
	case "yesterday":
		return time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location()), nil
	}
	// A bare integer is Unix time, including "0" (the epoch). Without this
	// check time.ParseDuration("0") would silently mean "now" and turn a
	// bounded window into an empty result.
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return tracekit.ParseTime(s)
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			return time.Time{}, fmt.Errorf("relative time %s must be positive (use %s)", quoteDiag(s), -d)
		}
		return now.Add(-d), nil
	}
	return tracekit.ParseTime(s)
}

func parseAgo(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			return 0, errors.New("duration must be positive")
		}
		return d, nil
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		if v < 0 {
			return 0, errors.New("duration must be positive")
		}
		return time.Duration(v * float64(time.Second)), nil
	}
	return 0, fmt.Errorf("invalid duration %s", quoteDiag(s))
}

// parseKVFilter parses the --kv grammar:
//
//	key            key exists
//	!key           key does not exist
//	key=value      exact string match (also key==value)
//	key!=value     not equal; missing keys count as not equal
//	key~substr     substring match
//	key!~substr    substring is absent
//	key>n key>=n key<n key<=n
//	               numeric/duration comparison; non-numeric fields do not match
func parseKVFilter(s string) (tracekit.KVFilter, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return tracekit.KVFilter{}, errors.New("empty filter")
	}
	if strings.HasPrefix(s, "!") && !strings.ContainsAny(s[1:], "=~<>!") {
		key := strings.TrimSpace(s[1:])
		if key == "" {
			return tracekit.KVFilter{}, errors.New("missing key before !")
		}
		return tracekit.KVFilter{Key: key, Op: "!exists"}, nil
	}

	type opDef struct{ sym, op string }
	// "==" must come before "=" so the longer alias wins when both start at the
	// same index (parseKVFilter keeps the first operator at that position).
	ops := []opDef{
		{"!=", "!="}, {"!~", "!~"}, {">=", ">="}, {"<=", "<="},
		{"==", "="}, {"~", "~"}, {">", ">"}, {"<", "<"}, {"=", "="},
	}
	idx, sym, op := -1, "", ""
	for _, d := range ops {
		if i := strings.Index(s, d.sym); i >= 0 && (idx == -1 || i < idx) {
			idx, sym, op = i, d.sym, d.op
		}
	}
	if idx == -1 {
		return tracekit.KVFilter{Key: s, Op: "exists"}, nil
	}
	key := strings.TrimSpace(s[:idx])
	value := s[idx+len(sym):]
	if key == "" {
		return tracekit.KVFilter{}, fmt.Errorf("missing key before %q", sym)
	}
	if op == "=" {
		op = ""
	}
	if (op == "~" || op == "!~") && value == "" {
		return tracekit.KVFilter{}, errors.New("substring filter needs a value")
	}
	return tracekit.KVFilter{Key: key, Value: value, Op: op}, nil
}
