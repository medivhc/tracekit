package tracekit

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSpanNestingAndContextPropagation(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 256})
	ctx := context.Background()

	ctx1, root := tr.StartSpanContext(ctx, "root")
	ctx2, child := tr.StartSpanContext(ctx1, "child")
	ctx3, grand := tr.StartSpanContext(ctx2, "grand")
	tr.EmitSpan(grand, LevelInfo, "work.done", Int("n", 1))
	tr.EndSpanContext(ctx3)
	tr.EndSpanContext(ctx2)
	tr.EndSpanContext(ctx1)

	if root.ParentID != 0 {
		t.Fatalf("root parent = %x, want 0", root.ParentID)
	}
	if child.ParentID != root.ID || grand.ParentID != child.ID {
		t.Fatalf("parent links wrong: root=%x child=%x/%x grand=%x/%x",
			root.ID, child.ID, child.ParentID, grand.ID, grand.ParentID)
	}
	if root.TraceID == 0 || child.TraceID != root.TraceID || grand.TraceID != root.TraceID {
		t.Fatal("trace id not inherited")
	}
	if _, ok := SpanFromContext(ctx); ok {
		t.Fatal("background context unexpectedly carries a span")
	}
	if got, ok := SpanFromContext(ctx3); !ok || got.ID != grand.ID {
		t.Fatalf("SpanFromContext = %+v/%v, want grand", got, ok)
	}

	evs := tr.Snapshot()
	if len(evs) != 7 {
		t.Fatalf("events = %d, want 7: %+v", len(evs), evs)
	}
	want := []string{"span.start", "span.start", "span.start", "work.done", "span.end", "span.end", "span.end"}
	for i, ev := range evs {
		if ev.Name != want[i] {
			t.Fatalf("event[%d] = %q, want %q", i, ev.Name, want[i])
		}
	}
	if evs[0].SpanID != root.ID || evs[1].ParentID != root.ID || evs[2].ParentID != child.ID {
		t.Fatal("span ids not reflected in events")
	}
	if evs[6].SpanID != root.ID {
		t.Fatalf("last span.end span = %x, want root %x", evs[6].SpanID, root.ID)
	}
	if _, ok := evs[6].KV["dur"]; !ok {
		t.Fatal("span.end missing dur field")
	}
}

func TestPackageLevelSpanHelpers(t *testing.T) {
	tr := newTracer(t, Config{Capacity: 64})
	ctx, span := StartSpanContext(context.Background(), "pkg")
	if span.IsZero() {
		t.Fatal("package StartSpanContext returned zero span")
	}
	got, ok := SpanFromContext(ctx)
	if !ok || got.ID != span.ID {
		t.Fatalf("package SpanFromContext = %+v/%v", got, ok)
	}
	EndSpanContext(ctx)
	evs := tr.Snapshot()
	if len(evs) != 2 || evs[0].Name != "span.start" || evs[1].Name != "span.end" {
		t.Fatalf("unexpected package span events: %+v", evs)
	}
}

func TestEventJSONRoundTrip(t *testing.T) {
	ev := Event{
		Version:  1,
		TimeNS:   time.Now().UnixNano(),
		Level:    LevelWarn,
		TraceID:  0xabc,
		SpanID:   0xdef,
		ParentID: 0xabc,
		Name:     "round.trip",
		KV:       map[string]any{"k": "v", "n": json.Number("42")},
	}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var w wireEvent
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	got := w.toEvent()
	if got.Name != ev.Name || got.Level != ev.Level || got.TraceID != ev.TraceID ||
		got.SpanID != ev.SpanID || got.ParentID != ev.ParentID || got.TimeNS != ev.TimeNS {
		t.Fatalf("round trip mismatch: %+v vs %+v", got, ev)
	}
	if valueString(got.KV["n"]) != "42" || valueString(got.KV["k"]) != "v" {
		t.Fatalf("kv mismatch: %+v", got.KV)
	}
}

func TestParseIDAndTime(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want uint64
	}{
		{"0x10", 16},
		{"16", 16},
		{"", 0},
	} {
		got, err := ParseID(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseID(%q) = %d, %v; want %d", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseID("zz"); err == nil {
		t.Fatal("expected ParseID error")
	}
	now := time.Now()
	got, err := ParseTime(now.UTC().Format(time.RFC3339Nano))
	if err != nil || got.UnixNano() != now.UnixNano() {
		t.Fatalf("ParseTime RFC3339 = %v, %v", got, err)
	}
	if got, err := ParseTime("1700000000"); err != nil || got.Unix() != 1700000000 {
		t.Fatalf("ParseTime unix = %v, %v", got, err)
	}
}
