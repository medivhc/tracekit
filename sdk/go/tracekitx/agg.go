package tracekitx

import (
	"fmt"
	"sort"
	"strings"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkagg"
	"medivhc/tracekit/internal/tkvalue"
)

// Aggregate modes accepted by Aggregate and AggregateGroups. They match the
// strings used by "tracekit query --agg" and the Python SDK.
const (
	// AggCount counts matching events; the field argument is ignored.
	AggCount = tkagg.Count
	// AggSum sums a numeric field over matching events.
	AggSum = tkagg.Sum
	// AggAvg averages a numeric field over non-skipped samples.
	AggAvg = tkagg.Avg
	// AggP95 returns the nearest-rank 95th percentile of a numeric field.
	AggP95 = tkagg.P95
)

// AggResult is one typed aggregate row. Its JSON shape is identical to
// "tracekit query --agg --format json-array" and Python "AggResult":
// Events counts every selected event, Samples counts the numeric values used,
// and Skipped counts events whose field was missing or non-numeric. Count mode
// treats every selected event as a sample and leaves Field empty.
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

// Aggregate reduces one numeric kv field with sum, avg or p95, or counts
// matching events with count. An empty Dir/Files filter uses the runtime's
// segment directory, matching Query. It remains available after Close.
//
// Aggregate streams matching events instead of collecting them first, so large
// segments do not need a full []Event. QueryFilter.Limit and SkipBad are
// honored.
func (r *Runtime) Aggregate(f tracekit.QueryFilter, mode, field string) (AggResult, error) {
	result := AggResult{Agg: mode, Field: field}
	if err := validateAggMode(mode); err != nil {
		return AggResult{}, err
	}
	if mode == AggCount {
		// Count is field-independent; keep the output shape stable.
		result.Field = ""
	} else if field == "" {
		return AggResult{}, aggFieldError()
	}
	if !r.ready() {
		return result, nil
	}
	f = r.aggregateFilter(f)

	var sum float64
	var values []float64
	err := tracekit.Scan(f, func(ev tracekit.Event) error {
		result.Events++
		if mode == AggCount {
			result.Samples++
			return nil
		}
		raw, ok := ev.KV[field]
		if !ok {
			result.Skipped++
			return nil
		}
		value, ok := aggregateNumber(raw)
		if !ok {
			result.Skipped++
			return nil
		}
		result.Samples++
		sum += value
		if mode == AggP95 {
			values = append(values, value)
		}
		return nil
	})
	if err != nil {
		return AggResult{}, fmt.Errorf("tracekitx: aggregate: %w", err)
	}

	switch mode {
	case AggCount:
		result.Value = float64(result.Events)
	case AggSum:
		result.Value = sum
	case AggAvg:
		if result.Samples > 0 {
			result.Value = sum / float64(result.Samples)
		}
	case AggP95:
		result.Value = nearestRank(values, 0.95)
	}
	return result, nil
}

