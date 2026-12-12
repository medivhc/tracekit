package tracekitx

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type testSink struct {
	lines [][]byte
}

func (s *testSink) WriteLine(line []byte) error {
	s.lines = append(s.lines, append([]byte(nil), line...))
	return nil
}
func (s *testSink) Flush() error { return nil }
func (s *testSink) Close() error { return nil }

type testBackend struct {
	sink *testSink
	cfg  BackendConfig
}

func (b *testBackend) Open(cfg BackendConfig) (Sink, error) {
	b.cfg = cfg
	return b.sink, nil
}

func TestConfigBackendReplacesDefaultSink(t *testing.T) {
	sink := &testSink{}
	backend := &testBackend{sink: sink}
	rt, err := Init(Config{
		Backend:       backend,
		Service:       "backend-test",
		Capacity:      64,
		SegmentBytes:  4096,
		FlushInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close() })

	if backend.cfg.SegmentBytes != 4096 || backend.cfg.StartNS == 0 {
		t.Fatalf("BackendConfig = %+v, want SegmentBytes=4096 and non-zero StartNS", backend.cfg)
	}

	rt.EmitRoot(LevelInfo, "custom.event", Str("k", "v"))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if len(sink.lines) != 3 {
		t.Fatalf("sink received %d lines, want span.start + trace.start + custom.event", len(sink.lines))
	}

	var start map[string]any
	for _, line := range sink.lines {
		var ev map[string]any
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Fatalf("line is not JSON: %v", err)
		}
		if ev["event"] == "trace.start" {
			start = ev
		}
	}
	if start == nil {
		t.Fatal("trace.start event missing from sink")
	}
	kv, _ := start["kv"].(map[string]any)
	if kv["persist"] != true {
		t.Fatalf("trace.start persist = %v, want true with custom backend", kv["persist"])
	}
	if !strings.Contains(string(sink.lines[2]), `"event":"custom.event"`) {
		t.Fatalf("last line = %s, want custom.event", sink.lines[2])
	}
	if !rt.Stats().Persist {
		t.Fatal("Stats.Persist = false with custom backend")
	}
	if got := rt.Stats().Written; got != 3 {
		t.Fatalf("Stats.Written = %d, want 3", got)
	}
}
