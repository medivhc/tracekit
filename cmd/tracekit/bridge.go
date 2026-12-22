package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
	"medivhc/tracekit/internal/platform"
)

func runBridge(args []string, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), platform.Signals()...)
	defer stop()
	return runBridgeContext(ctx, args, stdout, stderr)
}

func runBridgeContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(`bridge: missing subcommand (sync|query|stats|prune|info)

Usage:
  tracekit bridge sync  --db FILE --dir DIR [--file SEG] [--from start|end] [--watch]
  tracekit bridge query --db FILE [filter flags] [--limit N] [--format FORMAT] [--columns LIST] [--raw] [--stats] [--out FILE] [--gzip] [--force]
  tracekit bridge query --db FILE [filter flags] [--agg MODE] [--agg-field KEY] [--group-by DIM] [--top N] [--out FILE] [--gzip] [--force]
  tracekit bridge stats --db FILE [--by level|event|span|trace|parent|kv:KEY|none] [--top N] [--json] [--out FILE] [--gzip] [--force]
  tracekit bridge prune --db FILE --before TIME [--source SEG] [--drop-empty-sources] [--vacuum] [--dry-run] [--json]
  tracekit bridge info  --db FILE [--json]`)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "sync":
		return runBridgeSync(ctx, rest, stdout, stderr)
	case "query":
		return runBridgeQuery(rest, stdout, stderr)
	case "stats":
		return runBridgeStats(rest, stdout, stderr)
	case "prune":
		return runBridgePrune(rest, stdout, stderr)
	case "info":
		return runBridgeInfo(rest, stdout, stderr)
	case "-h", "--help", "help":
		_, err := fmt.Fprint(stdout, `tracekit bridge - NDJSON to SQLite ingest and history query

  tracekit bridge sync  --db FILE --dir DIR [--file SEG] [--from start|end] [--watch]
  tracekit bridge query --db FILE [filter flags] [--limit N] [--format FORMAT] [--columns LIST] [--raw] [--stats] [--out FILE] [--gzip] [--force]
  tracekit bridge query --db FILE [filter flags] [--agg MODE] [--agg-field KEY] [--group-by DIM] [--top N] [--out FILE] [--gzip] [--force]
  tracekit bridge stats --db FILE [--by level|event|span|trace|parent|kv:KEY|none] [--top N] [--json] [--out FILE] [--gzip] [--force]
  tracekit bridge prune --db FILE --before TIME [--source SEG] [--drop-empty-sources] [--vacuum] [--dry-run] [--json]
  tracekit bridge info  --db FILE [--json]

sync reads complete lines only and persists per-file offsets in the same
transaction as the inserted events, so re-running it is idempotent. Rotated
segments are tracked separately; a shrunk file is re-ingested from zero.
query prints normalized JSONL by default; --format selects the same six formats
as "tracekit query" (json-array/csv are bounded), while --raw preserves the
original NDJSON line and cannot be combined with --format. --columns picks the
CSV column order (comma-separated/repeatable) and requires --format csv without
--raw or --agg.
query --agg reduces the stored rows with the same modes, group keys and row
shape as "tracekit query --agg" (count|sum|avg|p50|p90|p95|p99); --raw cannot be
combined with --agg.
prune applies the documented retention policy: it deletes events older than
--before (or --keep D), optionally limited to --source segments, can drop the
ingest_state rows of segments that no longer have events, and can --vacuum.
--dry-run reports the same counts without changing anything.
--out/a query writes the same bytes atomically to FILE (with --gzip compression
and --force to replace an existing file); stdout mode is unchanged. stats
accepts the same --out/--gzip/--force flags.
`)
		return err
	default:
		return fmt.Errorf("bridge: unknown subcommand %s", quoteDiag(sub))
	}
}

type syncOptions struct {
	db       string
	dir      string
	files    stringList
	from     string
	batch    int
	watch    bool
	interval time.Duration
	json     bool
	quiet    bool
}

func (o syncOptions) syncOpts() bridge.SyncOptions {
	return bridge.SyncOptions{BatchSize: o.batch, SeekEnd: o.from == "end"}
}

