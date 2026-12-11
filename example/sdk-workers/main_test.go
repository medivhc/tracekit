package main

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	cfg, err := parseConfig([]string{
		"-capacity", "512", "-workers", "2", "-events", "3", "-json",
	}, io.Discard)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if cfg.capacity != 512 || cfg.workers != 2 || cfg.events != 3 || !cfg.asJSON {
		t.Fatalf("config = %+v", cfg)
	}

	bad := [][]string{
		{"-capacity", "0"},
		{"-capacity", "-1"},
		{"-workers", "0"},
		{"-events", "-1"},
		{"extra"},
	}
	for _, args := range bad {
		if _, err := parseConfig(args, io.Discard); err == nil {
			t.Fatalf("parseConfig(%v) = nil error", args)
		}
	}
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	if _, err := run(config{capacity: 0, workers: 1}); err == nil {
		t.Fatal("run with zero capacity = nil error")
	}
}

func TestResultJSONShape(t *testing.T) {
	b, err := json.Marshal(result{Emitted: 10, Dropped: 2, RingLen: 8, Rejected: 3, Closed: true})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, key := range []string{
		`"emitted"`, `"dropped"`, `"ring"`, `"rejected"`, `"closed"`,
		`"elapsed_ms"`, `"events_per_sec"`,
	} {
		if !strings.Contains(string(b), key) {
			t.Fatalf("JSON %s missing %s", b, key)
		}
	}
}

func TestRunRingFullAndClosePolicy(t *testing.T) {
	const capacity = 256
	const events = 500
	r, err := run(config{capacity: capacity, workers: 1, events: events})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	// trace.start + root span.start + (span.start, span.end) + business events.
	want := uint64(2 + 2 + events)
	if r.Emitted != want {
		t.Fatalf("emitted = %d, want %d", r.Emitted, want)
	}
	if r.Dropped != want-capacity {
		t.Fatalf("dropped = %d, want %d", r.Dropped, want-capacity)
	}
	if r.RingLen != capacity {
		t.Fatalf("ringLen = %d, want %d", r.RingLen, capacity)
	}
	if r.Rejected != 3 {
		t.Fatalf("rejected = %d, want 3", r.Rejected)
	}
	if !r.Closed {
		t.Fatal("result should report Closed")
	}
}

func TestRunConcurrentWriters(t *testing.T) {
	const capacity = 8192
	const workers = 8
	const events = 500
	r, err := run(config{capacity: capacity, workers: workers, events: events})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := uint64(2 + workers*2 + workers*events)
	if r.Emitted != want {
		t.Fatalf("emitted = %d, want %d", r.Emitted, want)
	}
	// Total events are well below capacity, so no slot is ever reused and
	// every accepted event must still be retained.
	if r.Dropped != 0 {
		t.Fatalf("dropped = %d, want 0", r.Dropped)
	}
	if r.RingLen != int(want) {
		t.Fatalf("ringLen = %d, want %d", r.RingLen, want)
	}
	if r.Rejected != 3 {
		t.Fatalf("rejected = %d, want 3", r.Rejected)
	}
}
