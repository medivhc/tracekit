package workload

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"medivhc/tracekit"
)

func TestAtIsDeterministic(t *testing.T) {
	for _, i := range []int{0, 1, 3, 4, 17, 49, 50, 99, 999} {
		a, b := At(i), At(i)
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("At(%d) not deterministic:\n%+v\n%+v", i, a, b)
		}
	}
	if got := At(0).Event; got != "http.request" {
		t.Fatalf("At(0).Event = %q", got)
	}
	if got := At(3).Event; got != "queue.drop" {
		t.Fatalf("At(3).Event = %q", got)
	}
	if got := At(4).Event; got != "db.query" {
		t.Fatalf("At(4).Event = %q", got)
	}
	if got := At(0).Level; got != tracekit.LevelError {
		t.Fatalf("At(0).Level = %v, want error", got)
	}
	if got := At(10).Level; got != tracekit.LevelWarn {
		t.Fatalf("At(10).Level = %v, want warn", got)
	}
}

func TestWriteNDJSONRoundTrip(t *testing.T) {
	dir := t.TempDir()
	spec, err := WriteNDJSON(dir, 200, 4096)
	if err != nil {
		t.Fatalf("WriteNDJSON: %v", err)
	}
	if spec.Events != 200 {
		t.Fatalf("Events = %d", spec.Events)
	}
	if spec.Bytes <= 0 || spec.SHA256 == "" {
		t.Fatalf("empty spec: %+v", spec)
	}
	if spec.Segments < 2 {
		t.Fatalf("Segments = %d, want multiple with 4 KiB limit", spec.Segments)
	}

	events, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 200 {
		t.Fatalf("events = %d, want 200", len(events))
	}
	for i, ev := range events {
		want := At(i)
		if ev.Name != want.Event {
			t.Fatalf("event %d = %q, want %q", i, ev.Name, want.Event)
		}
		if ev.Level != want.Level {
			t.Fatalf("event %d level = %v, want %v", i, ev.Level, want.Level)
		}
		if ev.TraceID != want.TraceID || ev.SpanID != want.SpanID || ev.ParentID != want.ParentID {
			t.Fatalf("event %d ids = %#x/%#x/%#x", i, ev.TraceID, ev.SpanID, ev.ParentID)
		}
	}
	if got := fmt.Sprint(events[0].KV["status"]); got != "500" {
		t.Fatalf("status = %#v, want 500", events[0].KV["status"])
	}
	if got := events[0].KV["method"]; got != "GET" {
		t.Fatalf("method = %#v", got)
	}

	again, err := WriteNDJSON(t.TempDir(), 200, 4096)
	if err != nil {
		t.Fatalf("WriteNDJSON again: %v", err)
	}
	if again.Bytes != spec.Bytes || again.Segments != spec.Segments || again.SHA256 != spec.SHA256 {
		t.Fatalf("not reproducible:\n%+v\n%+v", spec, again)
	}
}

func TestEmitAllMatchesCorpus(t *testing.T) {
	dir := t.TempDir()
	tr, err := tracekit.Init(tracekit.Config{
		Dir:           dir,
		Capacity:      512,
		SegmentBytes:  1 << 20,
		FlushInterval: time.Hour,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if n := EmitAll(tr, 200); n != 200 {
		t.Fatalf("EmitAll = %d", n)
	}
	if err := tr.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	events, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 200 {
		t.Fatalf("events = %d, want 200", len(events))
	}
	for i, ev := range events {
		if want := At(i); ev.Name != want.Event || ev.Level != want.Level {
			t.Fatalf("event %d = %q/%v, want %q/%v", i, ev.Name, ev.Level, want.Event, want.Level)
		}
	}
}
