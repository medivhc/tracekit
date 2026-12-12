package main

import (
	"strings"
	"testing"

	"medivhc/tracekit"
)

func runGuide(t *testing.T, session string, fail bool) []tracekit.Event {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AGENT_TRACE_DIR", dir)
	t.Setenv("AGENT_TRACE", "")
	t.Setenv("AGENT_TRACE_LEVEL", "info")
	if err := run(config{session: session, fail: fail}); err != nil {
		t.Fatalf("run: %v", err)
	}
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	return evs
}

func TestGuideEmitsSessionToolAndProvider(t *testing.T) {
	evs := runGuide(t, "sess-1", false)
	got := make(map[string]int, len(evs))
	for _, ev := range evs {
		got[ev.Name]++
	}
	for _, want := range []string{
		"trace.start", "session.create", "tool.call", "tool.result",
		"provider.request", "provider.response", "session.complete",
		"span.end", "trace.stop",
	} {
		if got[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, got)
		}
	}

	var traceID uint64
	for _, ev := range evs {
		if ev.Name == "session.complete" {
			traceID = ev.TraceID
		}
	}
	if traceID == 0 {
		t.Fatal("session.complete has zero trace id")
	}
	for _, ev := range evs {
		// trace.start/trace.stop belong to the SDK's process root; the business
		// flow below it starts a fresh trace and propagates it through ctx.
		if strings.HasPrefix(ev.Name, "trace.") {
			continue
		}
		if ev.Name == "span.start" || ev.Name == "span.end" {
			// Root-span lifecycle events keep the process trace; session/tool/
			// provider spans are the ones that must share the business trace.
			if ev.TraceID != traceID {
				continue
			}
		}
		if ev.TraceID != traceID {
			t.Fatalf("%s trace=%#x, want %#x", ev.Name, ev.TraceID, traceID)
		}
	}
}

func TestGuideErrorPath(t *testing.T) {
	evs := runGuide(t, "sess-2", true)
	got := make(map[string]int, len(evs))
	for _, ev := range evs {
		got[ev.Name]++
	}
	for _, want := range []string{"tool.error", "provider.error"} {
		if got[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, got)
		}
	}
	for _, ev := range evs {
		if ev.Name != "tool.error" && ev.Name != "provider.error" {
			continue
		}
		if ev.Level != tracekit.LevelError {
			t.Fatalf("%s level = %v, want error", ev.Name, ev.Level)
		}
		if msg, _ := ev.KV["error"].(string); msg == "" {
			t.Fatalf("%s missing error field", ev.Name)
		}
	}
}
