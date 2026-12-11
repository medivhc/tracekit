package main

import "testing"

func TestRunRingFullAndClosePolicy(t *testing.T) {
	const capacity = 256
	const events = 500
	r, err := run(capacity, 1, events)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	// trace.start + root span.start + (span.start, span.end) + business events.
	want := uint64(2 + 2 + events)
	if r.emitted != want {
		t.Fatalf("emitted = %d, want %d", r.emitted, want)
	}
	if r.dropped != want-capacity {
		t.Fatalf("dropped = %d, want %d", r.dropped, want-capacity)
	}
	if r.ringLen != capacity {
		t.Fatalf("ringLen = %d, want %d", r.ringLen, capacity)
	}
	if r.rejected != 3 {
		t.Fatalf("rejected = %d, want 3", r.rejected)
	}
}

func TestRunConcurrentWriters(t *testing.T) {
	const capacity = 8192
	const workers = 8
	const events = 500
	r, err := run(capacity, workers, events)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := uint64(2 + workers*2 + workers*events)
	if r.emitted != want {
		t.Fatalf("emitted = %d, want %d", r.emitted, want)
	}
	// Total events are well below capacity, so no slot is ever reused and
	// every accepted event must still be retained.
	if r.dropped != 0 {
		t.Fatalf("dropped = %d, want 0", r.dropped)
	}
	if r.ringLen != int(want) {
		t.Fatalf("ringLen = %d, want %d", r.ringLen, want)
	}
	if r.rejected != 3 {
		t.Fatalf("rejected = %d, want 3", r.rejected)
	}
}
