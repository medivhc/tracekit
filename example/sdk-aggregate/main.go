// Command sdk-aggregate is the runnable aggregation example for the Go SDK.
//
// It writes a deterministic dataset with three event families, then prints the
// shapes used by dashboards: counts by event, summed bytes, p95 latency, a
// top-N slice and the scalar modes. The same directory can be read by the
// Python SDK (sdk/python/examples/aggregate_report.py writes an equivalent
// dataset), and main_test.go compares both SDKs against the same segments.
//
//	go run ./example/sdk-aggregate -dir ./traces-sdk-agg
//	go run ./example/sdk-aggregate -dir ./traces-sdk-agg -json
//	go run ./example/sdk-aggregate -dir ./traces-sdk-agg -read-only -json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

const (
	prefix      = "demo."
	serviceName = "sdk-aggregate"
)

// report is the machine-readable document printed by -json. Keys are stable:
// scripts and tests read scalar/groups/top2 without touching text output.
type report struct {
	Dir           string                           `json:"dir"`
	DatasetEvents int64                            `json:"dataset_events"`
	Scalar        map[string]tracekitx.AggResult   `json:"scalar"`
	Groups        map[string][]tracekitx.AggResult `json:"groups"`
	Top2          []tracekitx.AggResult            `json:"top2"`
}

func main() {
	dir := flag.String("dir", "./traces-sdk-agg", "NDJSON segment directory")
	asJSON := flag.Bool("json", false, "print one JSON document for scripts")
	readOnly := flag.Bool("read-only", false, "aggregate an existing directory instead of writing the demo dataset")
	flag.Parse()
	if err := run(*dir, *readOnly, *asJSON, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "sdk-aggregate: %v\n", err)
		os.Exit(1)
	}
}

func run(dir string, readOnly, asJSON bool, out io.Writer) error {
	if !readOnly {
		if err := writeDemo(dir); err != nil {
			return err
		}
	}

	// Aggregation only needs a Runtime handle: the explicit Dir on the filter
	// selects the segments, so -read-only never appends trace.start/trace.stop
	// events to the directory it is inspecting.
	rt, err := tracekitx.Init(tracekitx.Config{
		Capacity: 256,
		Service:  serviceName,
	})
	if err != nil {
		return err
	}
	defer rt.Close()

	filter := tracekit.QueryFilter{Dir: dir, Event: prefix + "*"}
	rep := report{
		Dir:    dir,
		Scalar: map[string]tracekitx.AggResult{},
		Groups: map[string][]tracekitx.AggResult{},
	}
	for _, mode := range []string{
		tracekitx.AggCount, tracekitx.AggSum, tracekitx.AggAvg, tracekitx.AggP95,
	} {
		row, err := rt.Aggregate(filter, mode, "dur")
		if err != nil {
			return err
		}
		rep.Scalar[mode] = row
	}
	rep.DatasetEvents = rep.Scalar[tracekitx.AggCount].Events

	for _, spec := range []struct {
		key   string
		mode  string
		field string
		top   int
		store func([]tracekitx.AggResult)
	}{
		{key: "count", mode: tracekitx.AggCount, store: func(rows []tracekitx.AggResult) { rep.Groups["count"] = rows }},
		{key: "sum_bytes", mode: tracekitx.AggSum, field: "bytes", store: func(rows []tracekitx.AggResult) { rep.Groups["sum_bytes"] = rows }},
		{key: "p95_dur", mode: tracekitx.AggP95, field: "dur", store: func(rows []tracekitx.AggResult) { rep.Groups["p95_dur"] = rows }},
	} {
		rows, err := rt.AggregateGroups(filter, spec.mode, spec.field, "event", spec.top)
		if err != nil {
			return err
		}
		spec.store(rows)
	}
	top2, err := rt.AggregateGroups(filter, tracekitx.AggCount, "", "event", 2)
	if err != nil {
		return err
	}
	rep.Top2 = top2

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	writeText(out, rep)
	return nil
}

// writeDemo emits a fixed event mix. It mirrors
// sdk/python/examples/aggregate_report.py: three HTTP requests, three database
// queries (one intentionally without dur) and two queue enqueues. Numeric
// fields are integers; dur is a time.Duration that the SDK stores as ns.
func writeDemo(dir string) error {
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir:           dir,
		Capacity:      256,
		SegmentBytes:  1 << 20,
		FlushInterval: 5 * time.Millisecond,
		Service:       serviceName,
	})
	if err != nil {
		return err
	}
	for _, ev := range []struct {
		name string
		kv   []tracekit.Field
	}{
		{prefix + "http.request", []tracekit.Field{
			tracekit.Int("bytes", 100), tracekit.Dur("dur", 2*time.Millisecond), tracekit.Int("status", 200)}},
		{prefix + "http.request", []tracekit.Field{
			tracekit.Int("bytes", 200), tracekit.Dur("dur", 4*time.Millisecond), tracekit.Int("status", 200)}},
		{prefix + "http.request", []tracekit.Field{
			tracekit.Int("bytes", 300), tracekit.Dur("dur", 6*time.Millisecond), tracekit.Int("status", 500)}},
		{prefix + "db.query", []tracekit.Field{
			tracekit.Int("bytes", 40), tracekit.Str("table", "users"), tracekit.Dur("dur", 10*time.Millisecond)}},
		{prefix + "db.query", []tracekit.Field{
			tracekit.Int("bytes", 60), tracekit.Str("table", "orders"), tracekit.Dur("dur", 20*time.Millisecond)}},
		{prefix + "db.query", []tracekit.Field{
			tracekit.Int("bytes", 80), tracekit.Str("table", "audit")}},
		{prefix + "queue.enqueue", []tracekit.Field{
			tracekit.Int("bytes", 10), tracekit.Dur("dur", 1*time.Millisecond)}},
		{prefix + "queue.enqueue", []tracekit.Field{
			tracekit.Int("bytes", 20), tracekit.Dur("dur", 3*time.Millisecond)}},
	} {
		rt.EmitRoot(tracekitx.LevelInfo, ev.name, ev.kv...)
	}
	return rt.Close()
}

func writeText(out io.Writer, rep report) {
	fmt.Fprintf(out, "dir=%s dataset events=%d\n", rep.Dir, rep.DatasetEvents)
	for _, section := range []struct {
		title string
		rows  []tracekitx.AggResult
	}{
		{"count by event:", rep.Groups["count"]},
		{"sum bytes by event:", rep.Groups["sum_bytes"]},
		{"p95 dur by event:", rep.Groups["p95_dur"]},
		{"top 2 by count:", rep.Top2},
	} {
		fmt.Fprintln(out, section.title)
		for _, row := range section.rows {
			fmt.Fprintf(out, "  %s: %s (events=%d samples=%d skipped=%d)\n",
				row.Group, number(row.Value), row.Events, row.Samples, row.Skipped)
		}
	}
	fmt.Fprintln(out, "scalar (dur):")
	for _, mode := range []string{
		tracekitx.AggCount, tracekitx.AggSum, tracekitx.AggAvg, tracekitx.AggP95,
	} {
		row := rep.Scalar[mode]
		fmt.Fprintf(out, "  %s: %s (events=%d samples=%d skipped=%d)\n",
			mode, number(row.Value), row.Events, row.Samples, row.Skipped)
	}
	fmt.Fprintln(out, "csv export: tracekit query --dir "+rep.Dir+" --agg sum --agg-field bytes --group-by event --format csv")
}

func number(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%.6f", value)
}
