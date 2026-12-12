package tracekit

import (
	"runtime"
	"testing"
	"time"
)

// TestEmitHotPathBudget measures the real ring path (time.Now, slot locking,
// field encoding) rather than an isolated helper. The 200ns/0-alloc ceiling is
// defined in the build-tagged files because the race detector invalidates both
// wall-clock and allocation measurements.
func TestEmitHotPathBudget(t *testing.T) {
	if raceBuild {
		t.Skip("race detector changes timing and allocation measurements")
	}
	if testing.Short() {
		t.Skip("skipping hot-path budget in -short mode")
	}
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer tr.Close()

	measure := func(name string, fn func(i int)) {
		t.Helper()
		const (
			ops    = 200_000
			rounds = 3
		)
		for i := 0; i < ops/10; i++ {
			fn(i)
		}
		var best time.Duration
		for round := 0; round < rounds; round++ {
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			for i := 0; i < ops; i++ {
				fn(i)
			}
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			allocs := after.Mallocs - before.Mallocs
			if allocs != 0 {
				t.Fatalf("%s round %d allocated %d objects across %d ops, want 0",
					name, round+1, allocs, ops)
			}
			if round == 0 || elapsed < best {
				best = elapsed
			}
		}

		perOp := best / ops
		t.Logf("%s: %v/op (best of %d), 0 allocs", name, perOp, rounds)
		if perOp >= emitBudget {
			t.Fatalf("%s regressed: %v/op, budget %v", name, perOp, emitBudget)
		}
	}

	measure("Emit", func(i int) {
		tr.Emit(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
			Bool("sampled", false),
		)
	})

	span := tr.NewSpan(Span{})
	measure("EmitSpan", func(i int) {
		tr.EmitSpan(span, LevelDebug, "packet.drop",
			Str("reason", "ecn"),
			Uint("ifindex", uint64(i)),
			Dur("age", 1500),
		)
	})
}
