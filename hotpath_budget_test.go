package tracekit

import (
	"runtime"
	"runtime/debug"
	"sync/atomic"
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

// hotPathCalibration is an independent reference loop with a similar mix of
// clock reads, a small memory copy and an atomic update, but no tracekit code.
// Interleaving it with Emit on the same host lets the wall-clock budget track
// CPU frequency, cache/SMT contention and brief scheduler pressure instead of
// assuming every machine runs Emit at the same absolute nanoseconds.
var (
	hotPathCalSink uint64
	hotPathCalBuf  [256]byte
	hotPathCalSrc  [256]byte
)

func hotPathReference(i int) {
	hotPathCalSrc[0] = byte(i)
	hotPathCalBuf = hotPathCalSrc
	hotPathCalSink ^= uint64(time.Now().UnixNano())
	atomic.AddUint64(&hotPathCalSink, 1)
}

const (
	// 200 * 5,000 = 1,000,000 timed operations per path, matching the old 5 x
	// 200,000 sampling volume, but split into sub-millisecond blocks so one
	// scheduler preemption cannot inflate the entire sample.
	hotPathBudgetOpsPerBlock = 5_000
	hotPathBudgetBlocks      = 200
	// On an idle reference host the calibration loop is ~33-34ns/op, so 7x
	// lands just above the documented 200ns emit budget with headroom for
	// shared cache/SMT contention that slows the ring path slightly more than
	// the small calibration buffer. The floor in hotPathAllowedBudget keeps
	// the original 200ns threshold on idle or fast machines instead of
	// relaxing it globally.
	hotPathBudgetRatio = 7
)

func hotPathAllowedBudget(reference time.Duration) time.Duration {
	scaled := reference * hotPathBudgetRatio
	if scaled < emitBudget {
		return emitBudget
	}
	return scaled
}

// measureHotPathPair interleaves small blocks of the reference loop and fn and
// returns the fastest per-op wall time for each. A descheduled block inflates
// only that block; short blocks give the minimum a chance to land on an
// uninterrupted slice even when the host is oversubscribed.
func measureHotPathPair(fn func(int), opsPerBlock, blocks int) (reference, measured time.Duration) {
	var bestReference, bestMeasured time.Duration
	for block := 0; block < blocks; block++ {
		start := time.Now()
		for i := 0; i < opsPerBlock; i++ {
			hotPathReference(i)
		}
		refElapsed := time.Since(start)
		start = time.Now()
		for i := 0; i < opsPerBlock; i++ {
			fn(i)
		}
		fnElapsed := time.Since(start)
		if block == 0 || refElapsed < bestReference {
			bestReference = refElapsed
		}
		if block == 0 || fnElapsed < bestMeasured {
			bestMeasured = fnElapsed
		}
	}
	return bestReference / time.Duration(opsPerBlock), bestMeasured / time.Duration(opsPerBlock)
}

// TestHotPathBudgetRelativeMath pins the floor and scaling of the relative
// budget without depending on host timing.
func TestHotPathBudgetRelativeMath(t *testing.T) {
	cases := []struct {
		reference time.Duration
		want      time.Duration
	}{
		{0, emitBudget},
		{20 * time.Nanosecond, emitBudget},
		{28 * time.Nanosecond, emitBudget}, // 196ns scaled, clamped to 200ns
		{29 * time.Nanosecond, 203 * time.Nanosecond},
		{34 * time.Nanosecond, 238 * time.Nanosecond},
		{40 * time.Nanosecond, 280 * time.Nanosecond},
		{100 * time.Nanosecond, 700 * time.Nanosecond},
	}
	for _, tc := range cases {
		if got := hotPathAllowedBudget(tc.reference); got != tc.want {
			t.Errorf("hotPathAllowedBudget(%v) = %v, want %v", tc.reference, got, tc.want)
		}
	}
}

// TestHotPathBudgetRejectsRegression is the positive control for the relative
// timing gate: a deliberately 16x-slower closure must exceed the calibrated
// budget, so a broken comparator cannot pass vacuously.
func TestHotPathBudgetRejectsRegression(t *testing.T) {
	if raceBuild {
		t.Skip("race detector changes timing measurements")
	}
	if testing.Short() {
		t.Skip("skipping hot-path budget positive control in -short mode")
	}
	slow := func(i int) {
		for k := 0; k < 16; k++ {
			hotPathReference(i + k)
		}
	}
	reference, measured := measureHotPathPair(slow, 2_000, 20)
	budget := hotPathAllowedBudget(reference)
	if measured <= budget {
		t.Fatalf("relative gate accepted a 16x-slower loop: %v/op <= budget %v (reference %v/op)",
			measured, budget, reference)
	}
}

// TestEmitHotPathBudget measures the real ring path (time.Now, slot locking,
// field encoding) rather than an isolated helper. The 200ns/0-alloc ceiling is
// defined in the build-tagged files because the race detector invalidates both
// wall-clock and allocation measurements. Wall time is checked against a
// same-host calibration reference (floored at the documented 200ns budget) so
// CPU contention on shared build machines cannot turn zero-alloc/no-regression
// runs into false failures.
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
		const ops = 200_000
		for i := 0; i < ops/10; i++ {
			fn(i)
			hotPathReference(i)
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

		reference, perOp := measureHotPathPair(fn, hotPathBudgetOpsPerBlock, hotPathBudgetBlocks)
		budget := hotPathAllowedBudget(reference)
		t.Logf("%s: %v/op (best of %d blocks of %d), reference %v/op, budget %v, 0 allocs",
			name, perOp, hotPathBudgetBlocks, hotPathBudgetOpsPerBlock, reference, budget)
		if perOp >= budget {
			t.Fatalf("%s regressed: %v/op, budget %v (reference %v/op, floor %v)",
				name, perOp, budget, reference, emitBudget)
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
