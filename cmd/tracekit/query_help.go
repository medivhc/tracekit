package main

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

const queryHelp = `tracekit query - select events from NDJSON segments

Usage:
  tracekit query [flags] [segment.ndjson ...]
  tracekit query - [flags]         # read NDJSON from stdin
  tracekit query --examples        # show more pipeline examples

Filters (all selected conditions must match):
  --dir DIR             read every *.ndjson segment in DIR (name order)
  --file FILE           segment file or directory; repeatable/comma-separated
                        ("-" reads stdin and must be the only source)
  --trace ID            trace id (decimal or 0x hex)
  --span ID             span id
  --parent ID           parent span id
  --event NAME          exact event name or glob: "queue.*", "*drop*"
  --kv FILTER           field filter, repeatable:
                          k=v | k!=v | k~substr | k!~substr
                          k>=n | k<=n | k>n | k<n | k exists | !k
  --since TIME          RFC3339, date, Unix, or relative (10m, 1h30m)
  --until TIME          inclusive upper bound
  --last D              shortcut for --since now-D --until now
  --level LEVEL         minimum level: trace|debug|info|warn|error|fatal
  --levels LIST         exact level set, comma-separated or repeatable
                        (for example --levels warn,error); combines with
                        --level as an intersection
  --skip-bad            skip malformed lines instead of failing
  --index PATH          use a segment cache built by "tracekit index";
                        "auto" reads <dir>/.tracekit-index.json

Output:
  --limit N             stop after N matches
  --stats               after the scan, write the counters as one JSON line
                        to stderr: files, index_skipped, lines, bad_lines,
                        skipped, matched. stdout is unchanged, so pipelines
                        and every --format/--agg mode stay byte-identical.
  --format FORMAT       jsonl (default) | json-array | csv | text | table | logfmt
                          jsonl      one JSON event per line, pipe-friendly
                          json-array one JSON array, for batch export
                          csv        header + one row per event (kv as JSON)
                          text       aligned header + indented kv (human-friendly)
                          table      fixed-width columns + header, one row per event
                          logfmt     one key=value line, grep/awk-friendly
  --agg MODE            aggregate: count | sum | avg | p50 | p90 | p95 | p99
  --agg-field KEY       numeric field for sum/avg/percentiles (default: dur)
                          count ignores --agg-field; percentiles use nearest-rank;
                          missing/non-numeric fields are counted in "skipped",
                          not treated as zero
  --group-by DIM        group aggregates by level|event|trace|span|parent|kv:KEY
  --top N               keep the top N groups by value (0 = all; requires
                        --group-by)
  --columns LIST        CSV columns in order, comma-separated/repeatable
                        (requires --format csv; allowed: ts,ts_ns,level,event,
                        trace,span,parent,kv; default is that full list)
  --out FILE            write the same bytes atomically to FILE instead of
                        stdout (temp file + rename; keeps an existing target
                        untouched on error)
  --gzip                wrap the output stream in gzip (stdout or --out)
  --force               allow --out to replace an existing file
  --examples            print examples and exit

Examples:
  # recent warnings/errors, human-readable
  tracekit query --dir ./out --last 10m --level warn --format text

  # follow one trace across services
  tracekit query --dir ./out --trace 0x9f2c01ac --format text

  # side-by-side rows for scanning a window
  tracekit query --dir ./out --last 10m --level warn --format table

  # exact levels only: warnings and errors, no info or fatal
  tracekit query --dir ./out --levels warn,error --format text

  # AND multiple field filters
  tracekit query --dir ./out --event 'queue.*' \
    --kv 'len>=64' --kv queue=inbound

  # pipe live NDJSON, output one logfmt line per match
  tail -f /var/log/tracekit/*.ndjson \
    | tracekit query - --event 'fwd.*' --format logfmt

  # machine-readable output for jq
  tracekit query --dir ./out --since 2026-12-01 | jq .

  # aggregate one numeric field (sum/avg/percentiles)
  tracekit query --dir ./out --event 'http.*' --agg p95 --agg-field dur

  # count events by level, top 3 groups
  tracekit query --dir ./out --last 1h --agg count --group-by level --top 3

  # export a CSV batch
  tracekit query --dir ./out --level error --format csv > errors.csv

  # pick and order CSV columns explicitly
  tracekit query --dir ./out --level error --format csv \
    --columns ts,level,event,kv > errors.csv

  # or write a compressed, atomically published export directly
  tracekit query --dir ./out --level error --format jsonl \
    --gzip --out errors.ndjson.gz

  # build the optional segment cache, then reuse it for repeated queries
  tracekit index --dir ./out
  tracekit query --dir ./out --index auto --last 10m --level warn --stats

All conditions are AND; repeat --kv for more fields. Use --skip-bad for live
or partially written segments. Run 'tracekit query --examples' for more.
`

