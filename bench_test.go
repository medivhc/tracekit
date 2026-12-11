package tracekit

import (
	"testing"
	"time"
)

// BenchmarkEmit measures the hot path including time.Now, slot locking and kv
// encoding. The ring wraps during long benchmarks; wrapping is intentionally
// part of the measurement because it is the steady state of a busy service.
func BenchmarkEmit(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Emit(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
			Bool("sampled", false),
		)
	}
}

func BenchmarkEmitSpan(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	span := tr.NewSpan(Span{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.EmitSpan(span, LevelDebug, "packet.drop",
			Str("reason", "ecn"),
			Uint("ifindex", 7),
			Dur("age", 1500),
		)
	}
}

// BenchmarkEmitParallel measures the multi-writer path: every goroutine emits
// into the same ring. It is the T-04 regression guard for concurrent safety
// and per-event cost under contention.
func BenchmarkEmitParallel(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			tr.Emit(LevelInfo, "queue.enqueue",
				Str("queue", "inbound"),
				Int("len", int64(i)),
			)
			i++
		}
	})
}

// BenchmarkEmitAfterClose measures the rejection path: Emit checks the closed
// watermark, counts the event as Rejected and returns without touching a slot.
func BenchmarkEmitAfterClose(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		b.Fatal(err)
	}
	if err := tr.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Emit(LevelInfo, "after.close")
	}
}

// BenchmarkSnapshot measures a full ring read (decoding every resident event to
// Event values), which is the in-memory query path.
func BenchmarkSnapshot(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	for i := 0; i < defaultCapacity; i++ {
		tr.Emit(LevelInfo, "ring.query",
			Str("queue", "inbound"),
			Int("i", int64(i)),
			Bool("sampled", false),
		)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs := tr.Snapshot()
		if len(evs) != defaultCapacity {
			b.Fatalf("snapshot len = %d, want %d", len(evs), defaultCapacity)
		}
	}
}

func BenchmarkNDJSONFlush(b *testing.B) {
	const batch = 2048
	dir := b.TempDir()
	tr, err := Init(Config{
		Dir:           dir,
		Capacity:      batch * 4,
		SegmentBytes:  1 << 30,
		FlushInterval: time.Hour,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ReportMetric(batch, "events/flush")
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		for j := 0; j < batch; j++ {
			tr.Emit(LevelInfo, "flush.bench",
				Str("queue", "inbound"),
				Int("i", int64(j)),
				Dur("age", 1500*time.Microsecond),
			)
		}
		b.StartTimer()
		if err := tr.Flush(); err != nil {
			b.Fatal(err)
		}
	}
}
