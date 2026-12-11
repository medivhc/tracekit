package tracekitx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
)

func TestRuntimeConcurrentWriters(t *testing.T) {
	const goroutines = 16
	const perG = 1000
	rt, err := Init(Config{Capacity: 1 << 16, Service: "concurrent"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func(g int) {
			defer wg.Done()
			span := rt.Child(rt.Root(), "worker")
			for i := 0; i < perG; i++ {
				rt.Emit(span, LevelInfo, "concurrent.event",
					Int("g", int64(g)),
					Int("i", int64(i)),
				)
			}
			rt.End(span)
		}(g)
	}
	wg.Wait()

	st := rt.Stats()
	// trace.start + root span.start + (span.start, span.end) per worker +
	// business events.
	want := uint64(2 + goroutines*2 + goroutines*perG)
	if st.Emitted != want {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, want)
	}
	if st.Dropped != 0 {
		t.Fatalf("Dropped = %d, want 0", st.Dropped)
	}
	evs := rt.Snapshot()
	if len(evs) != int(want) {
		t.Fatalf("Snapshot len = %d, want %d", len(evs), want)
	}
	perWorker := make([]int, goroutines)
	for _, ev := range evs {
		if ev.Name != "concurrent.event" {
			continue
		}
		g, err := parseInt(ev.KV["g"])
		if err != nil || g < 0 || g >= goroutines {
			t.Fatalf("bad g %v: %v", ev.KV["g"], err)
		}
		perWorker[g]++
	}
	for g, n := range perWorker {
		if n != perG {
			t.Fatalf("worker %d emitted %d events, want %d", g, n, perG)
		}
	}
}

func TestRuntimeRingFullDropCount(t *testing.T) {
	const capacity = 1024
	const events = 10000
	rt, err := Init(Config{Capacity: capacity, Service: "drop"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	for i := 0; i < events; i++ {
		rt.Info("drop.event", Int("i", int64(i)))
	}
	st := rt.Stats()
	total := uint64(2 + events) // trace.start + root span.start + business events
	if st.Emitted != total {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, total)
	}
	if st.Dropped != total-capacity {
		t.Fatalf("Dropped = %d, want %d", st.Dropped, total-capacity)
	}
	if got := rt.Dropped(); got != st.Dropped {
		t.Fatalf("Runtime.Dropped = %d, want %d", got, st.Dropped)
	}
	if got := len(rt.Snapshot()); got != capacity {
		t.Fatalf("Snapshot len = %d, want %d", got, capacity)
	}
	if rt.Rejected() != 0 {
		t.Fatalf("Rejected = %d, want 0", rt.Rejected())
	}
}

func TestRuntimeCloseSemantics(t *testing.T) {
	rt, err := Init(Config{Capacity: 64, Service: "close"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	rt.Info("before.close")
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// trace.start + root span.start + before.close + trace.stop
	emitted := rt.Stats().Emitted
	if emitted != 4 {
		t.Fatalf("Emitted after close = %d, want 4", emitted)
	}
	if rt.Enabled() {
		t.Fatal("Enabled = true after Close")
	}
	if !rt.Closed() {
		t.Fatal("Closed = false after Close")
	}

	for i := 0; i < 5; i++ {
		rt.Info("after.close", Int("i", int64(i)))
	}
	st := rt.Stats()
	if st.Emitted != emitted {
		t.Fatalf("Emitted = %d after close, want %d", st.Emitted, emitted)
	}
	if st.Rejected != 5 {
		t.Fatalf("Rejected = %d, want 5", st.Rejected)
	}
	if !st.Closed {
		t.Fatal("Stats.Closed = false")
	}
	if err := rt.Flush(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Flush after close = %v, want ErrClosed", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := rt.LastError(); err != nil {
		t.Fatalf("LastError after close = %v", err)
	}
	if got := len(rt.Snapshot()); got == 0 {
		t.Fatal("Snapshot unavailable after close")
	}
}

func TestEmitErrorDoesNotMutateCallerKV(t *testing.T) {
	rt, err := Init(Config{Capacity: 64, Service: "err"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	backing := make([]Field, 2, 2)
	backing[0] = Str("queue", "inbound")
	backing[1] = Str("sentinel", "keep")
	rt.EmitError(ctx, "queue.error", errors.New("ring full"), backing[:1]...)
	if backing[1].Key != "sentinel" || backing[1].Str != "keep" {
		t.Fatalf("EmitError mutated caller slice: %+v", backing[1])
	}
	var found bool
	for _, ev := range rt.Snapshot() {
		if ev.Name != "queue.error" {
			continue
		}
		found = true
		if got, _ := ev.KV["error"].(string); got != "ring full" {
			t.Fatalf("error field = %v", ev.KV["error"])
		}
	}
	if !found {
		t.Fatal("queue.error event missing")
	}
}

func TestNewMinimalAndPersistence(t *testing.T) {
	dir := t.TempDir()
	rt, err := New("minimal", dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !rt.Enabled() || rt.Service() != "minimal" || rt.Dir() != dir {
		t.Fatalf("runtime = enabled=%v service=%q dir=%q", rt.Enabled(), rt.Service(), rt.Dir())
	}
	rt.Info("minimal.info", Int("n", 1))
	rt.Warn("minimal.warn", Int("n", 2))
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	evs, err := rt.Query(QueryFilter{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) < 4 {
		t.Fatalf("persisted %d events, want >= 4 (start/info/warn/stop)", len(evs))
	}
	names := map[string]bool{}
	for _, ev := range evs {
		names[ev.Name] = true
	}
	for _, want := range []string{"trace.start", "minimal.info", "minimal.warn", "trace.stop"} {
		if !names[want] {
			t.Fatalf("missing %q in %v", want, names)
		}
	}
}

func parseInt(v any) (int, error) {
	if n, ok := v.(json.Number); ok {
		x, err := strconv.Atoi(n.String())
		return x, err
	}
	return 0, fmt.Errorf("parseInt: unsupported type %T", v)
}

func TestEmitErrorZeroAlloc(t *testing.T) {
	rt, err := Init(Config{Capacity: 256, Service: "alloc"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()
	boom := errors.New("upstream timeout")
	allocs := testing.AllocsPerRun(1000, func() {
		rt.EmitError(ctx, "ext.call.error", boom,
			Str("target", "upstream"),
			Int("code", 504),
		)
	})
	if allocs != 0 {
		t.Fatalf("EmitError allocs = %v, want 0", allocs)
	}
}

func TestDisabledRuntimeClose(t *testing.T) {
	t.Setenv("DISABLED_TRACE", "off")
	rt, err := InitFromEnv("DISABLED", "disabled")
	if err != nil {
		t.Fatalf("InitFromEnv: %v", err)
	}
	if rt.Enabled() {
		t.Fatal("disabled runtime enabled")
	}
	rt.Info("noop")
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if rt.Enabled() {
		t.Fatal("Enabled after Close")
	}
	if !rt.Closed() {
		t.Fatal("Closed after Close")
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush on disabled runtime = %v, want nil", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}
