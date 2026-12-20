// Package agg holds the aggregation helpers shared by "tracekit query --agg"
// and the Go SDK: numeric parsing, nearest-rank percentiles, group keys and kv
// value rendering. Keeping one implementation matters because the CLI and the
// SDK document identical agg output (field names, group keys, p95).
package agg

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

// NumericValue accepts the JSON number types produced by DecodeLine plus a
// string that is either a number or a Go duration ("5ms"). Durations are
// written as integer nanoseconds by tracekit, so both spellings aggregate.
//
// The helper stays permissive about non-finite values: the SDK rejects them so
// sum/avg/p95 never emit NaN or Inf, while the CLI keeps the raw arithmetic.
func NumericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f, true
		}
		if d, err := time.ParseDuration(x); err == nil {
			return float64(d), true
		}
	}
	return 0, false
}

// Percentile returns the nearest-rank fraction for named percentile aggregate
// modes shared by the CLI, Go SDK and Python SDK. The second result is false
// for non-percentile modes.
func Percentile(mode string) (float64, bool) {
	switch mode {
	case "p50":
		return 0.50, true
	case "p90":
		return 0.90, true
	case "p95":
		return 0.95, true
	case "p99":
		return 0.99, true
	}
	return 0, false
}

// NearestRank returns the nearest-rank percentile of values, sorting values in
// place. An empty slice yields 0. Fractional ranks round up and are clamped to
// [1, len(values)], so p95 of fewer than 20 samples is the maximum.
func NearestRank(values []float64, percentile float64) float64 {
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

// GroupKey renders the aggregation group of ev under groupBy. groupBy is one
// of level, event, trace, span, parent or kv:KEY; a missing kv key groups as
// "(missing)". kv values render through FormatValue.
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
	return KVGroupKey(ev.KV, strings.TrimPrefix(groupBy, "kv:"))
}

// KVGroupKey renders the kv:KEY group key from a decoded kv map. The bridge
// stores kv separately from the id/level columns, so it calls this directly
// instead of building a throwaway Event; the rendering stays byte-identical to
// GroupKey.
func KVGroupKey(kv map[string]any, key string) string {
	raw, ok := kv[key]
	if !ok {
		return "(missing)"
	}
	return FormatValue(raw)
}

// FormatValue renders a decoded kv value the way the event text and logfmt
// views do: bare for scalars, quoted only when ambiguous, compact JSON for
// composite values. The CLI, the Go SDK and the Python SDK share these rules so
// group keys stay byte-identical across implementations.
func FormatValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return tktext.BareOrQuoted(x)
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
