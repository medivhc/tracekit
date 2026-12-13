package tracekitx

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkwire"
)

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
			if got := nearestRank(tc.values, 0.95); got != tc.want {
				t.Fatalf("nearestRank(%v, 0.95) = %v, want %v", tc.values, got, tc.want)
			}
		})
	}
}

// TestAggregateNumberAcceptedTypes covers the wire types DecodeLine can
// produce plus numeric strings and Go durations. Booleans and non-finite
// values must be rejected so sum/avg/p95 never emit NaN or Inf.
func TestAggregateNumberAcceptedTypes(t *testing.T) {
	cases := []struct {
		name  string
		input any
		want  float64
		ok    bool
	}{
		{"json number", json.Number("12.5"), 12.5, true},
		{"float64", float64(1.5), 1.5, true},
		{"float32", float32(2.5), 2.5, true},
		{"int", int(-3), -3, true},
		{"int64", int64(4), 4, true},
		{"uint16", uint16(7), 7, true},
		{"numeric string", "2.5", 2.5, true},
		{"duration string", "5ms", 5e6, true},
		{"bad string", "not-a-number", 0, false},
		{"bool", true, 0, false},
		{"nil", nil, 0, false},
		{"nan", math.NaN(), 0, false},
		{"positive inf", math.Inf(1), 0, false},
		{"negative inf", math.Inf(-1), 0, false},
		{"slice", []int{1}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := aggregateNumber(tc.input)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("aggregateNumber(%#v) = %v, %v; want %v, %v",
					tc.input, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestFormatAggValueTable pins the kv group-key rendering shared with the CLI
// and Python SDK, including quoting rules and the JSON fallback.
func TestFormatAggValueTable(t *testing.T) {
	cases := []struct {
		name  string
		input any
		want  string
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
		{"int64", int64(42), "42"},
		{"uint64", uint64(9), "9"},
		{"fallback", []string{"a", "b"}, `["a","b"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tkwire.FormatValue(tc.input); got != tc.want {
				t.Fatalf("tkwire.FormatValue(%#v) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestAggregateHonorsLimit confirms the streaming aggregate stops at
// QueryFilter.Limit instead of counting the whole segment.
func TestAggregateHonorsLimit(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	got, err := rt.Aggregate(
		tracekit.QueryFilter{Event: "agg.*", Limit: 2}, AggCount, "")
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if got.Events != 2 || got.Samples != 2 || got.Value != 2 {
		t.Fatalf("limited count = %+v, want events/samples/value 2", got)
	}
}

// TestAggregateGroupsTiesAndSkipped covers value-desc/group-asc ordering for
// tied rows and keeps a group whose numeric field is entirely skipped.
func TestAggregateGroupsTiesAndSkipped(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 64, Service: "ties"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "ties.one", Int("dur", 1), Str("kind", "beta"))
	rt.EmitRoot(LevelInfo, "ties.two", Int("dur", 2), Str("kind", "alpha"))
	rt.EmitRoot(LevelInfo, "ties.three", Int("dur", 3), Str("kind", "alpha"))
	rt.EmitRoot(LevelInfo, "ties.four", Str("kind", "zzz"))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	rows, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "ties.*"}, AggSum, "dur", "kv:kind", 0)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	want := []AggResult{
		{Agg: AggSum, Field: "dur", GroupBy: "kv:kind", Group: "alpha",
			Events: 2, Samples: 2, Value: 5},
		{Agg: AggSum, Field: "dur", GroupBy: "kv:kind", Group: "beta",
			Events: 1, Samples: 1, Value: 1},
		{Agg: AggSum, Field: "dur", GroupBy: "kv:kind", Group: "zzz",
			Events: 1, Samples: 0, Skipped: 1, Value: 0},
	}
	if got := sortedAggJSON(t, rows); got != sortedAggJSON(t, want) {
		t.Fatalf("rows = %s, want %s", got, sortedAggJSON(t, want))
	}

	// Equal counts must fall back to ascending group keys.
	top, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "ties.*"}, AggCount, "", "kv:kind", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(count): %v", err)
	}
	if len(top) != 3 || top[0].Group != "alpha" || top[1].Group != "beta" ||
		top[2].Group != "zzz" {
		t.Fatalf("count order = %+v, want alpha,beta,zzz", top)
	}
}

// TestAggregateModeRejectsNonCanonicalStrings keeps mode matching strict: only
// the four lower-case constants are accepted.
func TestAggregateModeRejectsNonCanonicalStrings(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()
	for _, mode := range []string{"", "AVG", "Count", " median ", "p99"} {
		t.Run(mode, func(t *testing.T) {
			_, err := rt.Aggregate(tracekit.QueryFilter{}, mode, "dur")
			if err == nil {
				t.Fatal("got nil error")
			}
			if !strings.Contains(err.Error(), "unknown agg") {
				t.Fatalf("error = %v, want unknown agg", err)
			}
		})
	}
}

// TestAggResultJSONWireShape pins the JSON used by CLI consumers: scalar rows
// omit group_by/group, grouped rows include both.
func TestAggResultJSONWireShape(t *testing.T) {
	scalar := AggResult{
		Agg: AggSum, Field: "dur", Events: 2, Samples: 1, Skipped: 1, Value: 1.5,
	}
	b, err := json.Marshal(scalar)
	if err != nil {
		t.Fatal(err)
	}
	const wantScalar = `{"agg":"sum","field":"dur","events":2,"samples":1,"skipped":1,"value":1.5}`
	if string(b) != wantScalar {
		t.Fatalf("scalar JSON = %s, want %s", b, wantScalar)
	}

	grouped := AggResult{
		Agg: AggCount, GroupBy: "level", Group: "info",
		Events: 3, Samples: 3, Value: 3,
	}
	b, err = json.Marshal(grouped)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["group_by"] != "level" || decoded["group"] != "info" {
		t.Fatalf("grouped JSON = %s, want group_by/group", b)
	}
}
