// Command tracekit queries NDJSON trace segments produced by the tracekit
// library.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
		if err := runQuery(os.Args[2:], os.Stdout, os.Stderr); err != nil {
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
	case "version", "--version", "-version":
		if err := runVersion(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit version:", err)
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
  tracekit query   [flags] [segment.ndjson ...]
  tracekit stats   [flags]
  tracekit tail    [flags]
  tracekit version

Selection flags (query/stats/tail):
  --dir DIR          read all *.ndjson segments in DIR (name order)
  --file FILE        segment file or directory, repeatable/comma-separated
  --trace ID         match trace id (decimal or 0x hex)
  --span ID          match span id
  --parent ID        match parent span id
  --event NAME       exact event name or glob (e.g. "span.*", "*drop*")
  --kv FILTER        field filter, repeatable:
                       k=v | k!=v | k~substr | k!~substr | k>=n | k exists
  --since TIME       RFC3339, date, Unix, or relative (10m, 1h30m)
  --until TIME       inclusive upper bound
  --last D           shorthand for --since now-D --until now
  --level LEVEL      minimum level: trace|debug|info|warn|error|fatal
  --skip-bad         skip malformed lines instead of failing

Query flags:
  --limit N          stop after N matches
  Output is always JSONL (one event per line).

Stats flags:
  --by GROUP         group by level|event|span|trace|none
  --top N            limit event/group rows (0 = all, default 10)
  --json             emit one JSON object

Tail flags:
  -f, --follow       keep following (default true; -f=false for a snapshot)
  -n N               initial matching lines to print (0 = only new events)
  --interval D       poll interval (default 100ms)
  --project NAME     project subdirectory under --dir, repeatable/comma-separated
                     (reads <dir>/<project>/*.ndjson; default dir ./out)
  --json             canonical JSON output with "project" attribution
  --level LEVEL      minimum level (same semantics as query/stats)
`)
}

func runVersion(args []string, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments %q", strings.Join(args, " "))
	}
	_, err := fmt.Fprintf(stdout, "tracekit %s\n", tracekit.Version)
	return err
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

func runQuery(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o filterOptions
	addSourceFlags(fs, &o)
	addFilterFlags(fs, &o)
	limit := fs.Int("limit", 0, "maximum matches")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.files = append(o.files, fs.Args()...)

	f, err := o.queryFilter()
	if err != nil {
		return err
	}
	f.Limit = *limit

	events, err := tracekit.Query(f)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(stdout, 64<<10)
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
