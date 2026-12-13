package tracekit

import (
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

// sampleAllocsPerOp reports testing.AllocsPerRun for fn using the same integer
// per-op accounting as the budget test. AllocsPerRun pins GOMAXPROCS(1) while
// sampling and divides by ops as an integer, so one stray runtime allocation
// cannot become a false positive while a genuine per-op allocation still
// reports at least 1.
func sampleAllocsPerOp(fn func(i int), ops int) float64 {
	next := 0
	return testing.AllocsPerRun(ops, func() {
		fn(next)
		next++
	})
}

// TestEmitHotPathAllocSamplingDeterministic guards the sampling method itself.
// The budget test must not go back to a raw MemStats delta, which counted
// stray GC/background allocations on multi-P machines and failed even though
// Emit never allocated. Repeated samples must all be zero, and a deliberately
// allocating closure must be detected so the assertion cannot pass vacuously.
func TestEmitHotPathAllocSamplingDeterministic(t *testing.T) {
	if raceBuild {
		t.Skip("race detector changes allocation accounting")
	}
	if testing.Short() {
		t.Skip("skipping hot-path allocation sampling in -short mode")
	}
	tr, err := Init(Config{Capacity: defaultCapacity})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer tr.Close()

	const (
		ops    = 50_000
		rounds = 10
	)
	emit := func(i int) {
		tr.Emit(LevelInfo, "queue.enqueue",
			Str("queue", "inbound"),
			Int("len", int64(i)),
			Bool("sampled", false),
		)
	}
	for round := 0; round < rounds; round++ {
		if allocs := sampleAllocsPerOp(emit, ops); allocs != 0 {
			t.Fatalf("round %d: Emit sampled %v allocs/op across %d ops, want 0",
				round+1, allocs, ops)
		}
	}

	// Positive control: the sampler still sees a real per-op allocation, so a
	// zero result above is meaningful rather than an artifact of the method.
	if allocs := sampleAllocsPerOp(func(int) {
		allocSamplingSink = make([]byte, 1)
	}, 1); allocs == 0 {
		t.Fatal("allocation sampler did not detect a mandatory heap allocation")
	}
}

// allocSamplingSink forces the positive-control allocation to escape.
var allocSamplingSink []byte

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
			rounds = 5
		)
		for i := 0; i < ops/10; i++ {
			fn(i)
		}

		// Allocation budget. sampleAllocsPerOp uses testing.AllocsPerRun, which
		// pins GOMAXPROCS(1) while sampling, so allocations made by the
		// runtime's GC workers or by other goroutines on additional Ps cannot
		// be mistaken for a hot-path allocation. The previous raw Mallocs delta
		// around a timed loop was flaky for exactly that reason: one stray
		// object every few runs, even though Emit itself never allocated.
		allocs := sampleAllocsPerOp(fn, ops)
		if allocs != 0 {
			t.Fatalf("%s allocated %v objects per op across %d ops, want 0",
				name, allocs, ops)
		}

		// Time the hot loop with automatic GC paused: the path under test
		// allocates nothing, so GC has no useful work to do, and letting the
		// background workers run during the timed window only adds noise on a
		// busy machine. Restore the previous setting when measure returns.
		runtime.GC()
		oldGC := debug.SetGCPercent(-1)
		defer debug.SetGCPercent(oldGC)

		var best time.Duration
		for round := 0; round < rounds; round++ {
			start := time.Now()
			for i := 0; i < ops; i++ {
				fn(i)
			}
			elapsed := time.Since(start)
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
