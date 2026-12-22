// Command tracekit queries NDJSON trace segments produced by the tracekit
// library.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"medivhc/tracekit"
)

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "query":
		if err := runQuery(os.Args[2:], os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit query:", err)
			os.Exit(1)
		}
	case "index":
		if err := runIndex(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit index:", err)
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
	case "bridge":
		if err := runBridge(os.Args[2:], os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "tracekit bridge:", err)
			os.Exit(1)
		}
	case "help":
		if len(os.Args) == 3 && os.Args[2] == "query" {
			writeQueryHelp(os.Stdout)
			return
		}
		usage(os.Stdout)
	case "-h", "--help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "tracekit: unknown command %s\n", quoteDiag(os.Args[1]))
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `tracekit - fleet trace query tool

Usage:
  tracekit query   [flags] [segment.ndjson ...]
  tracekit index   [flags]
  tracekit stats   [flags]
  tracekit tail    [flags]
  tracekit bridge sync|query|stats|prune|info [flags]
  tracekit version

Selection flags (query/stats/tail):
  --dir DIR          read all *.ndjson segments in DIR (name order)
  --file FILE        segment file or directory, repeatable/comma-separated
                     ("-" reads NDJSON from stdin; query only, must be the
                     only source)
  --trace ID         match trace id (decimal or 0x hex)
  --span ID          match span id
  --parent ID        match parent span id
  --event NAME       exact event name or glob (e.g. "span.*", "*drop*")
  --kv FILTER        field filter, repeatable:
                       k=v | k!=v | k~substr | k!~substr | k>=n | k<=n |
                       k>n | k<n | k exists | !k
  --since TIME       RFC3339, date, Unix, or relative (10m, 1h30m)
  --until TIME       inclusive upper bound
  --last D           shorthand for --since now-D --until now
  --level LEVEL      minimum level: trace|debug|info|warn|error|fatal
  --levels LIST      exact level set (comma-separated/repeatable), e.g.
                     --levels warn,error; --level still applies as a minimum
  --skip-bad         skip malformed lines instead of failing

Index flags:
  --index PATH       use a cache built by "tracekit index" (query/stats;
                     "auto" reads <dir>/.tracekit-index.json)

Query flags:
  --limit N          stop after N matches
  --format FORMAT    jsonl (default; one event per line, pipe-friendly),
                     json-array, csv, text (aligned, human-readable), table
                     (fixed-width columns with a header), or logfmt (one
                     line of key=value pairs, grep/awk-friendly); aliases
                     json/ndjson and array/json-arr; case-insensitive
  --stats            write one JSON line of scan counters to stderr
  --agg MODE         aggregate: count|sum|avg|p50|p90|p95|p99 (default field dur)
  --agg-field KEY    numeric field for sum|avg|percentiles (default dur)
  --group-by DIM     group aggregates by level|event|trace|span|parent|kv:KEY
  --top N            keep the top N groups by value (0 = all)
  --columns LIST     CSV columns in order, comma-separated/repeatable
                     (requires --format csv; default ts,ts_ns,level,event,
                     trace,span,parent,kv)
  --out FILE         write output atomically to FILE instead of stdout
  --gzip             compress output with gzip (stdout or --out)
  --force            replace an existing --out file
  --examples         print runnable query examples and exit
  Positional files are treated like --file; "-" reads stdin.
  Default output is NDJSON, so query is a filter in a pipeline.
  Run 'tracekit query --help' for the filter grammar and examples.

Stats flags:
  --by GROUP         group by level|event|span|trace|parent|kv:KEY|none
  --top N            limit event/group rows (0 = all, default 10)
  --json             emit one JSON object
  --out FILE         write output atomically to FILE instead of stdout
  --gzip             compress output with gzip (stdout or --out)
  --force            replace an existing --out file

Tail flags:
  -f, --follow       keep following (default true; -f=false for a snapshot)
  -n N               initial matching lines to print (0 = only new events)
  --interval D       poll interval (default 100ms)
  --project NAME     project subdirectory under --dir, repeatable/comma-separated
                     (reads <dir>/<project>/*.ndjson; default dir ./out)
  --format FORMAT    raw (default) | jsonl | csv | text | table | logfmt
                     (csv/jsonl/text/table/logfmt match query's formatters;
                     csv writes one header then one row per event)
  --columns LIST     CSV columns in order, comma-separated/repeatable
                     (requires --format csv; default ts,ts_ns,level,event,
                     trace,span,parent,kv)
  --out FILE         write output atomically to FILE instead of stdout
                     (snapshot commits on exit; follow commits on clean stop)
  --gzip             compress output with gzip (stdout or --out)
  --force            replace an existing --out file
  --json             alias for --format jsonl; adds "project" attribution
  --level LEVEL      minimum level (same semantics as query/stats)
  --last D           bound the initial snapshot to now-D..now; follow continues
`)
}

