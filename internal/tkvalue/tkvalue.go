// Package tkvalue holds the value conversion and rendering helpers shared by
// the core library, the Go SDK, the CLI and the SQLite bridge.
//
// Two families live here. The numeric helpers parse the JSON/duration spellings
// used by kv filters and aggregation, and compute nearest-rank percentiles.
// The text helpers render kv values for the text/logfmt/aggregate views and
// clip caller-supplied values for error messages.
package tkvalue

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxValueBytes bounds how much of a caller-supplied value an error message
// quotes. Filesystem paths are intentionally not clipped: an error that cannot
// name the file is harder to act on than a long line.
const MaxValueBytes = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune. The
// result is not marked; callers that echo the value add their own marker.
func Clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// Quote renders s as a Go-quoted string of at most MaxValueBytes bytes. Long
// values keep a "..." marker so the reader can tell that the displayed text is
// not the whole input. Short values match strconv.Quote exactly.
func Quote(s string) string {
	if len(s) <= MaxValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(Clip(s, MaxValueBytes-len(marker)) + marker)
}

// Number converts a decoded kv value to a float64. It accepts every numeric
// type DecodeLine can produce plus numeric strings and Go durations ("5ms").
// Non-finite values are rejected so sum/avg/p95 never emit NaN or Inf.
func Number(v any) (float64, bool) {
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
		var ok bool
		value, ok = ParseNumber(x)
		if !ok {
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

// ParseNumber accepts a plain number or a Go duration ("5ms"). Durations are
// encoded as integer nanoseconds by the event encoder, so "5ms" is comparable
// with a duration field stored as 5000000.
func ParseNumber(s string) (float64, bool) {
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v, true
	}
	if d, err := time.ParseDuration(s); err == nil {
		return float64(d), true
	}
	return 0, false
}

// NearestRank returns the nearest-rank percentile of values, sorting them in
// place. An empty slice yields zero. For fewer than 20 samples p95 is the
// maximum; at n=20 the rank is 19, not the maximum.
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

// Format renders a decoded kv value the way the event text and logfmt views
// do: bare for scalars, quoted only when ambiguous, compact JSON for composite
// values. It matches the Python SDK's group-key rendering.
func Format(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return QuoteAmbiguous(x)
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

// QuoteAmbiguous keeps simple values bare (path=/a, queue=inbound) and quotes
// anything containing separators or whitespace so the line stays parseable by
// eye and by shell tools.
func QuoteAmbiguous(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"'=\\") {
		return strconv.Quote(s)
	}
	return s
}
