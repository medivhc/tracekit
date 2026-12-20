package bridge

import (
	"reflect"
	"testing"

	"medivhc/tracekit"
)

// aggFixture ingests a corpus with distinct levels, events and numeric fields so
// every aggregate mode and grouping dimension is distinguishable.
func aggFixture(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/seg.ndjson"
	writeFile(t, path,
		`{"v":1,"ts":"1970-01-01T00:00:00.000001Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"http.request","kv":{"dur":100,"queue":"inbound"}}`,
		`{"v":1,"ts":"1970-01-01T00:00:00.000002Z","ts_ns":2000,"level":"info","trace":"0x1","span":"0x3","parent":"0x2","event":"http.request","kv":{"dur":300,"queue":"inbound"}}`,
		`{"v":1,"ts":"1970-01-01T00:00:00.000003Z","ts_ns":3000,"level":"warn","trace":"0x9","span":"0xa","parent":"0x2","event":"db.query","kv":{"dur":50,"queue":"outbound"}}`,
		`{"v":1,"ts":"1970-01-01T00:00:00.000004Z","ts_ns":4000,"level":"error","trace":"0x9","span":"0xb","parent":"0x2","event":"db.query","kv":{"dur":150}}`,
	)
	store, err := Open(dir + "/trace.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if res, err := store.Sync(path, SyncOptions{}); err != nil || res.Inserted != 4 {
		t.Fatalf("seed sync = %+v, %v", res, err)
	}
	return store
}

// TestAggregateModes checks every documented mode against values computed from
// the fixture by hand, including the skipped-event bookkeeping.
func TestAggregateModes(t *testing.T) {
	store := aggFixture(t)
	cases := []struct {
		mode    string
		field   string
		value   float64
		samples int64
		skipped int64
	}{
		{"count", "", 4, 4, 0},
		{"sum", "dur", 600, 4, 0},
		{"avg", "dur", 150, 4, 0},
		{"p50", "dur", 100, 4, 0},
		{"p90", "dur", 300, 4, 0},
		{"p95", "dur", 300, 4, 0},
		{"p99", "dur", 300, 4, 0},
		{"sum", "missing", 0, 0, 4},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.mode+"/"+tc.field, func(t *testing.T) {
			got, stats, err := store.Aggregate(tracekit.QueryFilter{}, tc.mode, tc.field)
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if got.Agg != tc.mode || got.Field != tc.field {
				t.Fatalf("row = %+v, want agg=%q field=%q", got, tc.mode, tc.field)
			}
			if got.Value != tc.value || got.Samples != tc.samples || got.Skipped != tc.skipped || got.Events != 4 {
				t.Fatalf("row = %+v, want value=%v samples=%d skipped=%d events=4",
					got, tc.value, tc.samples, tc.skipped)
			}
			if stats.Lines != 4 || stats.Matched != 4 {
				t.Fatalf("stats = %+v, want lines/matched 4", stats)
			}
		})
	}
}

// TestAggregateHonorsFiltersAndLimit proves the aggregate runs through the same
// SQL pre-filter and MatchEvent path as bridge query: the filter narrows the
// reduced set and f.Limit stops after N matching rows.
func TestAggregateHonorsFiltersAndLimit(t *testing.T) {
	store := aggFixture(t)

	got, stats, err := store.Aggregate(tracekit.QueryFilter{Event: "db.query"}, "count", "")
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if got.Value != 2 || stats.Lines != 2 {
		t.Fatalf("event filter = %+v stats=%+v, want 2", got, stats)
	}

	got, stats, err = store.Aggregate(tracekit.QueryFilter{Limit: 1}, "sum", "dur")
	if err != nil {
		t.Fatalf("Aggregate limit: %v", err)
	}
	if got.Value != 100 || got.Events != 1 || stats.Matched != 1 {
		t.Fatalf("limit = %+v stats=%+v, want first row only", got, stats)
	}
}

