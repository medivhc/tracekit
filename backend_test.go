package tracekit

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var errBackendTest = errors.New("backend test failure")

// captureSink records the encoded lines tracekit hands to a backend. It
// implements SinkStatser so the segment counter path is exercised too.
type captureSink struct {
	mu       sync.Mutex
	lines    []string
	flushes  int
	closes   int
	writeErr error
	segments uint64
}

func (s *captureSink) WriteLine(line []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeErr != nil {
		return s.writeErr
	}
	s.lines = append(s.lines, string(line))
	return nil
}

func (s *captureSink) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushes++
	return nil
}

func (s *captureSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closes++
	return nil
}

func (s *captureSink) SinkStats() SinkStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SinkStats{Segments: s.segments}
}

func (s *captureSink) counts() (lines, flushes, closes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.lines), s.flushes, s.closes
}

func (s *captureSink) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.lines...)
}

type captureBackend struct {
	sink    Sink
	openErr error
	cfg     BackendConfig
}

func (b *captureBackend) Open(cfg BackendConfig) (Sink, error) {
	b.cfg = cfg
	if b.openErr != nil {
		return nil, b.openErr
	}
	return b.sink, nil
}

func TestCustomBackendReceivesEncodedLines(t *testing.T) {
	sink := &captureSink{segments: 3}
	backend := &captureBackend{sink: sink}
	tr, err := Init(Config{
		Dir:           "custom-backend-dir",
		Backend:       backend,
		Capacity:      64,
		SegmentBytes:  4096,
		FlushInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	if backend.cfg.Dir != "custom-backend-dir" {
		t.Fatalf("BackendConfig.Dir = %q, want custom-backend-dir", backend.cfg.Dir)
	}
	if backend.cfg.SegmentBytes != 4096 {
		t.Fatalf("BackendConfig.SegmentBytes = %d, want 4096", backend.cfg.SegmentBytes)
	}
	if backend.cfg.StartNS == 0 {
		t.Fatal("BackendConfig.StartNS = 0, want tracer start time")
	}

	tr.Emit(LevelInfo, "queue.enqueue", Str("queue", "inbound"), Int("len", 3))
	tr.Emit(LevelWarn, "queue.drop", Str("queue", "inbound"), Str("reason", "full"))
	if err := tr.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	lines := sink.snapshot()
	if len(lines) != 2 {
		t.Fatalf("sink received %d lines, want 2: %v", len(lines), lines)
	}
	if !strings.HasSuffix(lines[0], "\n") {
		t.Fatalf("first line lacks trailing newline: %q", lines[0])
	}

	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("first line is not JSON: %v (%q)", err, lines[0])
	}
	if first["event"] != "queue.enqueue" || first["level"] != "info" {
		t.Fatalf("first line event/level = %v/%v, want queue.enqueue/info", first["event"], first["level"])
	}
	if _, ok := first["ts_ns"].(float64); !ok {
		t.Fatalf("first line ts_ns = %T, want JSON number", first["ts_ns"])
	}
	kv, ok := first["kv"].(map[string]any)
	if !ok || kv["queue"] != "inbound" || kv["len"] != float64(3) {
		t.Fatalf("first line kv = %#v, want queue=inbound len=3", first["kv"])
	}

	st := tr.Stats()
	if !st.Persist {
		t.Fatal("Stats.Persist = false with a custom backend")
	}
	if st.Written != 2 {
		t.Fatalf("Stats.Written = %d, want 2", st.Written)
	}
	if st.Segments != 3 {
		t.Fatalf("Stats.Segments = %d, want SinkStats value 3", st.Segments)
	}

	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, flushes, closes := sink.counts()
	if flushes == 0 {
		t.Fatal("sink Flush was never called")
	}
	if closes != 1 {
		t.Fatalf("sink Close called %d times, want 1", closes)
	}
}

func TestCustomBackendOpenErrorDoesNotInstallDefault(t *testing.T) {
	before := Default()
	_, err := Init(Config{Backend: &captureBackend{openErr: errBackendTest}})
	if !errors.Is(err, errBackendTest) {
		t.Fatalf("Init error = %v, want %v", err, errBackendTest)
	}
	if got := Default(); got != before {
		t.Fatalf("Default changed after failed Init: %p -> %p", before, got)
	}
}

func TestCustomBackendWriteErrorIsCountedNotBlocking(t *testing.T) {
	sink := &captureSink{writeErr: errBackendTest}
	tr, err := Init(Config{
		Backend:       &captureBackend{sink: sink},
		Capacity:      16,
		FlushInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	tr.Emit(LevelInfo, "will.fail")
	if err := tr.Flush(); !errors.Is(err, errBackendTest) {
		t.Fatalf("Flush error = %v, want %v", err, errBackendTest)
	}
	st := tr.Stats()
	if st.WriteErrors != 1 {
		t.Fatalf("Stats.WriteErrors = %d, want 1", st.WriteErrors)
	}
	if st.Written != 0 {
		t.Fatalf("Stats.Written = %d, want 0", st.Written)
	}
	if !errors.Is(tr.LastError(), errBackendTest) {
		t.Fatalf("LastError = %v, want %v", tr.LastError(), errBackendTest)
	}

	// The hot path must keep accepting events after a sink error.
	tr.Emit(LevelInfo, "still.alive")
	if got := tr.Stats().Emitted; got != 2 {
		t.Fatalf("Emitted after sink error = %d, want 2", got)
	}
}

func TestNDJSONBackendRequiresDir(t *testing.T) {
	if _, err := (NDJSONBackend{}).Open(BackendConfig{}); err == nil {
		t.Fatal("NDJSONBackend.Open with empty Dir = nil, want error")
	}
}

func TestCustomBackendNilSinkRejected(t *testing.T) {
	if _, err := Init(Config{Backend: &captureBackend{}}); err == nil ||
		!strings.Contains(err.Error(), "nil sink") {
		t.Fatalf("Init with nil sink = %v, want nil-sink error", err)
	}
}

func TestExplicitNDJSONBackendRotates(t *testing.T) {
	dir := t.TempDir()
	tr, err := Init(Config{
		Dir:           dir,
		Backend:       NDJSONBackend{},
		Capacity:      64,
		SegmentBytes:  512,
		FlushInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	for i := 0; i < 20; i++ {
		tr.Emit(LevelInfo, "explicit.backend", Int("i", int64(i)))
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st := tr.Stats()
	if !st.Persist || st.Written != 20 || st.Segments < 2 {
		t.Fatalf("stats = %+v, want persist=true written=20 segments>=2", st)
	}
}
