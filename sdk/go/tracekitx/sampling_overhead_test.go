package tracekitx

import (
	"strconv"
	"testing"
)

// BenchmarkSDKEmitSampled is the Runtime counterpart of
// tracekit.BenchmarkEmitSampled. It includes the nil/ready checks and the root
// span fallback that every call site pays before the core ring write.
func BenchmarkSDKEmitSampled(b *testing.B) {
	for _, ratio := range []int{1, 2, 4, 16, 64} {
		ratio := ratio
		b.Run("1/"+strconv.Itoa(ratio), func(b *testing.B) {
			rt, err := Init(Config{Capacity: 65536, Service: "bench"})
			if err != nil {
				b.Fatal(err)
			}
			defer rt.Close()
			b.ReportAllocs()
			b.ResetTimer()
			emitted := 0
			for i := 0; i < b.N; i++ {
				if i%ratio != 0 {
					continue
				}
				rt.EmitRoot(LevelInfo, "queue.enqueue",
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

// BenchmarkSDKEmitDisabled measures a runtime created with
// `<PREFIX>_TRACE=off` (or otherwise disabled): the wrapper must be a no-op
// before it reaches the tracer.
func BenchmarkSDKEmitDisabled(b *testing.B) {
	rt := &Runtime{disabled: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitRoot(LevelInfo, "http.request",
			Str("method", "GET"),
			Int("status", 200),
			Bool("sampled", false),
		)
	}
}

// BenchmarkSDKEmitClosed measures the post-Close tax: the runtime is still
// non-nil, so calls reach the tracer and are counted as rejected instead of
// silently disappearing. This is the path a long-lived process hits during
// graceful shutdown if a goroutine outlives Close.
func BenchmarkSDKEmitClosed(b *testing.B) {
	rt, err := Init(Config{Capacity: 65536, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitRoot(LevelInfo, "http.request",
			Str("method", "GET"),
			Int("status", 200),
			Bool("sampled", false),
		)
	}
}

// BenchmarkFieldBudgetValidate measures the opt-in pre-emit validation helper.
// It is not on the emit path; services that run it in CI or in a debug hook
// should know its cost relative to one Emit.
func BenchmarkFieldBudgetValidate(b *testing.B) {
	budget := DefaultFieldBudget()
	fields := []Field{
		Str("queue", "inbound"),
		Int("len", 42),
		Bool("sampled", false),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = budget.Validate("queue.enqueue", LevelInfo, fields...)
	}
}