const queryExamples = `tracekit query examples

  # last 10 minutes, human-readable
  tracekit query --dir ./out --last 10m --format text

  # compact table: TIME LEVEL EVENT TRACE SPAN PARENT KV
  tracekit query --dir ./out --last 10m --level warn --format table

  # exact levels only (no info/debug/fatal)
  tracekit query --dir ./out --levels warn,error --format text

  # errors for one trace
  tracekit query --dir ./out --trace 0x9f2c01ac --level error --format text

  # field filters (AND): queue.* with len >= 64 in the inbound queue
  tracekit query --dir ./out --event 'queue.*' --kv 'len>=64' --kv queue=inbound

  # absolute time window
  tracekit query --dir ./out --since 2026-12-01T00:00:00Z \
    --until 2026-12-01T01:00:00Z --format logfmt

  # stdin pipeline: one logfmt line per match
  tail -f /var/log/tracekit/*.ndjson \
    | tracekit query - --event 'fwd.*' --format logfmt

  # JSONL is the default; jq/grep/another query can consume it
  tracekit query --dir ./out --level warn | jq -c '{event, kv}'

  # aggregate latency for a time window (sum, avg, or p95)
  tracekit query --dir ./out --event 'http.*' \
    --since 2026-12-01T00:00:00Z --until 2026-12-01T01:00:00Z \
    --agg p95 --agg-field dur --format text

  # average queue wait over the last 15 minutes
  tracekit query --dir ./out --event 'queue.*' --last 15m \
    --agg avg --agg-field wait

  # count errors per level in the last hour, top 3
  tracekit query --dir ./out --last 1h --agg count \
    --group-by level --top 3 --format text

  # sum bytes per event name, one CSV row per group
  tracekit query --dir ./out --agg sum --agg-field bytes \
    --group-by event --format csv > bytes.csv

  # export a CSV with only selected columns in a custom order
  tracekit query --dir ./out --level warn --format csv \
    --columns ts,level,event,kv > warnings.csv

  # keep stdout as pure JSONL and get scan counters on stderr for CI logs
  tracekit query --dir ./out --event 'queue.*' --stats > matches.jsonl

Tips:
  - all conditions are AND; repeat --kv for more fields
  - '-' must be the only input source
  - use --skip-bad for live/partial segments
`

func writeQueryHelp(w io.Writer) {
	fmt.Fprint(w, queryHelp)
}

func writeQueryExamples(w io.Writer) {
	fmt.Fprint(w, queryExamples)
}

// queryFlagError turns the flag package's terse messages into actionable
// errors and adds the likely flag name for typos.
func queryFlagError(fs *flag.FlagSet, err error) error {
	msg := err.Error()
	const unknownPrefix = "flag provided but not defined: -"
	const missingPrefix = "flag needs an argument: -"
	switch {
	case strings.HasPrefix(msg, unknownPrefix):
		name := strings.TrimPrefix(msg, unknownPrefix)
		hint := ""
		if suggestion := suggestFlag(name, flagNames(fs)); suggestion != "" {
			hint = fmt.Sprintf(" (did you mean --%s?)", suggestion)
		}
		return fmt.Errorf("unknown flag --%s%s\nrun 'tracekit query --help' for usage and examples", name, hint)
	case strings.HasPrefix(msg, missingPrefix):
		name := strings.TrimPrefix(msg, missingPrefix)
		return fmt.Errorf("flag --%s needs a value\nrun 'tracekit query --help' for usage and examples", name)
	default:
		return fmt.Errorf("%s\nrun 'tracekit query --help' for usage and examples", msg)
	}
}

func flagNames(fs *flag.FlagSet) []string {
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	sort.Strings(names)
	return names
}

func suggestFlag(name string, names []string) string {
	if name == "" {
		return ""
	}
	best, bestDist := "", 3
	if len(name) <= 3 {
		bestDist = 2
	}
	for _, candidate := range names {
		if d := editDistance(name, candidate); d < bestDist {
			best, bestDist = candidate, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}
