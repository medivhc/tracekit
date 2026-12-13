package tracekitx

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tktext"
	"medivhc/tracekit/internal/tkwire"
)

// Aggregate modes accepted by Aggregate and AggregateGroups. They match the
// strings used by "tracekit query --agg" and the Python SDK.
const (
	// AggCount counts matching events; the field argument is ignored.
	AggCount = "count"
	// AggSum sums a numeric field over matching events.
	AggSum = "sum"
	// AggAvg averages a numeric field over non-skipped samples.
	AggAvg = "avg"
	// AggP95 returns the nearest-rank 95th percentile of a numeric field.
	AggP95 = "p95"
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

// aggBucket accumulates one Aggregate/AggregateGroups row: the row counters
// plus the numeric state behind sum/avg/p95. Both entry points fold events in
// through add and render the value through finish, so a scalar run and a
// grouped run can never disagree about which events count as samples or how
// the reduced value is computed.
type aggBucket struct {
	row    AggResult
	sum    float64
	values []float64
}

// add folds one event into the bucket. Events counts every selected event;
// count mode treats each one as a sample, while the numeric modes count a
// sample only when field is present and numeric and count the rest as skipped.
func (b *aggBucket) add(mode, field string, ev tracekit.Event) {
	b.row.Events++
	if mode == AggCount {
		b.row.Samples++
		return
	}
	raw, ok := ev.KV[field]
	if !ok {
		b.row.Skipped++
		return
	}
	value, ok := aggregateNumber(raw)
	if !ok {
		b.row.Skipped++
		return
	}
	b.row.Samples++
	b.sum += value
	if mode == AggP95 {
		b.values = append(b.values, value)
	}
}

// finish stores the reduced value for mode. It must be called once after the
// final add; an empty bucket keeps Value at zero like the original scalar and
// grouped code paths did.
func (b *aggBucket) finish(mode string) {
	switch mode {
	case AggCount:
		b.row.Value = float64(b.row.Events)
	case AggSum:
		b.row.Value = b.sum
	case AggAvg:
		if b.row.Samples > 0 {
			b.row.Value = b.sum / float64(b.row.Samples)
		}
	case AggP95:
		b.row.Value = nearestRank(b.values, 0.95)
	}
}

// Aggregate reduces one numeric kv field with sum, avg or p95, or counts
// matching events with count. An empty Dir/Files filter uses the runtime's
// segment directory, matching Query. It remains available after Close.
//
// Aggregate streams matching events instead of collecting them first, so large
// segments do not need a full []Event. QueryFilter.Limit and SkipBad are
// honored.
func (r *Runtime) Aggregate(f tracekit.QueryFilter, mode, field string) (AggResult, error) {
	bucket := aggBucket{row: AggResult{Agg: mode, Field: field}}
	if err := validateAggMode(mode); err != nil {
		return AggResult{}, err
	}
	if mode == AggCount {
		// Count is field-independent; keep the output shape stable.
		bucket.row.Field = ""
	} else if field == "" {
		return AggResult{}, aggFieldError()
	}
	if !r.ready() {
		return bucket.row, nil
	}
	f = r.defaultFilter(f)

	err := tracekit.Scan(f, func(ev tracekit.Event) error {
		bucket.add(mode, field, ev)
		return nil
	})
	if err != nil {
		return AggResult{}, fmt.Errorf("tracekitx: aggregate: %w", err)
	}
	bucket.finish(mode)
	return bucket.row, nil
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
	f = r.defaultFilter(f)

	groups := make(map[string]*aggBucket)
	err = tracekit.Scan(f, func(ev tracekit.Event) error {
		key := aggregateGroupKey(ev, groupBy)
		bucket := groups[key]
		if bucket == nil {
			bucket = &aggBucket{row: AggResult{
				Agg:     mode,
				Field:   field,
				GroupBy: groupBy,
				Group:   key,
			}}
			groups[key] = bucket
		}
		bucket.add(mode, field, ev)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("tracekitx: aggregate groups: %w", err)
	}

	buckets := make([]*aggBucket, 0, len(groups))
	for _, bucket := range groups {
		bucket.finish(mode)
		buckets = append(buckets, bucket)
	}
	sort.Slice(buckets, func(i, j int) bool {
		if buckets[i].row.Value != buckets[j].row.Value {
			return buckets[i].row.Value > buckets[j].row.Value
		}
		return buckets[i].row.Group < buckets[j].row.Group
	})
	if top > 0 && len(buckets) > top {
		buckets = buckets[:top]
	}
	results := make([]AggResult, len(buckets))
	for i, bucket := range buckets {
		results[i] = bucket.row
	}
	return results, nil
}

func validateAggMode(mode string) error {
	switch mode {
	case AggCount, AggSum, AggAvg, AggP95:
		return nil
	default:
		return fmt.Errorf(`tracekitx: aggregate: unknown agg %s (want "count", "sum", "avg", or "p95")`, errValue(mode))
	}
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
	return formatAggValue(raw)
}

// aggregateNumber accepts the JSON number types produced by DecodeLine plus a
// string that is either a number or a Go duration ("5ms"). Non-finite values
// are rejected so sum/avg/p95 never emit NaN or Inf.
func aggregateNumber(v any) (float64, bool) {
	var value float64
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return 0, false
		}
		value = f
	case float64:
		value = x
	case float32:
		value = float64(x)
	case int:
		value = float64(x)
	case int8:
		value = float64(x)
	case int16:
		value = float64(x)
	case int32:
		value = float64(x)
	case int64:
		value = float64(x)
	case uint:
		value = float64(x)
	case uint8:
		value = float64(x)
	case uint16:
		value = float64(x)
	case uint32:
		value = float64(x)
	case uint64:
		value = float64(x)
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			value = f
		} else if d, err := time.ParseDuration(x); err == nil {
			value = float64(d)
		} else {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func nearestRank(values []float64, percentile float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	rank := int(math.Ceil(percentile * float64(len(values))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(values) {
		rank = len(values)
	}
	return values[rank-1]
}

// formatAggValue renders kv group keys like the CLI and Python SDK.
func formatAggValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return quoteAggValue(x)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'g', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	default:
		if b, err := json.Marshal(x); err == nil {
			return string(b)
		}
		return fmt.Sprint(x)
	}
}

// quoteAggValue renders a string group key, keeping simple values bare and
// quoting anything that would need escaping in a key=value token. The rule is
// shared with the CLI's text/logfmt formatter through internal/tktext.
func quoteAggValue(s string) string { return tktext.QuoteIfAmbiguous(s) }
