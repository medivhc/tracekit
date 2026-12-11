package tracekit

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
)

func newTracer(t *testing.T, cfg Config) *Tracer {
	t.Helper()
	tr, err := Init(cfg)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	return tr
}

func TestRingOverflowDropsOldestAndCountsExactly(t *testing.T) {
	const capacity = 1024
	const emitted = 3000
	tr := newTracer(t, Config{Capacity: capacity})

	for i := 0; i < emitted; i++ {
		tr.Emit(LevelInfo, "ring.event", Int("i", int64(i)))
	}

	st := tr.Stats()
	if st.Emitted != emitted {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, emitted)
	}
	if st.Dropped != emitted-capacity {
		t.Fatalf("Dropped = %d, want %d", st.Dropped, emitted-capacity)
	}
	if st.Capacity != capacity {
		t.Fatalf("Capacity = %d, want %d", st.Capacity, capacity)
	}

	evs := tr.Snapshot()
	if len(evs) != capacity {
		t.Fatalf("Snapshot len = %d, want %d", len(evs), capacity)
	}
	if got := valueString(evs[0].KV["i"]); got != fmt.Sprint(emitted-capacity) {
		t.Fatalf("oldest retained i = %s, want %d", got, emitted-capacity)
	}
	if got := valueString(evs[len(evs)-1].KV["i"]); got != fmt.Sprint(emitted-1) {
		t.Fatalf("newest retained i = %s, want %d", got, emitted-1)
	}
}

func TestEmitZeroAlloc(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 1 << 16})
	span := tr.NewSpan(Span{})

	tests := []struct {
		name string
		fn   func()
	}{
		{"EmitNoFields", func() { tr.Emit(LevelInfo, "hot.event") }},
		{"EmitThreeFields", func() {
			tr.Emit(LevelInfo, "hot.event", Str("key", "value"), Int("n", 42), Bool("ok", true))
		}},
		{"EmitSpanFields", func() {
			tr.EmitSpan(span, LevelWarn, "hot.span", Str("queue", "in"), Uint("len", 99), Float("ratio", 1.5))
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if allocs := testing.AllocsPerRun(1000, tc.fn); allocs != 0 {
				t.Fatalf("AllocsPerRun = %v, want 0", allocs)
			}
		})
	}
}

func TestEmitTruncatesOversizedPayload(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 64})
	longName := make([]byte, maxNameBytes+20)
	for i := range longName {
		longName[i] = 'n'
	}
	longValue := make([]byte, maxKVBytes+50)
	for i := range longValue {
		longValue[i] = 'v'
	}
	tr.Emit(LevelInfo, string(longName), Str("big", string(longValue)), Str("after", "not-written"))

	st := tr.Stats()
	if st.Truncated != 1 {
		t.Fatalf("Truncated = %d, want 1", st.Truncated)
	}
	evs := tr.Snapshot()
	if len(evs) != 1 || !evs[0].Truncated {
		t.Fatalf("event not marked truncated: %+v", evs)
	}
	if len(evs[0].Name) != maxNameBytes {
		t.Fatalf("name len = %d, want %d", len(evs[0].Name), maxNameBytes)
	}
}

func TestMinLevelFilter(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 64, MinLevel: LevelWarn})
	tr.Emit(LevelInfo, "below")
	tr.Emit(LevelWarn, "at")
	tr.Emit(LevelError, "above")
	st := tr.Stats()
	if st.Emitted != 2 {
		t.Fatalf("Emitted = %d, want 2", st.Emitted)
	}
	evs := tr.Snapshot()
	if len(evs) != 2 || evs[0].Name != "at" || evs[1].Name != "above" {
		t.Fatalf("unexpected events: %+v", evs)
	}
}

func TestConcurrentEmitStress(t *testing.T) {
	const goroutines = 8
	const perG = 4000
	tr := newTracer(t, Config{Capacity: 1 << 16})

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				tr.Emit(LevelDebug, "concurrent.event", Int("g", int64(g)), Int("i", int64(i)))
			}
		}(g)
	}
	wg.Wait()

	st := tr.Stats()
	if st.Emitted != goroutines*perG {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, goroutines*perG)
	}
	if st.Dropped != 0 {
		t.Fatalf("Dropped = %d, want 0 (ring is large enough)", st.Dropped)
	}
	evs := tr.Snapshot()
	if len(evs) != goroutines*perG {
		t.Fatalf("Snapshot len = %d, want %d", len(evs), goroutines*perG)
	}
	seen := make([]int, goroutines)
	for _, ev := range evs {
		g, err := parseIntAny(ev.KV["g"])
		if err != nil || g < 0 || g >= goroutines {
			t.Fatalf("bad g %v (%v)", ev.KV["g"], err)
		}
		seen[g]++
	}
	for g, n := range seen {
		if n != perG {
			t.Fatalf("goroutine %d contributed %d events, want %d", g, n, perG)
		}
	}
}

func TestConcurrentSnapshotWithWriters(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 4096})
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for r := 0; r < 4; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					snap := tr.Snapshot()
					if len(snap) > 4096 {
						t.Errorf("snapshot len %d > capacity", len(snap))
						return
					}
				}
			}
		}()
	}

	var writers sync.WaitGroup
	for g := 0; g < 4; g++ {
		writers.Add(1)
		go func(g int) {
			defer writers.Done()
			for i := 0; i < 5000; i++ {
				tr.Emit(LevelInfo, "snap.event", Int("g", int64(g)), Int("i", int64(i)))
			}
		}(g)
	}
	writers.Wait()
	close(stop)
	readers.Wait()

	if got := tr.Stats().Emitted; got != 20000 {
		t.Fatalf("Emitted = %d, want 20000", got)
	}
	// No writer remains. Snapshot can still lag capacity because a producer
	// that lost a TryLock against a concurrent reader intentionally dropped
	// its event; the invariant is only that the ring never exceeds capacity.
	if got := len(tr.Snapshot()); got <= 0 || got > 4096 {
		t.Fatalf("final Snapshot len = %d, want 1..4096", got)
	}
	if st := tr.Stats(); st.Dropped < 20000-4096 {
		t.Fatalf("Dropped = %d, want at least %d", st.Dropped, 20000-4096)
	}
}

func TestDropCountWithConcurrentProducers(t *testing.T) {
	const capacity = 512
	const goroutines = 4
	const perG = 1000
	tr := newTracer(t, Config{Capacity: capacity})

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perG; i++ {
				tr.Emit(LevelInfo, "drop.event", Int("i", int64(i)))
			}
		}()
	}
	wg.Wait()

	st := tr.Stats()
	total := uint64(goroutines * perG)
	if st.Emitted != total {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, total)
	}
	// With no consumer readPos stays at zero, so every event beyond the ring
	// capacity is an eviction. Concurrent producers may additionally lose an
	// event to a same-slot TryLock race, so Dropped can exceed the lower bound
	// but can never exceed the number of emitted events. The exact-equality
	// case is covered by TestRingOverflowDropsOldestAndCountsExactly.
	if st.Dropped < total-capacity {
		t.Fatalf("Dropped = %d, want at least %d", st.Dropped, total-capacity)
	}
	if st.Dropped > total {
		t.Fatalf("Dropped = %d, want <= %d", st.Dropped, total)
	}
	if got := len(tr.Snapshot()); got == 0 || got > capacity {
		t.Fatalf("Snapshot len = %d, want 1..%d", got, capacity)
	}
}

func parseIntAny(v any) (int, error) {
	return strconv.Atoi(valueString(v))
}