// AggregateGroups aggregates per group and returns rows sorted by value
// descending and then group key ascending. groupBy accepts level, event,
// trace, span, parent or kv:KEY. top > 0 keeps only the leading rows.
//
// Unlike the ungrouped Aggregate, an empty groupBy is an error: callers that
// want one row should use Aggregate. This matches the Python SDK and avoids
// returning a scalar row from a method whose result is a slice.
func (r *Runtime) AggregateGroups(
	f tracekit.QueryFilter, mode, field, groupBy string, top int,
) ([]AggResult, error) {
	if err := validateAggMode(mode); err != nil {
		return nil, err
	}
	field, err := normalizeAggField(mode, field)
	if err != nil {
		return nil, err
	}
	groupBy, err = normalizeGroupBy(groupBy)
	if err != nil {
		return nil, err
	}
	if top < 0 {
		return nil, fmt.Errorf("tracekitx: aggregate groups: top must be >= 0, got %d (0 means all groups)", top)
	}
	if !r.ready() {
		return []AggResult{}, nil
	}
	f = r.aggregateFilter(f)

	type accumulator struct {
		result AggResult
		sum    float64
		values []float64
	}
	groups := make(map[string]*accumulator)
	err = tracekit.Scan(f, func(ev tracekit.Event) error {
		key := aggregateGroupKey(ev, groupBy)
		acc := groups[key]
		if acc == nil {
			acc = &accumulator{result: AggResult{
				Agg:     mode,
				Field:   field,
				GroupBy: groupBy,
				Group:   key,
			}}
			groups[key] = acc
		}
		acc.result.Events++
		if mode == AggCount {
			acc.result.Samples++
			return nil
		}
		raw, ok := ev.KV[field]
		if !ok {
			acc.result.Skipped++
			return nil
		}
		value, ok := aggregateNumber(raw)
		if !ok {
			acc.result.Skipped++
			return nil
		}
		acc.result.Samples++
		acc.sum += value
		if mode == AggP95 {
			acc.values = append(acc.values, value)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("tracekitx: aggregate groups: %w", err)
	}

	results := make([]AggResult, 0, len(groups))
	for _, acc := range groups {
		switch mode {
		case AggCount:
			acc.result.Value = float64(acc.result.Events)
		case AggSum:
			acc.result.Value = acc.sum
		case AggAvg:
			if acc.result.Samples > 0 {
				acc.result.Value = acc.sum / float64(acc.result.Samples)
			}
		case AggP95:
			acc.result.Value = nearestRank(acc.values, 0.95)
		}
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
	return results, nil
}

// aggregateFilter mirrors Runtime.Query's default-directory behavior.
func (r *Runtime) aggregateFilter(f tracekit.QueryFilter) tracekit.QueryFilter {
	return r.withDefaultDir(f)
}

func validateAggMode(mode string) error {
	if tkagg.ValidMode(mode) {
		return nil
	}
	return fmt.Errorf(`tracekitx: aggregate: unknown agg %s (want "count", "sum", "avg", or "p95")`, errValue(mode))
}

func normalizeAggField(mode, field string) (string, error) {
	if mode == AggCount {
		return "", nil
	}
	if field == "" {
		return "", aggFieldError()
	}
	return field, nil
}

func aggFieldError() error {
	return fmt.Errorf("tracekitx: aggregate: field must not be empty (for durations use field=\"dur\")")
}

func normalizeGroupBy(groupBy string) (string, error) {
	groupBy = strings.TrimSpace(groupBy)
	if groupBy == "" {
		return "", fmt.Errorf("tracekitx: aggregate groups: group_by must not be empty (want level|event|trace|span|parent|kv:KEY)")
	}
	switch groupBy {
	case "level", "event", "trace", "span", "parent":
		return groupBy, nil
	}
	if strings.HasPrefix(groupBy, "kv:") {
		key := strings.TrimSpace(strings.TrimPrefix(groupBy, "kv:"))
		if key == "" {
			return "", fmt.Errorf("tracekitx: aggregate groups: group_by %s: missing kv field name (want kv:KEY)", errValue(groupBy))
		}
		return "kv:" + key, nil
	}
	return "", fmt.Errorf("tracekitx: aggregate groups: unknown group_by %s (want level|event|trace|span|parent|kv:KEY)", errValue(groupBy))
}

func aggregateGroupKey(ev tracekit.Event, groupBy string) string {
	return tkagg.GroupKey(ev, groupBy)
}

// aggregateNumber accepts the wire types DecodeLine can produce plus numeric
// strings and Go durations. The conversion is shared with the CLI; non-finite
// values are rejected so sum/avg/p95 never emit NaN or Inf.
func aggregateNumber(v any) (float64, bool) {
	return tkvalue.Number(v)
}

func nearestRank(values []float64, percentile float64) float64 {
	return tkvalue.NearestRank(values, percentile)
}

// formatAggValue renders kv group keys like the CLI and Python SDK. It shares
// the CLI's value renderer so both front ends quote and format identically.
func formatAggValue(v any) string {
	return tkvalue.Format(v)
}

func quoteAggValue(s string) string {
	return tkvalue.QuoteAmbiguous(s)
}
