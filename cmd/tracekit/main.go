// Command tracekit queries NDJSON trace segments produced by the tracekit
// library.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"medivhc/tracekit"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "query":
		if err := runQuery(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit query:", err)
			os.Exit(1)
		}
	case "stats":
		if err := runStats(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit stats:", err)
			os.Exit(1)
		}
	case "tail":
		if err := runTail(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit tail:", err)
			os.Exit(1)
		}
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "tracekit: unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `tracekit - fleet trace query tool

Usage:
  tracekit query [flags] [segment.ndjson ...]
  tracekit stats [flags]
  tracekit tail  [flags]

Selection flags (query/stats/tail):
  --dir DIR          read all *.ndjson segments in DIR (name order)
  --file FILE        segment file or directory, repeatable/comma-separated
  --trace ID         match trace id (decimal or 0x hex)
  --span ID          match span id
  --parent ID        match parent span id
  --event NAME       exact event name or glob (e.g. "span.*", "*drop*")
  --kv k=v           match decoded kv pair, repeatable
  --since TIME       RFC3339, date, Unix seconds or nanoseconds
  --until TIME       inclusive upper bound
  --level LEVEL      minimum level: trace|debug|info|warn|error|fatal

Query flags:
  --limit N          stop after N matches
  Output is always JSONL (one event per line).

Stats flags:
  --by GROUP         group by level|event|span|trace|none
  --top N            limit event/group rows (0 = all, default 10)
  --json             emit one JSON object

Tail flags:
  -n N               initial matching lines to print (0 = only new events)
  --follow           keep following (default true)
  --interval D       poll interval (default 100ms)
`)
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

func runQuery(args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dir := fs.String("dir", "", "segment directory")
	var files stringList
	fs.Var(&files, "file", "segment file (repeatable/comma-separated)")
	trace := fs.String("trace", "", "trace id")
	span := fs.String("span", "", "span id")
	parent := fs.String("parent", "", "parent span id")
	event := fs.String("event", "", "event name or glob")
	var kvs stringList
	fs.Var(&kvs, "kv", "kv filter key=value (repeatable)")
	since := fs.String("since", "", "lower time bound")
	until := fs.String("until", "", "upper time bound")
	level := fs.String("level", "", "minimum level")
	limit := fs.Int("limit", 0, "maximum matches")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files = append(files, fs.Args()...)

	f := tracekit.QueryFilter{Dir: *dir, Files: files, Event: *event, Limit: *limit}
	var err error
	if f.Trace, err = optionalID(*trace); err != nil {
		return fmt.Errorf("--trace: %w", err)
	}
	if f.Span, err = optionalID(*span); err != nil {
		return fmt.Errorf("--span: %w", err)
	}
	if f.Parent, err = optionalID(*parent); err != nil {
		return fmt.Errorf("--parent: %w", err)
	}
	if f.Since, err = tracekit.ParseTime(*since); err != nil {
		return fmt.Errorf("--since: %w", err)
	}
	if f.Until, err = tracekit.ParseTime(*until); err != nil {
		return fmt.Errorf("--until: %w", err)
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && f.Since.After(f.Until) {
		return errors.New("--since is after --until")
	}
	if *level != "" {
		lvl, ok := tracekit.ParseLevel(strings.ToLower(*level))
		if !ok {
			return fmt.Errorf("unknown level %q", *level)
		}
		f.MinLevel = &lvl
	}
	for _, kv := range kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return fmt.Errorf("invalid --kv %q (want key=value)", kv)
		}
		f.KV = append(f.KV, tracekit.KVFilter{Key: k, Value: v})
	}
	if *dir == "" && len(files) == 0 {
		return errors.New("provide --dir or at least one --file")
	}

	events, err := tracekit.Query(f)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(os.Stdout, 64<<10)
	enc := json.NewEncoder(w)
	for i := range events {
		if err := enc.Encode(&events[i]); err != nil {
			return err
		}
	}
	return w.Flush()
}

func optionalID(s string) (*uint64, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	v, err := tracekit.ParseID(s)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
