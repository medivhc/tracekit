package main

import (
	"strings"
	"testing"

	tk "medivhc/tracekit"
)

func TestGuideEmitsDocumentedEvents(t *testing.T) {
	dir := t.TempDir()
	if err := run(config{dir: dir, packets: 8, fail: true}); err != nil {
		t.Fatalf("run: %v", err)
	}

	evs, err := tk.Query(tk.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	names := make(map[string]int, len(evs))
	for _, ev := range evs {
		names[ev.Name]++
	}
	for _, want := range []string{
		"session.start", "queue.enqueue", "queue.dequeue", "queue.drop",
		"flow.new", "flow.close", "engine.error", "session.stop",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}

	var sessionTrace, sessionSpan uint64
	for _, ev := range evs {
		if ev.Name == "session.stop" {
			sessionTrace, sessionSpan = ev.TraceID, ev.SpanID
		}
		if ev.Name == "queue.drop" {
			if ev.Level != tk.LevelWarn {
				t.Fatalf("queue.drop level = %v, want warn", ev.Level)
			}
			if got, _ := ev.KV["reason"].(string); got != "congested" {
				t.Fatalf("queue.drop reason = %v", ev.KV["reason"])
			}
		}
		if ev.Name == "engine.error" && ev.Level != tk.LevelError {
			t.Fatalf("engine.error level = %v, want error", ev.Level)
		}
	}
	if sessionTrace == 0 || sessionSpan == 0 {
		t.Fatalf("session span missing: trace=%d span=%d", sessionTrace, sessionSpan)
	}
	for _, ev := range evs {
		if ev.TraceID != sessionTrace {
			t.Fatalf("%s trace=%#x, want %#x", ev.Name, ev.TraceID, sessionTrace)
		}
		// The root span's own span.start/span.end and trace.* sit one level
		// above the session; engine events must all use the session span.
		business := strings.HasPrefix(ev.Name, "session.") ||
			strings.HasPrefix(ev.Name, "queue.") ||
			strings.HasPrefix(ev.Name, "flow.") ||
			strings.HasPrefix(ev.Name, "engine.")
		if business && ev.SpanID != sessionSpan {
			t.Fatalf("%s span=%#x, want session %#x", ev.Name, ev.SpanID, sessionSpan)
		}
	}
}
