package tkagg

import (
	"testing"

	"medivhc/tracekit"
)

func TestValidMode(t *testing.T) {
	for _, mode := range []string{Count, Sum, Avg, P95, "count", "sum", "avg", "p95"} {
		if !ValidMode(mode) {
			t.Fatalf("ValidMode(%q) = false", mode)
		}
	}
	for _, mode := range []string{"", "median", "COUNT", "p99", " count"} {
		if ValidMode(mode) {
			t.Fatalf("ValidMode(%q) = true", mode)
		}
	}
}

func TestGroupKeyNonKV(t *testing.T) {
	ev := tracekit.Event{
		Name:     "queue.drop",
		Level:    tracekit.LevelWarn,
		TraceID:  0x10,
		SpanID:   0x20,
		ParentID: 0,
		KV:       map[string]any{"queue": "inbound"},
	}
	cases := map[string]string{
		"level":  "warn",
		"event":  "queue.drop",
		"trace":  "0x10",
		"span":   "0x20",
		"parent": "0",
	}
	for groupBy, want := range cases {
		if got := GroupKey(ev, groupBy); got != want {
			t.Fatalf("GroupKey(%q) = %q, want %q", groupBy, got, want)
		}
	}
}

func TestGroupKeyKV(t *testing.T) {
	ev := tracekit.Event{KV: map[string]any{
		"queue":  "inbound",
		"dur":    int64(42),
		"ratio":  1.5,
		"spaced": "two words",
		"n":      nil,
	}}
	cases := map[string]string{
		"kv:queue":  "inbound",
		"kv:dur":    "42",
		"kv:ratio":  "1.5",
		"kv:spaced": `"two words"`,
		"kv:n":      "null",
		"kv:absent": "(missing)",
	}
	for groupBy, want := range cases {
		if got := GroupKey(ev, groupBy); got != want {
			t.Fatalf("GroupKey(%q) = %q, want %q", groupBy, got, want)
		}
	}
}
