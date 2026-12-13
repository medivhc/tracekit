package tracekitx

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"medivhc/tracekit/bench/workload"
)

// BenchmarkSDKEmit measures the wrapper hot path: nil checks, root-span
// fallback and delegation to tracekit.Emit. It should stay allocation-free.
func BenchmarkSDKEmit(b *testing.B) {
	rt, err := Init(Config{Capacity: 65536, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitRoot(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
			Bool("sampled", false),
		)
	}
}

// BenchmarkSDKEmitError measures the error helper, which clips the message and
// merges one extra field without allocating for callers with <8 fields.
func BenchmarkSDKEmitError(b *testing.B) {
	rt, err := Init(Config{Capacity: 65536, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	boom := errors.New("upstream timeout")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitError(context.Background(), "ext.call.error", boom,
			Str("target", "upstream"),
			Int("code", 504),
		)
	}
}

// sdkSamplingBenchmark emits the same event under a runtime whose sampling
// state is fixed by the caller. Keeping the call identical means the only
// difference between the on/off variants is whether tracekit records the
// event.
func sdkSamplingBenchmark(b *testing.B, rt *Runtime) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitRoot(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
			Bool("sampled", false),
		)
	}
}

// BenchmarkSDKSamplingOff measures the TRACE=off path. InitFromEnv returns a
// disabled runtime in this case, so EmitRoot's ready() check short-circuits
// before any span or field work. This is the floor for trace overhead: the
// caller still pays the SDK call, but nothing is encoded or ringed.
func BenchmarkSDKSamplingOff(b *testing.B) {
	rt := &Runtime{disabled: true}
	sdkSamplingBenchmark(b, rt)
}

