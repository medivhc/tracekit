package tracekit

import (
	"strconv"
	"testing"
)

// samplingSink keeps the gate-only loop observable so the compiler cannot drop
// the modulo work. It is only written from benchmarks.
var samplingSink int64

// BenchmarkEmitSampled measures application-level sampling: every logical
// operation pays the sampler gate, but only one call in N reaches the ring.
// The ratios mirror the values used by the fleet integrations (fwdstack emits
// one packet sample per four packets); comparing them with BenchmarkEmit shows
// what sampling buys and what the gate itself costs.
//
// The built-in ns/op is per logical operation (packet, request, span). The
// reported ns/emitted and emitted/s divide by the events that actually entered
// the ring, so the two views stay separable.
func BenchmarkEmitSampled(b *testing.B) {
	for _, ratio := range []int{1, 2, 4, 16, 64} {
		ratio := ratio
		b.Run("1/"+strconv.Itoa(ratio), func(b *testing.B) {
			tr, err := Init(Config{Capacity: defaultCapacity})
			if err != nil {
				b.Fatal(err)
			}
			defer tr.Close()
			b.ReportAllocs()
			b.ResetTimer()
			emitted := 0
			for i := 0; i < b.N; i++ {
				if i%ratio != 0 {
					continue
				}
				tr.Emit(LevelInfo, "queue.enqueue",
					Str("queue", "inbound"),
					Int("len", int64(i)),
					Bool("sampled", ratio > 1),
				)
				emitted++
			}
			b.StopTimer()
			if emitted > 0 {
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(emitted), "ns/emitted")
				b.ReportMetric(float64(emitted)/b.Elapsed().Seconds(), "emitted/s")
			}
		})
	}
}

// BenchmarkSamplingGate isolates the sampler decision from the ring write. It
// is the floor for any "emit one in N" scheme: if this is negligible against
// BenchmarkEmit, sampling overhead is decided entirely by the emit ratio.
func BenchmarkSamplingGate(b *testing.B) {
	for _, ratio := range []int{2, 4, 16, 64} {
		ratio := ratio
		b.Run("1/"+strconv.Itoa(ratio), func(b *testing.B) {
			var n int64
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i%ratio == 0 {
					n++
				}
			}
			b.StopTimer()
			samplingSink += n
		})
	}
}

// BenchmarkEmitBelowMinLevel measures the tracing tax when a service emits at
// a level the tracer was configured to drop. The call still enters Emit and
// checks the level, but never touches a ring slot, the clock or the encoder.
func BenchmarkEmitBelowMinLevel(b *testing.B) {
	tr, err := Init(Config{Capacity: defaultCapacity, MinLevel: LevelError})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Emit(LevelInfo, "http.request",
			Str("method", "GET"),
			Int("status", 200),
			Bool("sampled", false),
		)
	}
}

// BenchmarkEmitNilTracer measures the "compiled in but never initialised" path:
// package-level Emit before Init, a nil *Tracer, or an injection that was left
// unset. The nil check is the whole cost.
func BenchmarkEmitNilTracer(b *testing.B) {
	var tr *Tracer
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Emit(LevelInfo, "http.request",
			Str("method", "GET"),
			Int("status", 200),
			Bool("sampled", false),
		)
	}
}
