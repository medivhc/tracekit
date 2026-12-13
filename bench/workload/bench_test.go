package workload

import (
	"io"
	"path/filepath"
	"testing"
	"time"

	"medivhc/tracekit"
)

// BenchmarkIngestFixedWorkload measures the per-event emit cost using the same
// deterministic samples as the query benchmarks.
func BenchmarkIngestFixedWorkload(b *testing.B) {
	tr, err := tracekit.Init(tracekit.Config{
		Capacity:      1 << 20,
		Dir:           b.TempDir(),
		SegmentBytes:  1 << 30,
		FlushInterval: time.Hour,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		At(i % DefaultEvents).Emit(tr)
	}
	b.StopTimer()
	if err := tr.Flush(); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N), "ns/event")
}

// BenchmarkIngestFixedWorkloadFlush measures one full corpus pass through the
// ring and NDJSON writer. It is intentionally an operation benchmark: use a
// small -benchtime to keep the temporary output bounded.
func BenchmarkIngestFixedWorkloadFlush(b *testing.B) {
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	tr, err := tracekit.Init(tracekit.Config{
		Capacity:      DefaultEvents + 1024,
		Dir:           b.TempDir(),
		SegmentBytes:  1 << 30,
		FlushInterval: time.Hour,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		EmitAll(tr, DefaultEvents)
		if err := tr.Flush(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*DefaultEvents)/b.Elapsed().Seconds(), "events/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*DefaultEvents), "ns/event")
}

func queryBenchmark(b *testing.B, f tracekit.QueryFilter, want int) {
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	f.Dir = spec.Dir
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := tracekit.Scan(f, func(tracekit.Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkScanFixedWorkload streams the fixed corpus without retaining it.
func BenchmarkScanFixedWorkload(b *testing.B) {
	queryBenchmark(b, tracekit.QueryFilter{}, DefaultEvents)
}

// BenchmarkQueryFixedWorkload decodes and retains every event.
func BenchmarkQueryFixedWorkload(b *testing.B) {
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	f := tracekit.QueryFilter{Dir: spec.Dir}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs, err := tracekit.Query(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(evs) != DefaultEvents {
			b.Fatalf("events = %d, want %d", len(evs), DefaultEvents)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
	b.ReportMetric(float64(b.N*DefaultEvents)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkQueryFilteredFixedWorkload applies the level+event filters used by
// the documented CLI scenarios.
func BenchmarkQueryFilteredFixedWorkload(b *testing.B) {
	warn := tracekit.LevelWarn
	want := 0
	for i := 0; i < DefaultEvents; i++ {
		s := At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	queryBenchmark(b, tracekit.QueryFilter{MinLevel: &warn, Event: "http.request"}, want)
}

// BenchmarkQueryLimit100FixedWorkload measures the early-exit diagnostic path.
func BenchmarkQueryLimit100FixedWorkload(b *testing.B) {
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	f := tracekit.QueryFilter{Dir: spec.Dir, Limit: 100}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs, err := tracekit.Query(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(evs) != 100 {
			b.Fatalf("events = %d, want 100", len(evs))
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
}

// writeExportCorpus materializes the fixed corpus and returns its spec plus a
// filter rooted at the new directory.
func writeExportCorpus(b *testing.B) (Spec, tracekit.QueryFilter) {
	b.Helper()
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, DefaultSegmentBytes)
	if err != nil {
		b.Fatal(err)
	}
	return spec, tracekit.QueryFilter{Dir: spec.Dir}
}

func exportBenchmark(b *testing.B, format string, gzip bool) {
	spec, f := writeExportCorpus(b)
	opts := tracekit.ExportOptions{Format: format, Gzip: gzip}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := tracekit.Export(io.Discard, f, opts)
		if err != nil {
			b.Fatal(err)
		}
		if stats.Written != DefaultEvents {
			b.Fatalf("written = %d, want %d", stats.Written, DefaultEvents)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*DefaultEvents)/b.Elapsed().Seconds(), "events/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*DefaultEvents), "ns/event")
}

// BenchmarkExportJSONLFixedWorkload streams the fixed corpus as compact NDJSON.
func BenchmarkExportJSONLFixedWorkload(b *testing.B) {
	exportBenchmark(b, tracekit.ExportJSONL, false)
}

// BenchmarkExportJSONArrayFixedWorkload streams one JSON array document.
func BenchmarkExportJSONArrayFixedWorkload(b *testing.B) {
	exportBenchmark(b, tracekit.ExportJSONArray, false)
}

// BenchmarkExportCSVFixedWorkload streams the default CSV schema.
func BenchmarkExportCSVFixedWorkload(b *testing.B) {
	exportBenchmark(b, tracekit.ExportCSV, false)
}

// BenchmarkExportJSONLGzipFixedWorkload measures the default gzip encoder on
// top of the JSONL path.
func BenchmarkExportJSONLGzipFixedWorkload(b *testing.B) {
	exportBenchmark(b, tracekit.ExportJSONL, true)
}

// BenchmarkExportFilteredFixedWorkload exports only the warn+http subset used
// by the query benchmarks.
func BenchmarkExportFilteredFixedWorkload(b *testing.B) {
	spec, f := writeExportCorpus(b)
	warn := tracekit.LevelWarn
	f.MinLevel = &warn
	f.Event = "http.request"
	want := 0
	for i := 0; i < DefaultEvents; i++ {
		s := At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := tracekit.Export(io.Discard, f, tracekit.ExportOptions{})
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

// windowCorpus materializes a multi-segment corpus and returns a filter whose
// Since window only touches the tail segments, which is where a segment index
// can skip whole files.
func windowCorpus(b *testing.B) (Spec, tracekit.QueryFilter, int) {
	b.Helper()
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, 256<<10)
	if err != nil {
		b.Fatal(err)
	}
	if spec.Segments < 4 {
		b.Fatalf("window corpus has %d segments, want >= 4", spec.Segments)
	}
	f := tracekit.QueryFilter{
		Dir:   spec.Dir,
		Since: BaseTime.Add(18 * time.Second),
	}
	want := 0
	if err := tracekit.Scan(f, func(tracekit.Event) error { want++; return nil }); err != nil {
		b.Fatal(err)
	}
	if want == 0 || want == DefaultEvents {
		b.Fatalf("window matched %d events; not a selective window", want)
	}
	return spec, f, want
}

// BenchmarkBuildSegmentIndexFixedWorkload measures a full cold index build.
func BenchmarkBuildSegmentIndexFixedWorkload(b *testing.B) {
	spec, err := WriteNDJSON(b.TempDir(), DefaultEvents, 256<<10)
	if err != nil {
		b.Fatal(err)
	}
	f := tracekit.QueryFilter{Dir: spec.Dir}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx, err := tracekit.BuildSegmentIndex(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(idx.Segments) != spec.Segments {
			b.Fatalf("segments = %d, want %d", len(idx.Segments), spec.Segments)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "indexes/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*spec.Segments), "ns/segment")
}

// BenchmarkScanWindowUnindexedFixedWorkload is the comparison baseline for the
// indexed window scan: every segment is opened and scanned.
func BenchmarkScanWindowUnindexedFixedWorkload(b *testing.B) {
	spec, f, want := windowCorpus(b)
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := tracekit.Scan(f, func(tracekit.Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkScanWindowIndexedFixedWorkload loads metadata once and lets the
// index skip segments outside the time window.
func BenchmarkScanWindowIndexedFixedWorkload(b *testing.B) {
	_, f, want := windowCorpus(b)
	idx, err := tracekit.BuildSegmentIndex(f)
	if err != nil {
		b.Fatal(err)
	}
	f.Index = idx
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := tracekit.Scan(f, func(tracekit.Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*want)/b.Elapsed().Seconds(), "matched/s")
}

// BenchmarkLoadSegmentIndexFixedWorkload measures reading a persisted index.
func BenchmarkLoadSegmentIndexFixedWorkload(b *testing.B) {
	_, f, _ := windowCorpus(b)
	idx, err := tracekit.BuildSegmentIndex(f)
	if err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(b.TempDir(), tracekit.SegmentIndexFilename)
	if err := idx.Save(path); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		loaded, err := tracekit.LoadSegmentIndex(path)
		if err != nil {
			b.Fatal(err)
		}
		if len(loaded.Segments) != len(idx.Segments) {
			b.Fatalf("segments = %d, want %d", len(loaded.Segments), len(idx.Segments))
		}
	}
}

// BenchmarkExportWindowUnindexedFixedWorkload streams only the tail time
// window but opens and scans every segment. It is the cache-off baseline for
// the streaming export path.
func BenchmarkExportWindowUnindexedFixedWorkload(b *testing.B) {
	exportWindowBenchmark(b, false)
}

// BenchmarkExportWindowIndexedFixedWorkload reuses a prebuilt segment index so
// Export can skip segments outside the time window before decoding them.
func BenchmarkExportWindowIndexedFixedWorkload(b *testing.B) {
	exportWindowBenchmark(b, true)
}

func exportWindowBenchmark(b *testing.B, useIndex bool) {
	spec, f, want := windowCorpus(b)
	if useIndex {
		idx, err := tracekit.BuildSegmentIndex(f)
		if err != nil {
			b.Fatal(err)
		}
		f.Index = idx
	}
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := tracekit.Export(io.Discard, f, tracekit.ExportOptions{})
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
