package main

import (
	"testing"

	"medivhc/tracekit"
)

// BenchmarkStatsGroupKey measures the per-event cost of the grouping
// dimensions `stats --by` now shares with `query --agg --group-by` (T-61).
// The new parent/kv:KEY dimensions reuse agg.GroupKey, so this pins that the
// added dimensions stay allocation-light compared with the existing id ones.
func BenchmarkStatsGroupKey(b *testing.B) {
	ev := tracekit.Event{
		Level:    tracekit.LevelWarn,
		Name:     "queue.drop",
		TraceID:  0x9f00000000000017,
		SpanID:   0x5a00000000000161,
		ParentID: 0x5a00000000000001,
		KV: map[string]any{
			"queue":  "inbound",
			"reason": "full",
			"len":    int64(8192),
		},
	}
	for _, dim := range []string{"level", "event", "trace", "span", "parent", "kv:queue", "kv:reason", "kv:len", "kv:absent"} {
		dim := dim
		b.Run(dim, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if got := groupKey(ev, dim); got == "" {
					b.Fatalf("groupKey(%q) returned an empty key", dim)
				}
			}
		})
	}
}
