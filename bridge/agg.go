package bridge

import (
	"fmt"
	"sort"
	"strings"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/agg"
)

// AggModes is the documented set of `bridge query --agg` modes. It matches
// "tracekit query --agg" and the Go/Python SDK aggregate entry points.
const AggModes = "count|sum|avg|p50|p90|p95|p99"

// AggResult is one aggregate row produced by Aggregate/AggregateGroups. Its
// JSON shape is identical to the CLI "query --agg" row and the Go/Python SDK
// AggResult: Events counts every selected event, Samples counts the numeric
// values actually reduced, and Skipped counts events whose field was missing or
// non-numeric. Count mode leaves Field empty.
type AggResult struct {
	Agg     string  `json:"agg"`
	Field   string  `json:"field"`
	GroupBy string  `json:"group_by,omitempty"`
	Group   string  `json:"group,omitempty"`
	Events  int64   `json:"events"`
	Samples int64   `json:"samples"`
	Skipped int64   `json:"skipped"`
	Value   float64 `json:"value"`
}

// NormalizeAggMode validates an aggregate mode and returns its canonical
// spelling.
func NormalizeAggMode(mode string) (string, error) {
	mode = strings.TrimSpace(mode)
	switch mode {
	case "count", "sum", "avg":
		return mode, nil
	}
	if _, ok := agg.Percentile(mode); ok {
		return mode, nil
	}
	return "", fmt.Errorf(`unknown agg %q (want %s)`, mode, quoteAgg(AggModes))
}

// NormalizeAggGroupBy validates an aggregate grouping dimension and returns its
// canonical spelling. Unlike the stats grouping dimension, an empty value is an
// error: ungrouped aggregates use Aggregate.
func NormalizeAggGroupBy(groupBy string) (string, error) {
	groupBy = strings.TrimSpace(groupBy)
	if groupBy == "" {
		return "", fmt.Errorf("group_by must not be empty (want level|event|trace|span|parent|kv:KEY)")
	}
	switch groupBy {
	case "level", "event", "trace", "span", "parent":
		return groupBy, nil
	}
	if strings.HasPrefix(groupBy, "kv:") {
		key := strings.TrimSpace(strings.TrimPrefix(groupBy, "kv:"))
		if key == "" {
			return "", fmt.Errorf("group_by %q: missing kv field name (want kv:KEY)", groupBy)
		}
		return "kv:" + key, nil
	}
	return "", fmt.Errorf("unknown group_by %q (want level|event|trace|span|parent|kv:KEY)", groupBy)
}

// quoteAgg renders the mode list for error messages without importing the CLI
// diagnostic helper.
func quoteAgg(modes string) string {
	parts := strings.Split(modes, "|")
	for i, part := range parts {
		parts[i] = `"` + part + `"`
	}
	return strings.Join(parts, ", ")
}

// aggAccumulator folds decoded rows into one aggregate row. Aggregate uses one
// accumulator; AggregateGroups keeps one per group key.
type aggAccumulator struct {
	result AggResult
	sum    float64
	values []float64
}

func (a *aggAccumulator) add(mode, field string, ev tracekit.Event) {
	a.result.Events++
	if mode == "count" {
		a.result.Samples++
		return
	}
	raw, ok := ev.KV[field]
	if !ok {
		a.result.Skipped++
		return
	}
	value, ok := agg.NumericValue(raw)
	if !ok {
		a.result.Skipped++
		return
	}
	a.result.Samples++
	a.sum += value
	if _, ok := agg.Percentile(mode); ok {
		a.values = append(a.values, value)
	}
}

func (a *aggAccumulator) finish(mode string) {
	switch mode {
	case "count":
		a.result.Value = float64(a.result.Events)
	case "sum":
		a.result.Value = a.sum
	case "avg":
		if a.result.Samples > 0 {
			a.result.Value = a.sum / float64(a.result.Samples)
		}
	default:
		if p, ok := agg.Percentile(mode); ok {
			a.result.Value = agg.NearestRank(a.values, p)
		}
	}
}

// Aggregate reduces one numeric kv field over the stored rows matching f, or
// counts them. The rows are decoded from the stored raw lines and matched with
// tracekit.MatchEvent, so time/level/id/event/kv filters and f.Limit behave
// exactly like bridge query and the NDJSON path. Count mode ignores field.
//
// The returned ScanStats describe the same pass: Lines counts SQL candidate
// rows decoded, BadLines counts raw rows that failed to decode, Matched counts
// rows delivered to the aggregate.
func (s *Store) Aggregate(f tracekit.QueryFilter, mode, field string) (AggResult, tracekit.ScanStats, error) {
	mode, field, err := normalizeAggregate(mode, field)
	if err != nil {
		return AggResult{}, tracekit.ScanStats{}, fmt.Errorf("bridge: %w", err)
	}
	acc := &aggAccumulator{result: AggResult{Agg: mode, Field: field}}
	_, stats, err := s.QueryWithStats(f, func(row Row) error {
		acc.add(mode, field, row.Event)
		return nil
	})
	acc.finish(mode)
	if err != nil {
		return AggResult{}, stats, err
	}
	return acc.result, stats, nil
}

// AggregateGroups reduces one numeric kv field per group. groupBy accepts
// level, event, trace, span, parent or kv:KEY; keys are rendered by the shared
// agg.GroupKey, so they are byte-identical to "tracekit query --agg
// --group-by" and "bridge stats --by". Rows are sorted by value descending and
// then group key ascending; top > 0 keeps only the leading rows.
func (s *Store) AggregateGroups(
	f tracekit.QueryFilter, mode, field, groupBy string, top int,
) ([]AggResult, tracekit.ScanStats, error) {
	mode, field, err := normalizeAggregate(mode, field)
	if err != nil {
		return nil, tracekit.ScanStats{}, fmt.Errorf("bridge: %w", err)
	}
	groupBy, err = NormalizeAggGroupBy(groupBy)
	if err != nil {
		return nil, tracekit.ScanStats{}, fmt.Errorf("bridge: %w", err)
	}
	if top < 0 {
		return nil, tracekit.ScanStats{}, fmt.Errorf("bridge: top must be >= 0 (0 means all groups)")
	}
	groups := make(map[string]*aggAccumulator)
	_, stats, err := s.QueryWithStats(f, func(row Row) error {
		key := agg.GroupKey(row.Event, groupBy)
		acc := groups[key]
		if acc == nil {
			acc = &aggAccumulator{result: AggResult{Agg: mode, Field: field, GroupBy: groupBy, Group: key}}
			groups[key] = acc
		}
		acc.add(mode, field, row.Event)
		return nil
	})
	if err != nil {
		return nil, stats, err
	}
	results := make([]AggResult, 0, len(groups))
	for _, acc := range groups {
		acc.finish(mode)
		results = append(results, acc.result)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Value != results[j].Value {
			return results[i].Value > results[j].Value
		}
		return results[i].Group < results[j].Group
	})
	if top > 0 && len(results) > top {
		results = results[:top]
	}
	return results, stats, nil
}

// normalizeAggregate validates the mode and field pair. Count mode is
// field-independent, so its Field is always empty and numeric modes require a
// field name.
func normalizeAggregate(mode, field string) (string, string, error) {
	mode, err := NormalizeAggMode(mode)
	if err != nil {
		return "", "", err
	}
	if mode == "count" {
		return mode, "", nil
	}
	field = strings.TrimSpace(field)
	if field == "" {
		return "", "", fmt.Errorf(`field must not be empty (for durations use field="dur")`)
	}
	return mode, field, nil
}