func runVersion(args []string, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments %s", quoteDiag(strings.Join(args, " ")))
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

func runQuery(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	// Parse errors are reformatted by queryFlagError and help is curated below,
	// so suppress the flag package's raw error + 30-line defaults dump.
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	var o filterOptions
	addSourceFlags(fs, &o)
	addFilterFlags(fs, &o)
	fs.StringVar(&o.index, "index", "", `segment index path ("auto" = <dir>/.tracekit-index.json)`)
	limit := fs.Int("limit", 0, "maximum matches")
	format := fs.String("format", "jsonl", "output format: jsonl|json-array|csv|text|table|logfmt")
	scanStats := fs.Bool("stats", false, "write scan counters as one JSON line to stderr")
	agg := fs.String("agg", "", "aggregate: count|sum|avg|p50|p90|p95|p99")
	aggField := fs.String("agg-field", "dur", "numeric kv field for --agg (ignored by count)")
	groupBy := fs.String("group-by", "", "group aggregates by level|event|trace|span|parent|kv:KEY")
	top := fs.Int("top", 0, "keep the top N aggregate groups (0 = all)")
	examples := fs.Bool("examples", false, "print examples and exit")
	var outOpts outputOptions
	addOutputFlags(fs, &outOpts)
	var columns csvColumnsFlag
	addColumnsFlag(fs, &columns)
	// Go's flag package stops at the first positional argument, so a bare "-"
	// written before the filters would otherwise swallow them. Pull it out
	// first, unless it is the value of a flag such as --file.
	args, stdinArg := extractStdinArg(args)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeQueryHelp(stdout)
			return nil
		}
		return queryFlagError(fs, err)
	}
	if *examples {
		writeQueryExamples(stdout)
		return nil
	}
	// Track explicit --agg-field even when it equals the default "dur". A bare
	// value comparison cannot distinguish `--agg-field dur` from the default,
	// and silently ignoring the flag makes the command dump every event.
	aggFieldSet := false
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "agg-field" {
			aggFieldSet = true
		}
	})
	if stdinArg {
		o.files = append(o.files, "-")
	}
	o.files = append(o.files, fs.Args()...)
	normalizedFormat, err := normalizeQueryFormat(*format)
	if err != nil {
		return err
	}
	*format = normalizedFormat
	if err := outOpts.validate(); err != nil {
		return err
	}
	csvColumns, err := validateCSVColumnArgs(&columns, *format, *agg, false)
	if err != nil {
		return err
	}

	useStdin, err := o.claimStdin()
	if err != nil {
		return err
	}
	f, err := o.queryFilter()
	if err != nil {
		return err
	}
	if err := o.attachIndex(&f); err != nil {
		return err
	}
	f.Limit = *limit
	if useStdin {
		f.Files, f.Dir = nil, ""
	}
	if err := validateQuerySources(f); err != nil {
		return err
	}

	if *agg == "" {
		if aggFieldSet {
			return errors.New("--agg-field requires --agg")
		}
		if *groupBy != "" {
			return errors.New("--group-by requires --agg")
		}
		if *top != 0 {
			return errors.New("--top requires --agg")
		}
		sink, err := openOutput(stdout, outOpts)
		if err != nil {
			return err
		}
		defer sink.Abort()
		w := bufio.NewWriterSize(sink.Writer(), 64<<10)
		// Every query format shares the SDK encoder so CLI and SDK bytes stay
		// identical, including the human-readable text/table/logfmt views.
		enc, err := tracekit.NewEventEncoder(w, *format, csvColumns)
		if err != nil {
			return err
		}
		stats, scanErr := eachEventWithStats(f, stdin, useStdin, func(ev tracekit.Event) error {
			return enc.Encode(&ev)
		})
		if err := enc.Close(); scanErr == nil {
			scanErr = err
		}
		if *scanStats {
			if err := writeQueryScanStats(stderr, stats); err != nil && scanErr == nil {
				scanErr = err
			}
		}
		if scanErr != nil {
			return scanErr
		}
		if err := w.Flush(); err != nil {
			return err
		}
		return sink.Commit()
	}

	if err := validateAgg(*agg); err != nil {
		return err
	}
	if *top < 0 {
		return errors.New("--top: must be >= 0 (0 = all groups)")
	}
	if *top != 0 && strings.TrimSpace(*groupBy) == "" {
		return errors.New("--top requires --group-by")
	}
	group, err := normalizeGroupBy(*groupBy)
	if err != nil {
		return err
	}
	field := strings.TrimSpace(*aggField)
	if field == "" && *agg != "count" {
		return errors.New("--agg-field: field name must not be empty")
	}
	sink, err := openOutput(stdout, outOpts)
	if err != nil {
		return err
	}
	defer sink.Abort()
	results, stats, err := aggregateQuery(f, stdin, useStdin, *agg, field, group, *top)
	if *scanStats {
		if writeErr := writeQueryScanStats(stderr, stats); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(sink.Writer(), 64<<10)
	if err := writeAggResults(w, results, *format, group != ""); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return sink.Commit()
}

// parseSubcommand parses flags and turns -h/--help into a clean exit instead
// of the "flag: help requested" error flag.Parse would otherwise return.
func parseSubcommand(fs *flag.FlagSet, args []string) (stop bool, err error) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return true, nil
		}
		return false, err
	}
	return false, nil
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
