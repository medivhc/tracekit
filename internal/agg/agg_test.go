package agg

import (
	"encoding/json"
	"math"
	"testing"

	"medivhc/tracekit"
)

func TestNumericValue(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want float64
		ok   bool
	}{
		{"json number", json.Number("1.5"), 1.5, true},
		{"float64", float64(2), 2, true},
		{"float32", float32(2.5), 2.5, true},
		{"int", -3, -3, true},
		{"int64", int64(-3), -3, true},
		{"uint64", uint64(4), 4, true},
		{"numeric string", "5", 5, true},
		{"duration string", "5ms", 5e6, true},
		{"bad string", "nope", 0, false},
		{"nil", nil, 0, false},
		{"bool", true, 0, false},
		{"slice", []int{1}, 0, false},
		{"nan is permissive", math.NaN(), math.NaN(), true},
		{"inf is permissive", math.Inf(1), math.Inf(1), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NumericValue(tc.in)
			if ok != tc.ok {
				t.Fatalf("NumericValue(%#v) ok = %v, want %v", tc.in, ok, tc.ok)
			}
			if !ok {
				return
			}
			if math.IsNaN(tc.want) {
				if !math.IsNaN(got) {
					t.Fatalf("NumericValue(%#v) = %v, want NaN", tc.in, got)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("NumericValue(%#v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestNearestRankEdgeCases pins the percentile helper used by p95. For fewer
// than 20 samples nearest-rank selects the maximum; at n=20 the rank is 19, so
// it must not silently round up to the maximum.
func TestNearestRankEdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		values []float64
		want   float64
	}{
		{"empty", nil, 0},
		{"single", []float64{7}, 7},
		{"unsorted", []float64{3, 1, 2}, 3},
		{"four values", []float64{4, 1, 3, 2}, 4},
		{"twenty values", func() []float64 {
			out := make([]float64, 20)
			for i := range out {
				out[i] = float64(20 - i)
			}
			return out
		}(), 19}, // ceil(0.95*20) == 19, so p95 is the 19th value, not the max
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NearestRank(tc.values, 0.95); got != tc.want {
				t.Fatalf("NearestRank(%v, 0.95) = %v, want %v", tc.values, got, tc.want)
			}
		})
	}
}

func TestFormatValue(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, "null"},
		{"true", true, "true"},
		{"false", false, "false"},
		{"plain", "plain", "plain"},
		{"space", "with space", `"with space"`},
		{"empty", "", `""`},
		{"quote", `a"b`, `"a\"b"`},
		{"json number", json.Number("12.50"), "12.50"},
		{"float", 1.5, "1.5"},
		{"float32", float32(2.5), "2.5"},
		{"int64", int64(42), "42"},
		{"uint64", uint64(9), "9"},
		{"fallback", []string{"a", "b"}, `["a","b"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatValue(tc.in); got != tc.want {
				t.Fatalf("FormatValue(%#v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestGroupKey(t *testing.T) {
	ev := tracekit.Event{
		Level:    tracekit.LevelWarn,
		Name:     "db.query",
		TraceID:  0xab,
		SpanID:   0,
		ParentID: 0x7,
		KV: map[string]any{
			"queue":  "in bound",
			"n":      json.Number("12.50"),
			"dur":    15e6,
			"absent": nil,
		},
	}
	cases := []struct {
		groupBy string
		want    string
	}{
		{"level", "warn"},
		{"event", "db.query"},
		{"trace", "0xab"},
		{"span", "0"},
		{"parent", "0x7"},
		{"kv:queue", `"in bound"`},
		{"kv:n", "12.50"},
		{"kv:dur", "1.5e+07"},
		{"kv:absent", "null"},
		{"kv:missing", "(missing)"},
	}
	for _, tc := range cases {
		t.Run(tc.groupBy, func(t *testing.T) {
			if got := GroupKey(ev, tc.groupBy); got != tc.want {
				t.Fatalf("GroupKey(%s) = %q, want %q", tc.groupBy, got, tc.want)
			}
		})
	}
}
