package tracekitx

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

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
