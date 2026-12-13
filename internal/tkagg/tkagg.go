// Package tkagg holds the aggregate grouping helpers shared by the CLI and the
// Go SDK. Both front ends expose the same count/sum/avg/p95 modes and the same
// level|event|trace|span|parent|kv:KEY grouping dimensions; keeping the key
// construction here guarantees that a row rendered by "tracekit query --agg"
// and by tracekitx.AggregateGroups names its group identically.
package tkagg

import (
	"strings"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkvalue"
	"medivhc/tracekit/internal/tkwire"
)

// Aggregation modes accepted by the CLI and the SDK.
const (
	Count = "count"
	Sum   = "sum"
	Avg   = "avg"
	P95   = "p95"
)

// ValidMode reports whether mode is one of the supported aggregation modes.
func ValidMode(mode string) bool {
	switch mode {
	case Count, Sum, Avg, P95:
		return true
	}
	return false
}

// GroupKey renders the grouping key for ev. groupBy must already be
// canonicalized (level|event|trace|span|parent or kv:KEY). A missing kv field
// is reported as "(missing)" so empty and absent values stay distinct.
func GroupKey(ev tracekit.Event, groupBy string) string {
	switch groupBy {
	case "level":
		return ev.Level.String()
	case "event":
		return ev.Name
	case "trace":
		return tkwire.FormatID(ev.TraceID)
	case "span":
		return tkwire.FormatID(ev.SpanID)
	case "parent":
		return tkwire.FormatID(ev.ParentID)
	}
	key := strings.TrimPrefix(groupBy, "kv:")
	raw, ok := ev.KV[key]
	if !ok {
		return "(missing)"
	}
	return tkvalue.Format(raw)
}
