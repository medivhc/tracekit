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

// BenchmarkQuery measures end-to-end NDJSON query: open one 20k-event segment,
// decode every line, apply an event-name and kv filter, and build Event values.
func BenchmarkQuery(b *testing.B) {
	const events = 20000
	dir := b.TempDir()
	tr, err := Init(Config{
		Dir:           dir,
		Capacity:      events * 2,
		SegmentBytes:  1 << 30,
		FlushInterval: time.Hour,
	})
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < events; i++ {
		tr.Emit(LevelInfo, "bench.query",
			Str("queue", "inbound"),
			Str("path", "/v1/items"),
			Int("i", int64(i)),
		)
	}
	if err := tr.Close(); err != nil {
		b.Fatal(err)
	}
	f := QueryFilter{
		Dir:   dir,
		Event: "bench.query",
		KV:    []KVFilter{{Key: "queue", Value: "inbound"}},
	}
	b.ReportAllocs()
	b.ReportMetric(events, "events/query")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs, err := Query(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(evs) != events {
			b.Fatalf("query returned %d events, want %d", len(evs), events)
		}
	}
}

// BenchmarkNDJSONFlush measures the sink side only: a batch of events is put
// into the ring with the timer stopped, then drain + render + bufio flush is
// timed. Segment rotation is disabled to isolate the steady-state write path.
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
