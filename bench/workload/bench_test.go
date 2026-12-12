package workload

import (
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
	b.ReportMetric(float64(b.N*DefaultEvents)/b.Elapsed().Seconds(), "events/s")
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
