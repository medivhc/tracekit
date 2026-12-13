package tracekitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medivhc/tracekit"
)

// T-42 regresses the parallel (multi-goroutine) SDK surface after the
// t41-par-sdk merge: package import, the core lifecycle, concurrent writers and
// the bounded error paths. The tests deliberately use only the public API so a
// future refactor cannot pass them by reaching into internals.

func TestT42ParallelImportAndInit(t *testing.T) {
	if Version == "" {
		t.Fatal("Version is empty")
	}
	dir := t.TempDir()
	rt, err := New("t42-import", dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !rt.Enabled() || rt.Closed() {
		t.Fatalf("fresh runtime enabled=%v closed=%v", rt.Enabled(), rt.Closed())
	}
	rt.Info("t42.import", Str("phase", "init"))

	// New emits the process root span.start and trace.start; Info adds one.
	if got := rt.Stats().Emitted; got != 3 {
		t.Fatalf("Emitted before close = %d, want 3", got)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st := rt.Stats()
	if !st.Closed || !st.Persist {
		t.Fatalf("stats closed=%v persist=%v", st.Closed, st.Persist)
	}
	if st.Written != st.Emitted {
		t.Fatalf("Written = %d, want Emitted %d", st.Written, st.Emitted)
	}
	if st.WriteErrors != 0 {
		t.Fatalf("WriteErrors = %d", st.WriteErrors)
	}
}

func TestT42ParallelWorkerPool(t *testing.T) {
	const (
		workers       = 8
		jobsPerWorker = 100
		retryEvery    = 10
	)
	dir := t.TempDir()
	rt, err := Init(Config{
		Dir:           dir,
		Capacity:      1 << 16,
		SegmentBytes:  1 << 20,
		FlushInterval: 5 * time.Millisecond,
		Service:       "t42-pool",
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for job := 0; job < jobsPerWorker; job++ {
				span := rt.Child(rt.Root(), "t42.job")
				if span.IsZero() {
					errs <- errors.New("zero span from Child")
					return
				}
				rt.Emit(span, LevelInfo, "t42.work",
					Int("worker", int64(w)), Int("job", int64(job)))
				if job%retryEvery == 0 {
					rt.Emit(span, LevelWarn, "t42.retry",
						Int("worker", int64(w)), Int("job", int64(job)))
				}
				rt.End(span)
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("worker: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	retriesPerWorker := (jobsPerWorker + retryEvery - 1) / retryEvery
	want := uint64(3 + workers*jobsPerWorker*3 + workers*retriesPerWorker)
	st := rt.Stats()
	if st.Emitted != want {
		t.Fatalf("Emitted = %d, want %d", st.Emitted, want)
	}
	if st.Dropped != 0 {
		t.Fatalf("Dropped = %d, want 0", st.Dropped)
	}
	if st.Rejected != 0 {
		t.Fatalf("Rejected = %d, want 0", st.Rejected)
	}
	if st.Written != want {
		t.Fatalf("Written = %d, want %d", st.Written, want)
	}
	if st.WriteErrors != 0 {
		t.Fatalf("WriteErrors = %d", st.WriteErrors)
	}

	events, err := rt.Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != int(want) {
		t.Fatalf("Query returned %d events, want %d", len(events), want)
	}
	workByWorker := make(map[int]int)
	retryByWorker := make(map[int]int)
	for _, ev := range events {
		if ev.Name != "t42.work" && ev.Name != "t42.retry" {
			continue
		}
		if ev.TraceID == 0 || ev.SpanID == 0 {
			t.Fatalf("%s event has zero ids: %+v", ev.Name, ev)
		}
		worker, err := parseInt(ev.KV["worker"])
		if err != nil {
			t.Fatalf("%s worker field = %#v: %v", ev.Name, ev.KV["worker"], err)
		}
		if ev.Name == "t42.work" {
			workByWorker[worker]++
		} else {
			retryByWorker[worker]++
		}
	}
	for w := 0; w < workers; w++ {
		if workByWorker[w] != jobsPerWorker {
			t.Fatalf("worker %d work events = %d, want %d", w, workByWorker[w], jobsPerWorker)
		}
		if retryByWorker[w] != retriesPerWorker {
			t.Fatalf("worker %d retry events = %d, want %d", w, retryByWorker[w], retriesPerWorker)
		}
	}
}

func TestT42ParallelContextPropagation(t *testing.T) {
	const (
		workers   = 6
		perWorker = 25
	)
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 1 << 14, Service: "t42-ctx"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			ctx, span := rt.Start(context.Background(), "t42.request")
			if ctx == nil || span.IsZero() {
				errs <- errors.New("Start returned nil context or zero span")
				return
			}
			for i := 0; i < perWorker; i++ {
				rt.EmitContext(ctx, LevelInfo, "t42.ctx",
					Int("worker", int64(w)), Int("i", int64(i)))
			}
			rt.EndContext(ctx)
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("worker: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	events, err := rt.Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	type traceState struct {
		events int
		trace  uint64
		start  bool
		end    bool
	}
	states := make(map[int]*traceState)
	for _, ev := range events {
		if ev.Name != "t42.ctx" && ev.Name != "span.start" && ev.Name != "span.end" {
			continue
		}
		raw, ok := ev.KV["worker"]
		if !ok {
			// span.start/span.end do not carry the worker field; attribute
			// them by trace below.
			continue
		}
		w, err := parseInt(raw)
		if err != nil {
			t.Fatalf("%s worker field = %#v: %v", ev.Name, raw, err)
		}
		st := states[w]
		if st == nil {
			st = &traceState{trace: ev.TraceID}
			states[w] = st
		}
		if ev.TraceID != st.trace {
			t.Fatalf("worker %d spans multiple traces: %d != %d", w, ev.TraceID, st.trace)
		}
		if ev.Name == "t42.ctx" {
			st.events++
		}
	}
	for w := 0; w < workers; w++ {
		st := states[w]
		if st == nil {
			t.Fatalf("worker %d has no events", w)
		}
		if st.events != perWorker {
			t.Fatalf("worker %d ctx events = %d, want %d", w, st.events, perWorker)
		}
	}
	// Every worker's trace must have exactly one start and end pair.
	for _, ev := range events {
		if ev.Name != "span.start" && ev.Name != "span.end" {
			continue
		}
		for _, st := range states {
			if ev.TraceID != st.trace {
				continue
			}
			if ev.Name == "span.start" {
				st.start = true
			} else {
				st.end = true
			}
		}
	}
	for w, st := range states {
		if !st.start || !st.end {
			t.Fatalf("worker %d span start/end = %v/%v", w, st.start, st.end)
		}
	}
}

func TestT42ParallelCloseRace(t *testing.T) {
	const (
		writers  = 8
		attempts = 500
	)
	rt, err := Init(Config{Capacity: 1 << 15, Service: "t42-close"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	var attempted atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			<-start
			for i := 0; i < attempts; i++ {
				rt.Emit(rt.Root(), LevelInfo, "t42.race",
					Int("worker", int64(w)), Int("i", int64(i)))
				attempted.Add(1)
			}
		}(w)
	}
	close(start)
	time.Sleep(2 * time.Millisecond)
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wg.Wait()

	// Init contributes span.start + trace.start and Close contributes
	// trace.stop. Every business emit is either accepted or rejected.
	st := rt.Stats()
	wantAccounted := uint64(2+1) + uint64(attempted.Load())
	if got := st.Emitted + st.Rejected; got != wantAccounted {
		t.Fatalf("Emitted+Rejected = %d, want %d (emitted=%d rejected=%d)",
			got, wantAccounted, st.Emitted, st.Rejected)
	}
	before := st
	for i := 0; i < 64; i++ {
		rt.Info("t42.after_close", Int("i", int64(i)))
	}
	st = rt.Stats()
	if st.Emitted != before.Emitted {
		t.Fatalf("Emitted after close = %d, want %d", st.Emitted, before.Emitted)
	}
	if st.Rejected != before.Rejected+64 {
		t.Fatalf("Rejected after close = %d, want %d", st.Rejected, before.Rejected+64)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := rt.Flush(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Flush after close = %v, want ErrClosed", err)
	}
}

type t42ErrorCase struct {
	name     string
	run      func(t *testing.T) error
	wantIs   error
	contains string
}

func TestT42ExceptionPaths(t *testing.T) {
	long := strings.Repeat("x", 4096)
	fileInDir := func(t *testing.T) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "segment.ndjson")
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatalf("write segment: %v", err)
		}
		return path
	}

	cases := []t42ErrorCase{
		{
			name:     "init_negative_capacity",
			run:      func(*testing.T) error { _, err := Init(Config{Capacity: -1}); return err },
			wantIs:   ErrInvalidConfig,
			contains: "capacity",
		},
		{
			name:     "init_negative_segment_bytes",
			run:      func(*testing.T) error { _, err := Init(Config{SegmentBytes: -1}); return err },
			wantIs:   ErrInvalidConfig,
			contains: "segment",
		},
		{
			name: "init_negative_flush_interval",
			run: func(*testing.T) error {
				_, err := Init(Config{FlushInterval: -time.Millisecond})
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "flush",
		},
		{
			name: "env_bad_level",
			run: func(t *testing.T) error {
				t.Setenv("T42EXC_TRACE_LEVEL", "loud")
				_, err := InitFromEnv("T42EXC", "t42")
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "T42EXC_TRACE_LEVEL",
		},
		{
			name: "env_bad_capacity",
			run: func(t *testing.T) error {
				t.Setenv("T42EXC_TRACE_CAPACITY", "not-a-number")
				_, err := InitFromEnv("T42EXC", "t42")
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "T42EXC_TRACE_CAPACITY",
		},
		{
			name: "env_bad_segment_bytes",
			run: func(t *testing.T) error {
				t.Setenv("T42EXC_TRACE_SEGMENT_BYTES", "-7")
				_, err := InitFromEnv("T42EXC", "t42")
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "T42EXC_TRACE_SEGMENT_BYTES",
		},
		{
			name: "env_bad_flush",
			run: func(t *testing.T) error {
				t.Setenv("T42EXC_TRACE_FLUSH", "soon")
				_, err := InitFromEnv("T42EXC", "t42")
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "T42EXC_TRACE_FLUSH",
		},
		{
			name: "env_zero_flush",
			run: func(t *testing.T) error {
				t.Setenv("T42EXC_TRACE_FLUSH", "0s")
				_, err := InitFromEnv("T42EXC", "t42")
				return err
			},
			wantIs:   ErrInvalidConfig,
			contains: "positive duration",
		},
		{
			name:     "parse_id_syntax",
			run:      func(*testing.T) error { _, err := tracekit.ParseID("not-an-id"); return err },
			wantIs:   strconv.ErrSyntax,
			contains: "parse id",
		},
		{
			name: "parse_id_range",
			run: func(*testing.T) error {
				_, err := tracekit.ParseID("999999999999999999999999999999")
				return err
			},
			wantIs:   strconv.ErrRange,
			contains: "parse id",
		},
		{
			name: "query_dir_is_a_file",
			run: func(t *testing.T) error {
				path := fileInDir(t)
				rt, err := Init(Config{Service: "t42-query"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				_, err = rt.Query(QueryFilter{Dir: path})
				return err
			},
			contains: "use Files",
		},
		{
			name: "aggregate_unknown_mode",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-agg"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				_, err = rt.Aggregate(QueryFilter{}, "median", "dur")
				return err
			},
			contains: "unknown agg",
		},
		{
			name: "aggregate_groups_unknown_group_by",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-agg"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				_, err = rt.AggregateGroups(QueryFilter{}, "count", "", long, 0)
				return err
			},
			contains: "unknown group_by",
		},
		{
			name: "aggregate_groups_negative_top",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-agg"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				_, err = rt.AggregateGroups(QueryFilter{}, "count", "", "level", -1)
				return err
			},
			contains: "top must be >= 0",
		},
		{
			name: "export_unknown_format",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-export"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				target := filepath.Join(t.TempDir(), "events.jsonl")
				_, err = rt.ExportFile(target, QueryFilter{Dir: t.TempDir()}, ExportOptions{Format: "yaml"})
				return err
			},
			contains: "unknown format",
		},
		{
			name: "flush_after_close",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-flush"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				if err := rt.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
				return rt.Flush()
			},
			wantIs:   ErrClosed,
			contains: "closed",
		},
	}
	if len(cases) < 8 {
		t.Fatalf("only %d exception cases, want at least 8", len(cases))
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run(t)
			if err == nil {
				t.Fatal("error = nil")
			}
			if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
				t.Fatalf("error = %v, want errors.Is(%v)", err, tc.wantIs)
			}
			if tc.contains != "" && !strings.Contains(err.Error(), tc.contains) {
				t.Fatalf("error %q does not contain %q", err, tc.contains)
			}
		})
	}
}

func TestT42ErrorValuesAreBounded(t *testing.T) {
	long := strings.Repeat("x", 4096)
	cases := []struct {
		name string
		run  func(t *testing.T) error
	}{
		{
			name: "env_level",
			run: func(t *testing.T) error {
				t.Setenv("T42LONG_TRACE_LEVEL", long)
				_, err := InitFromEnv("T42LONG", "t42")
				return err
			},
		},
		{
			name: "parse_id",
			run:  func(*testing.T) error { _, err := tracekit.ParseID(long); return err },
		},
		{
			name: "aggregate_mode",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-long"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				_, err = rt.Aggregate(QueryFilter{}, long, "dur")
				return err
			},
		},
		{
			name: "export_format",
			run: func(t *testing.T) error {
				rt, err := Init(Config{Service: "t42-long"})
				if err != nil {
					t.Fatalf("Init: %v", err)
				}
				defer rt.Close()
				target := filepath.Join(t.TempDir(), "events.jsonl")
				_, err = rt.ExportFile(target, QueryFilter{Dir: t.TempDir()}, ExportOptions{Format: long})
				return err
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run(t)
			if err == nil {
				t.Fatal("error = nil")
			}
			message := err.Error()
			if len(message) > 400 {
				t.Fatalf("error is %d bytes, want <= 400: %q", len(message), message)
			}
			if strings.Contains(message, long) {
				t.Fatal("error echoes the whole long value")
			}
			if !strings.Contains(message, "...") {
				t.Fatalf("error does not mark the clipped value: %q", message)
			}
		})
	}
}