// BenchmarkSDKSamplingFiltered measures an enabled tracer whose MinLevel drops
// the emitted level before the ring. It isolates the wrapper and level-check
// cost: no encoding, no ring slot, no persistence.
func BenchmarkSDKSamplingFiltered(b *testing.B) {
	rt, err := Init(Config{
		Capacity: 65536,
		Service:  "bench",
		MinLevel: LevelError,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	sdkSamplingBenchmark(b, rt)
}

// BenchmarkSDKSamplingOn measures a fully enabled memory-only runtime, where
// the event is encoded and written into the ring. The delta against
// BenchmarkSDKSamplingOff is the cost of actually sampling the trace.
func BenchmarkSDKSamplingOn(b *testing.B) {
	rt, err := Init(Config{Capacity: 65536, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	sdkSamplingBenchmark(b, rt)
}

// sdkQueryCorpus materializes the shared fixed workload and returns a
// memory-only runtime. The query filter names the corpus directory explicitly,
// so Init's trace.start event (memory ring only) never enters the result.
func sdkQueryCorpus(b *testing.B, segmentBytes int64) (workload.Spec, *Runtime) {
	b.Helper()
	spec, err := workload.WriteNDJSON(b.TempDir(), workload.DefaultEvents, segmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	rt, err := Init(Config{Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { rt.Close() })
	return spec, rt
}

func sdkQueryBenchmark(b *testing.B, filter QueryFilter, want int, unit string) {
	spec, rt := sdkQueryCorpus(b, workload.DefaultSegmentBytes)
	filter.Dir = spec.Dir
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		events, err := rt.Query(filter)
		if err != nil {
			b.Fatal(err)
		}
		if len(events) != want {
			b.Fatalf("query returned %d events, want %d", len(events), want)
		}
	}
	b.StopTimer()
	if unit == "queries" {
		b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
		return
	}
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkSDKQueryAllFixedWorkload reads every event through Runtime.Query.
func BenchmarkSDKQueryAllFixedWorkload(b *testing.B) {
	sdkQueryBenchmark(b, QueryFilter{}, workload.DefaultEvents, "events")
}

// BenchmarkSDKQueryFilteredFixedWorkload reads the warn+http subset used by the
// export benchmarks, exercising level and event-name filtering.
func BenchmarkSDKQueryFilteredFixedWorkload(b *testing.B) {
	warn := LevelWarn
	want := 0
	for i := 0; i < workload.DefaultEvents; i++ {
		s := workload.At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	sdkQueryBenchmark(b, QueryFilter{MinLevel: &warn, Event: "http.request"}, want, "events")
}

// BenchmarkSDKQueryLimit100FixedWorkload measures the early-exit path.
func BenchmarkSDKQueryLimit100FixedWorkload(b *testing.B) {
	sdkQueryBenchmark(b, QueryFilter{Limit: 100}, 100, "queries")
}

func sdkWindowQueryBenchmark(b *testing.B, indexed bool) {
	// 256 KiB segments give the corpus enough files for the segment index to
	// skip most of them, matching the T-32/T-33 window setup.
	spec, rt := sdkQueryCorpus(b, 256<<10)
	since := workload.BaseTime.Add(18 * time.Second)
	want := 0
	for i := 0; i < workload.DefaultEvents; i++ {
		if workload.At(i).TimeNS >= since.UnixNano() {
			want++
		}
	}
	filter := QueryFilter{Dir: spec.Dir, Since: since}
	if indexed {
		idx, err := rt.BuildIndex(QueryFilter{Dir: spec.Dir})
		if err != nil {
			b.Fatal(err)
		}
		filter.Index = idx
	}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		events, err := rt.Query(filter)
		if err != nil {
			b.Fatal(err)
		}
		if len(events) != want {
			b.Fatalf("query returned %d events, want %d", len(events), want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkSDKQueryWindowUnindexedFixedWorkload scans the last 2s window
// without a segment index.
func BenchmarkSDKQueryWindowUnindexedFixedWorkload(b *testing.B) {
	sdkWindowQueryBenchmark(b, false)
}

// BenchmarkSDKQueryWindowIndexedFixedWorkload reuses an index built through
// Runtime.BuildIndex, so the SDK wrapper's index plumbing is included.
func BenchmarkSDKQueryWindowIndexedFixedWorkload(b *testing.B) {
	sdkWindowQueryBenchmark(b, true)
}

func sdkWindowExportBenchmark(b *testing.B, indexed bool) {
	spec, rt := sdkQueryCorpus(b, 256<<10)
	since := workload.BaseTime.Add(18 * time.Second)
	want := 0
	for i := 0; i < workload.DefaultEvents; i++ {
		if workload.At(i).TimeNS >= since.UnixNano() {
			want++
		}
	}
	filter := QueryFilter{Dir: spec.Dir, Since: since}
	if indexed {
		idx, err := rt.BuildIndex(QueryFilter{Dir: spec.Dir})
		if err != nil {
			b.Fatal(err)
		}
		filter.Index = idx
	}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := rt.Export(io.Discard, filter, ExportOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if int(stats.Written) != want {
			b.Fatalf("exported %d events, want %d", stats.Written, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkSDKExportWindowUnindexedFixedWorkload exports the last 2s window
// without a segment index, so every segment is scanned and the time filter
// rejects most events.
func BenchmarkSDKExportWindowUnindexedFixedWorkload(b *testing.B) {
	sdkWindowExportBenchmark(b, false)
}

// BenchmarkSDKExportWindowIndexedFixedWorkload exports the same window with a
// segment index built through Runtime.BuildIndex, letting the cache skip the
// segments that cannot contain the window.
func BenchmarkSDKExportWindowIndexedFixedWorkload(b *testing.B) {
	sdkWindowExportBenchmark(b, true)
}

// BenchmarkSDKAggregateP95FixedWorkload reduces the HTTP subset to p95(dur)
// through Runtime.Aggregate, the Go counterpart of the Python agg-p95 case.
func BenchmarkSDKAggregateP95FixedWorkload(b *testing.B) {
	spec, rt := sdkQueryCorpus(b, workload.DefaultSegmentBytes)
	f := QueryFilter{Dir: spec.Dir, Event: "http.request"}
	const want = 12_000
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := rt.Aggregate(f, AggP95, "dur")
		if err != nil {
			b.Fatal(err)
		}
		if res.Events != want || res.Samples != want || res.Skipped != 0 {
			b.Fatalf("aggregate = %+v, want %d samples and no skips", res, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "events/s")
}

func sdkStatsBenchmark(b *testing.B, capacity, occupancy int) {
	rt, err := Init(Config{Capacity: capacity, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	for i := 0; i < occupancy; i++ {
		rt.EmitRoot(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
		)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = rt.Stats()
	}
}

// BenchmarkSDKStatsEmpty measures Stats on a ring with only the two internal
// trace.start/span.start events.
func BenchmarkSDKStatsEmpty(b *testing.B) {
	sdkStatsBenchmark(b, 4096, 0)
}

// BenchmarkSDKStatsFull measures Stats at full ring occupancy, where RingLen
// and the sink segment counters are both populated.
func BenchmarkSDKStatsFull(b *testing.B) {
	sdkStatsBenchmark(b, 4096, 4096)
}

// sdkExportCorpus materializes the shared fixed workload and returns a
// memory-only runtime. Passing the corpus directory through QueryFilter keeps
// Init's trace.start event (memory ring only) out of the exported data while
// still exercising Runtime.Export/ExportFile's ready and filter defaults.
func sdkExportCorpus(b *testing.B) (workload.Spec, *Runtime) {
	b.Helper()
	spec, err := workload.WriteNDJSON(
		b.TempDir(), workload.DefaultEvents, workload.DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	rt, err := Init(Config{Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { rt.Close() })
	return spec, rt
}

func sdkExportBenchmark(b *testing.B, format string, gzip bool) {
	spec, rt := sdkExportCorpus(b)
	f := QueryFilter{Dir: spec.Dir}
	opts := ExportOptions{Format: format, Gzip: gzip}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := rt.Export(io.Discard, f, opts)
		if err != nil {
			b.Fatal(err)
		}
		if stats.Written != workload.DefaultEvents {
			b.Fatalf("written = %d, want %d", stats.Written, workload.DefaultEvents)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*workload.DefaultEvents)/b.Elapsed().Seconds(), "events/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*workload.DefaultEvents), "ns/event")
}

// BenchmarkSDKExportJSONLFixedWorkload streams the fixed corpus as compact
// NDJSON through tracekitx.Runtime.Export.
func BenchmarkSDKExportJSONLFixedWorkload(b *testing.B) {
	sdkExportBenchmark(b, ExportJSONL, false)
}

// BenchmarkSDKExportJSONArrayFixedWorkload streams one JSON array document.
func BenchmarkSDKExportJSONArrayFixedWorkload(b *testing.B) {
	sdkExportBenchmark(b, ExportJSONArray, false)
}

// BenchmarkSDKExportCSVFixedWorkload streams the stable CSV schema.
func BenchmarkSDKExportCSVFixedWorkload(b *testing.B) {
	sdkExportBenchmark(b, ExportCSV, false)
}

// BenchmarkSDKExportJSONLGzipFixedWorkload measures the gzip encoder on top of
// the JSONL path.
func BenchmarkSDKExportJSONLGzipFixedWorkload(b *testing.B) {
	sdkExportBenchmark(b, ExportJSONL, true)
}

// BenchmarkSDKExportFilteredFixedWorkload exports only the warn+http subset
// used by the query benchmarks.
func BenchmarkSDKExportFilteredFixedWorkload(b *testing.B) {
	spec, rt := sdkExportCorpus(b)
	warn := LevelWarn
	f := QueryFilter{Dir: spec.Dir, MinLevel: &warn, Event: "http.request"}
	want := 0
	for i := 0; i < workload.DefaultEvents; i++ {
		s := workload.At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := rt.Export(io.Discard, f, ExportOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if int(stats.Written) != want {
			b.Fatalf("written = %d, want %d", stats.Written, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkSDKExportFileJSONLFixedWorkload covers the path-based wrapper:
// temporary-file write, chmod and atomic rename in addition to encoding.
func BenchmarkSDKExportFileJSONLFixedWorkload(b *testing.B) {
	spec, rt := sdkExportCorpus(b)
	f := QueryFilter{Dir: spec.Dir}
	outDir := b.TempDir()
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		path := filepath.Join(outDir, "export.jsonl")
		stats, err := rt.ExportFile(path, f, ExportOptions{
			Format:    ExportJSONL,
			Overwrite: true,
		})
		if err != nil {
			b.Fatal(err)
		}
		if stats.Written != workload.DefaultEvents {
			b.Fatalf("written = %d, want %d", stats.Written, workload.DefaultEvents)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*workload.DefaultEvents)/b.Elapsed().Seconds(), "events/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*workload.DefaultEvents), "ns/event")
}
