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
	"path/filepath"
	"sort"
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
		if err := runStats(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit stats:", err)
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
  tracekit stats [--dir DIR]

Query flags:
  --dir DIR          read all *.ndjson segments in DIR (name order)
  --file FILE        segment file, repeatable or comma-separated
  --trace ID         match trace id (decimal or 0x hex)
  --span ID          match span id
  --parent ID        match parent span id
  --event NAME       exact event name or glob (e.g. "span.*", "*drop*")
  --kv k=v           match decoded kv pair, repeatable
  --since TIME       RFC3339, date, Unix seconds or nanoseconds
  --until TIME       inclusive upper bound
  --level LEVEL      minimum level: trace|debug|info|warn|error|fatal
  --limit N          stop after N matches
Output is always JSONL (one event per line).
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

func runStats(args []string) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dir := fs.String("dir", ".", "segment directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(*dir, "*.ndjson"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no *.ndjson segments in %s", *dir)
	}
	sort.Strings(files)
	var totalBytes int64
	var totalLines int64
	for _, name := range files {
		info, err := os.Stat(name)
		if err != nil {
			return err
		}
		lines, err := countLines(name)
		if err != nil {
			return err
		}
		totalBytes += info.Size()
		totalLines += lines
		fmt.Printf("%s\t%d lines\t%d bytes\n", filepath.Base(name), lines, info.Size())
	}
	fmt.Printf("total\t%d lines\t%d bytes\t%d segments\n", totalLines, totalBytes, len(files))
	return nil
}

func countLines(name string) (int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	var n int64
	for scanner.Scan() {
		if len(scanner.Bytes()) > 0 {
			n++
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	return n, nil
}
