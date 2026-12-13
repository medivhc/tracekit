package main

import (
	"encoding/json"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestRunPersistsDemoEvents(t *testing.T) {
	dir := t.TempDir()
	got, err := run(dir)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got.Events != 9 {
		t.Fatalf("events = %d, want 9 (documented: lifecycle + 4 demo events)", got.Events)
	}
	if got.DemoEvents != 4 {
		t.Fatalf("demo events = %d, want 4", got.DemoEvents)
	}
	if got.TraceID == "" {
		t.Fatal("trace id is empty")
	}

	events, err := tracekit.Query(tracekit.QueryFilter{Dir: dir, Event: "demo.*"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("query returned %d demo events, want 4", len(events))
	}
	byName := make(map[string]tracekit.Event, len(events))
	for _, ev := range events {
		byName[ev.Name] = ev
	}
	if got := byName["demo.queue.drop"].Level; got != tracekit.LevelWarn {
		t.Fatalf("demo.queue.drop level = %v, want warn", got)
	}
	if got := byName["demo.upstream.error"].Level; got != tracekit.LevelError {
		t.Fatalf("demo.upstream.error level = %v, want error", got)
	}
	for _, name := range []string{"demo.request.end", "demo.upstream.error"} {
		raw, ok := byName[name].KV["dur"]
		if !ok {
			t.Fatalf("%s has no dur field: %v", name, byName[name].KV)
		}
		num, ok := raw.(json.Number)
		if !ok {
			t.Fatalf("%s dur = %T(%v), want numeric nanoseconds", name, raw, raw)
		}
		if _, err := num.Int64(); err != nil {
			t.Fatalf("%s dur = %v, want integer nanoseconds", name, raw)
		}
	}
	msg, _ := byName["demo.upstream.error"].KV["error"].(string)
	if !strings.Contains(msg, "upstream timeout") {
		t.Fatalf("error field = %#v, want clipped upstream timeout text", msg)
	}
}