func runBridgeSync(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bridge sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o syncOptions
	fs.StringVar(&o.db, "db", "", "SQLite database path (required)")
	fs.StringVar(&o.dir, "dir", "", "directory of *.ndjson segments")
	fs.Var(&o.files, "file", "segment file or directory (repeatable/comma-separated)")
	fs.StringVar(&o.from, "from", "start", "start position for new sources: start|end")
	fs.IntVar(&o.batch, "batch", 512, "events per transaction")
	fs.BoolVar(&o.watch, "watch", false, "keep syncing as segments grow/rotate")
	fs.DurationVar(&o.interval, "interval", 250*time.Millisecond, "watch poll interval")
	fs.BoolVar(&o.json, "json", false, "one JSON object per synced file")
	fs.BoolVar(&o.quiet, "quiet", false, "only report files that changed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.files = append(o.files, fs.Args()...)
	if o.db == "" {
		return errors.New("bridge sync: --db is required")
	}
	if o.dir == "" && len(o.files) == 0 {
		return errors.New("bridge sync: --dir or --file is required")
	}
	if o.from != "start" && o.from != "end" {
		return fmt.Errorf("bridge sync: --from must be start or end, got %s", quoteDiag(o.from))
	}
	if o.interval <= 0 {
		return errors.New("bridge sync: --interval must be positive")
	}

	store, err := bridge.Open(o.db)
	if err != nil {
		return err
	}
	defer store.Close()

	emit := func(results []bridge.SyncResult, first bool) error {
		for _, res := range results {
			changed := res.Inserted > 0 || res.Skipped > 0 || res.Oversized > 0 || res.Truncated
			if o.quiet && !changed && !first {
				continue
			}
			if o.json {
				if err := json.NewEncoder(stdout).Encode(res); err != nil {
					return err
				}
				continue
			}
			if _, err := fmt.Fprintf(stdout,
				"%s inserted=%d duplicates=%d skipped=%d oversized=%d offset=%d new_bytes=%d truncated=%t\n",
				res.Source, res.Inserted, res.Duplicates, res.Skipped, res.Oversized,
				res.Offset, res.Bytes, res.Truncated); err != nil {
				return err
			}
		}
		return nil
	}

	first := true
	for {
		results, err := syncOnce(store, o)
		if err != nil {
			return err
		}
		if err := emit(results, first); err != nil {
			return err
		}
		first = false
		if !o.watch {
			return nil
		}
		timer := time.NewTimer(o.interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func syncOnce(store *bridge.Store, o syncOptions) ([]bridge.SyncResult, error) {
	opts := o.syncOpts()
	var results []bridge.SyncResult
	if o.dir != "" {
		if info, err := os.Stat(o.dir); err != nil || !info.IsDir() {
			return results, fmt.Errorf("bridge sync: --dir %s is not a directory", o.dir)
		}
		res, err := store.SyncDir(o.dir, opts)
		results = append(results, res...)
		if err != nil {
			return results, err
		}
	}
	for _, path := range o.files {
		info, err := os.Stat(path)
		if err != nil {
			return results, fmt.Errorf("bridge sync: %w", err)
		}
		if info.IsDir() {
			res, err := store.SyncDir(path, opts)
			results = append(results, res...)
			if err != nil {
				return results, err
			}
			continue
		}
		res, err := store.Sync(path, opts)
		results = append(results, res)
		if err != nil {
			return results, err
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Source < results[j].Source })
	return results, nil
}

// requireBridgeDB rejects read subcommands pointed at a non-existent database.
// bridge.Open creates an empty database on demand, which makes a typo'd path
// look like "no rows" instead of a setup error. Only `bridge sync` should
// create the file.
func requireBridgeDB(subcommand, path string) error {
	path = strings.TrimSpace(path)
	if path == ":memory:" || strings.HasPrefix(path, "file:") {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("bridge %s: database %q does not exist; run 'tracekit bridge sync' first", subcommand, path)
		}
		return fmt.Errorf("bridge %s: %w", subcommand, err)
	}
	return nil
}

func runBridgeQuery(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bridge query", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "SQLite database path (required)")
	var o filterOptions
	addFilterFlags(fs, &o)
	limit := fs.Int("limit", 0, "maximum matches")
	formatFlag := fs.String("format", "jsonl", "output format: jsonl|json-array|csv|text|table|logfmt")
	raw := fs.Bool("raw", false, "print the original NDJSON line instead of formatted events")
	scanStats := fs.Bool("stats", false, "write bridge scan counters as one JSON line to stderr")
	agg := fs.String("agg", "", "aggregate: "+bridge.AggModes)
	aggField := fs.String("agg-field", "dur", "numeric kv field for --agg (ignored by count)")
	groupBy := fs.String("group-by", "", "group aggregates by level|event|trace|span|parent|kv:KEY")
	top := fs.Int("top", 0, "keep the top N aggregate groups (0 = all)")
	var outOpts outputOptions
	addOutputFlags(fs, &outOpts)
	var columns csvColumnsFlag
	addColumnsFlag(fs, &columns)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *db == "" {
		return errors.New("bridge query: --db is required")
	}
	formatSet := false
	aggFieldSet := false
	fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "format":
			formatSet = true
		case "agg-field":
			aggFieldSet = true
		}
	})
	format, err := normalizeQueryFormat(*formatFlag)
	if err != nil {
		return err
	}
	if err := outOpts.validate(); err != nil {
		return err
	}
	if *raw && formatSet {
		return fmt.Errorf("bridge query: --raw cannot be combined with --format %s", quoteDiag(*formatFlag))
	}
	// Aggregate flags follow `query --agg` exactly: the dependent flags are
	// rejected before the database is opened, so a typo never scans rows.
	aggMode := strings.TrimSpace(*agg)
	aggGroup := ""
	if aggMode == "" {
		if aggFieldSet {
			return errors.New("bridge query: --agg-field requires --agg")
		}
		if *groupBy != "" {
			return errors.New("bridge query: --group-by requires --agg")
		}
		if *top != 0 {
			return errors.New("bridge query: --top requires --agg")
		}
	} else {
		if *raw {
			return errors.New("bridge query: --raw cannot be combined with --agg")
		}
		if err := validateAgg(aggMode); err != nil {
			return fmt.Errorf("bridge query: %w", err)
		}
		if *top < 0 {
			return errors.New("bridge query: --top: must be >= 0 (0 = all groups)")
		}
		if *top != 0 && strings.TrimSpace(*groupBy) == "" {
			return errors.New("bridge query: --top requires --group-by")
		}
		if aggGroup, err = normalizeGroupBy(*groupBy); err != nil {
			return fmt.Errorf("bridge query: %w", err)
		}
		if aggMode != "count" && strings.TrimSpace(*aggField) == "" {
			return errors.New("bridge query: --agg-field: field name must not be empty")
		}
	}
	csvColumns, err := validateCSVColumnArgs(&columns, format, aggMode, *raw)
	if err != nil {
		return err
	}
	if err := requireBridgeDB("query", *db); err != nil {
		return err
	}
	f, err := o.filter()
	if err != nil {
		return err
	}
	f.Limit = *limit

	store, err := bridge.Open(*db)
	if err != nil {
		return err
	}
	defer store.Close()

	sink, err := openOutput(stdout, outOpts)
	if err != nil {
		return err
	}
	defer sink.Abort()
	if aggMode != "" {
		if err := runBridgeAggregate(store, f, aggMode, *aggField, aggGroup, *top, format, *scanStats, sink.Writer(), stderr); err != nil {
			return err
		}
		return sink.Commit()
	}

	w := bufio.NewWriterSize(sink.Writer(), 64<<10)
	defer w.Flush()
	// Formatted bridge rows reuse the SDK encoder so bridge query and query
	// stay byte-identical; raw mode keeps replaying stored lines verbatim.
	var enc *tracekit.EventEncoder
	if !*raw {
		enc, err = tracekit.NewEventEncoder(w, format, csvColumns)
		if err != nil {
			return err
		}
	}
	_, stats, queryErr := store.QueryWithStats(f, func(row bridge.Row) error {
		if *raw {
			if _, err := w.WriteString(row.Raw); err != nil {
				return err
			}
			return w.WriteByte('\n')
		}
		return enc.Encode(&row.Event)
	})
	if enc != nil {
		if err := enc.Close(); err != nil && queryErr == nil {
			queryErr = err
		}
	}
	if *scanStats {
		if err := writeQueryScanStats(stderr, stats); err != nil && queryErr == nil {
			queryErr = err
		}
	}
	if queryErr != nil {
		return queryErr
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return sink.Commit()
}

// runBridgeAggregate reduces the stored rows selected by f with the same modes,
// grouping keys and row shape as `tracekit query --agg`, so a bridge summary and
// an NDJSON summary over the same events are comparable field by field. The
// output goes through writeAggResults, keeping every CLI format identical.
func runBridgeAggregate(store *bridge.Store, f tracekit.QueryFilter, mode, field,
	groupBy string, top int, format string, scanStats bool, stdout, stderr io.Writer) error {
	var (
		results []bridge.AggResult
		stats   tracekit.ScanStats
		err     error
	)
	if groupBy == "" {
		var one bridge.AggResult
		one, stats, err = store.Aggregate(f, mode, field)
		results = []bridge.AggResult{one}
	} else {
		results, stats, err = store.AggregateGroups(f, mode, field, groupBy, top)
	}
	if scanStats {
		if writeErr := writeQueryScanStats(stderr, stats); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	if err != nil {
		return err
	}
	rows := make([]aggResult, len(results))
	for i, res := range results {
		rows[i] = aggResult{
			Agg:     res.Agg,
			Field:   res.Field,
			GroupBy: res.GroupBy,
			Group:   res.Group,
			Events:  res.Events,
			Samples: res.Samples,
			Skipped: res.Skipped,
			Value:   res.Value,
		}
	}
	w := bufio.NewWriterSize(stdout, 64<<10)
	if err := writeAggResults(w, rows, format, groupBy != ""); err != nil {
		return err
	}
	return w.Flush()
}

func runBridgeStats(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bridge stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "SQLite database path (required)")
	by := fs.String("by", "event", "group by "+bridge.GroupDimensions)
	top := fs.Int("top", 10, "limit event/level rows (0 = all)")
	asJSON := fs.Bool("json", false, "emit one JSON object")
	var outOpts outputOptions
	addOutputFlags(fs, &outOpts)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *db == "" {
		return errors.New("bridge stats: --db is required")
	}
	if err := requireBridgeDB("stats", *db); err != nil {
		return err
	}
	if *top < 0 {
		return errors.New("bridge stats: --top must be >= 0")
	}
	groupDim, err := bridge.NormalizeGroupDimension(*by)
	if err != nil {
		return fmt.Errorf("bridge stats: %w", err)
	}
	if err := outOpts.validate(); err != nil {
		return err
	}

	store, err := bridge.Open(*db)
	if err != nil {
		return err
	}
	defer store.Close()
	st, err := store.Stats()
	if err != nil {
		return err
	}
	groups, err := store.GroupCounts(groupDim)
	if err != nil {
		return err
	}

	sink, err := openOutput(stdout, outOpts)
	if err != nil {
		return err
	}
	defer sink.Abort()
	w := sink.Writer()

	if *asJSON {
		payload := struct {
			bridge.Stats
			By     string           `json:"by"`
			Groups map[string]int64 `json:"groups,omitempty"`
		}{Stats: st, By: groupDim, Groups: groups}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err != nil {
			return err
		}
		return sink.Commit()
	}

	fmt.Fprintf(w, "db\t%s\n", st.Path)
	fmt.Fprintf(w, "sources\t%d\n", st.Sources)
	fmt.Fprintf(w, "events\t%d\n", st.Events)
	fmt.Fprintf(w, "bytes\t%d\n", st.Bytes)
	fmt.Fprintf(w, "range\t%s .. %s\n", nsTime(st.FromNS), nsTime(st.ToNS))
	// level and event keep their dedicated rows (a level row is severity
	// ordered); the remaining dimensions emit a single group row labelled with
	// the canonical dimension, matching `tracekit stats --by`.
	switch groupDim {
	case "", "none":
	case "level":
		printCounts(w, "level", st.Levels, *top)
	case "event":
		printCounts(w, "event", st.EventsByName, *top)
	default:
		fmt.Fprintf(w, "%s\t%s\n", groupDim, formatCounts(groups, *top, keyOrder))
	}
	return sink.Commit()
}

func printCounts(w io.Writer, label string, counts map[string]int64, top int) {
	pairs := sortCounts(counts, keyOrder)
	if top > 0 && len(pairs) > top {
		pairs = pairs[:top]
	}
	for _, p := range pairs {
		fmt.Fprintf(w, "%s\t%s=%d\n", label, p.Key, p.Count)
	}
}

func runBridgeInfo(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bridge info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "SQLite database path (required)")
	asJSON := fs.Bool("json", false, "emit a JSON array")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *db == "" {
		return errors.New("bridge info: --db is required")
	}
	if err := requireBridgeDB("info", *db); err != nil {
		return err
	}
	store, err := bridge.Open(*db)
	if err != nil {
		return err
	}
	defer store.Close()
	sources, err := store.Sources()
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(sources)
	}
	if len(sources) == 0 {
		fmt.Fprintln(stdout, "no ingested sources")
		return nil
	}
	for _, s := range sources {
		fmt.Fprintf(stdout, "%s offset=%d size=%d lines=%d updated=%s\n",
			s.Source, s.Offset, s.Size, s.LineNo, nsTime(s.UpdatedNS))
	}
	return nil
}

// nsTime renders a unix-nano timestamp, printing "-" for the zero value so
// empty databases stay readable.
func nsTime(ns int64) string {
	if ns == 0 {
		return "-"
	}
	return time.Unix(0, ns).UTC().Format(time.RFC3339Nano)
}