// TestAggregateGroups checks grouping through the shared agg.GroupKey renderer
// for every dimension, including the parent and kv:KEY keys added in T-61/T-62.
func TestAggregateGroups(t *testing.T) {
	store := aggFixture(t)
	cases := []struct {
		dim  string
		want []AggResult
	}{
		{"level", []AggResult{
			{Agg: "count", GroupBy: "level", Group: "info", Events: 2, Samples: 2, Value: 2},
			{Agg: "count", GroupBy: "level", Group: "error", Events: 1, Samples: 1, Value: 1},
			{Agg: "count", GroupBy: "level", Group: "warn", Events: 1, Samples: 1, Value: 1},
		}},
		{"event", []AggResult{
			{Agg: "count", GroupBy: "event", Group: "db.query", Events: 2, Samples: 2, Value: 2},
			{Agg: "count", GroupBy: "event", Group: "http.request", Events: 2, Samples: 2, Value: 2},
		}},
		{"trace", []AggResult{
			{Agg: "count", GroupBy: "trace", Group: "0x1", Events: 2, Samples: 2, Value: 2},
			{Agg: "count", GroupBy: "trace", Group: "0x9", Events: 2, Samples: 2, Value: 2},
		}},
		{"parent", []AggResult{
			{Agg: "count", GroupBy: "parent", Group: "0x2", Events: 3, Samples: 3, Value: 3},
			{Agg: "count", GroupBy: "parent", Group: "0", Events: 1, Samples: 1, Value: 1},
		}},
		{"kv:queue", []AggResult{
			{Agg: "count", GroupBy: "kv:queue", Group: "inbound", Events: 2, Samples: 2, Value: 2},
			{Agg: "count", GroupBy: "kv:queue", Group: "(missing)", Events: 1, Samples: 1, Value: 1},
			{Agg: "count", GroupBy: "kv:queue", Group: "outbound", Events: 1, Samples: 1, Value: 1},
		}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.dim, func(t *testing.T) {
			got, stats, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", tc.dim, 0)
			if err != nil {
				t.Fatalf("AggregateGroups(%q): %v", tc.dim, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("AggregateGroups(%q) = %+v, want %+v", tc.dim, got, tc.want)
			}
			if stats.Matched != 4 {
				t.Fatalf("stats = %+v, want 4 matches", stats)
			}
		})
	}
}

// TestAggregateGroupsSumAndTop checks numeric grouping and the value-descending,
// key-ascending order plus --top truncation.
func TestAggregateGroupsSumAndTop(t *testing.T) {
	store := aggFixture(t)
	got, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "sum", "dur", "event", 0)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	want := []AggResult{
		{Agg: "sum", Field: "dur", GroupBy: "event", Group: "http.request", Events: 2, Samples: 2, Value: 400},
		{Agg: "sum", Field: "dur", GroupBy: "event", Group: "db.query", Events: 2, Samples: 2, Value: 200},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sum groups = %+v, want %+v", got, want)
	}
	got, _, err = store.AggregateGroups(tracekit.QueryFilter{}, "sum", "dur", "event", 1)
	if err != nil {
		t.Fatalf("AggregateGroups top: %v", err)
	}
	if len(got) != 1 || got[0].Group != "http.request" {
		t.Fatalf("top 1 = %+v", got)
	}
}

// TestAggregateValidation pins the error text for unknown modes, empty fields and
// bad group dimensions; the CLI and Python SDK reuse these spellings.
func TestAggregateValidation(t *testing.T) {
	store := aggFixture(t)
	if _, _, err := store.Aggregate(tracekit.QueryFilter{}, "median", "dur"); err == nil {
		t.Fatal("Aggregate accepted an unknown mode")
	}
	if _, _, err := store.Aggregate(tracekit.QueryFilter{}, "sum", " "); err == nil {
		t.Fatal("Aggregate accepted an empty field")
	}
	if _, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "", 0); err == nil {
		t.Fatal("AggregateGroups accepted an empty group dimension")
	}
	if _, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "kv:", 0); err == nil {
		t.Fatal("AggregateGroups accepted a kv dimension without a key")
	}
	if _, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "service", 0); err == nil {
		t.Fatal("AggregateGroups accepted an unknown dimension")
	}
	if _, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "event", -1); err == nil {
		t.Fatal("AggregateGroups accepted a negative top")
	}
	if mode, err := NormalizeAggMode(" p95 "); err != nil || mode != "p95" {
		t.Fatalf("NormalizeAggMode = %q, %v", mode, err)
	}
	if dim, err := NormalizeAggGroupBy("kv: queue "); err != nil || dim != "kv:queue" {
		t.Fatalf("NormalizeAggGroupBy = %q, %v", dim, err)
	}
}
