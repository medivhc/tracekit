package tracekit

import "testing"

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
