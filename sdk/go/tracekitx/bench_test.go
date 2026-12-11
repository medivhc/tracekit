package tracekitx

import "testing"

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
