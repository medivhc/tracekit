package tracekit_test

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
	"medivhc/tracekit/internal/agg"
)

// t63Fixture ingests the T-62 corpus into a fresh database and returns its path
// so the bridge aggregate and the NDJSON aggregate can be compared over exactly
// the same events.
func t63Fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	seg := filepath.Join(dir, "seg-0001.ndjson")
	t47Write(t, seg,
		t62Line(1000, "info", "http.request", `"queue":"inbound","len":8,"dur":100`, 1, 2, 0),
		t62Line(2000, "warn", "http.request", `"queue":"inbound","len":64,"dur":300`, 1, 3, 2),
		t62Line(3000, "error", "queue.drop", `"len":64,"reason":"two words","dur":50`, 9, 10, 2),
		t62Line(4000, "info", "queue.enqueue", `"queue":"retry","ok":true,"ratio":1.5`, 9, 11, 2),
	)
	db := filepath.Join(dir, "trace.db")
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()
	if res, err := store.Sync(seg, bridge.SyncOptions{}); err != nil || res.Inserted != 4 {
		t.Fatalf("bridge.Sync = %+v, %v", res, err)
	}
	return db
}

// TestBridgeAggregateGoMatchesExpected pins the Go bridge aggregate against
// values derived from the fixture by hand, so a parity test cannot pass by both
// implementations being wrong in the same way.
func TestBridgeAggregateGoMatchesExpected(t *testing.T) {
	store, err := bridge.Open(t63Fixture(t))
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()

	ungrouped := []struct {
		mode    string
		field   string
		value   float64
		samples int64
		skipped int64
	}{
		{"count", "", 4, 4, 0},
		{"sum", "dur", 450, 3, 1},
		{"avg", "dur", 150, 3, 1},
		{"p50", "dur", 100, 3, 1},
		{"p95", "dur", 300, 3, 1},
	}
	for _, tc := range ungrouped {
		tc := tc
		t.Run(tc.mode+"/"+tc.field, func(t *testing.T) {
			got, stats, err := store.Aggregate(tracekit.QueryFilter{}, tc.mode, tc.field)
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if got.Value != tc.value || got.Samples != tc.samples || got.Skipped != tc.skipped || got.Events != 4 {
				t.Fatalf("row = %+v, want value=%v samples=%d skipped=%d", got, tc.value, tc.samples, tc.skipped)
			}
			if stats.Lines != 4 || stats.Matched != 4 {
				t.Fatalf("stats = %+v", stats)
			}
		})
	}

	groups, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "kv:queue", 0)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	want := []bridge.AggResult{
		{Agg: "count", GroupBy: "kv:queue", Group: "inbound", Events: 2, Samples: 2, Value: 2},
		{Agg: "count", GroupBy: "kv:queue", Group: "(missing)", Events: 1, Samples: 1, Value: 1},
		{Agg: "count", GroupBy: "kv:queue", Group: "retry", Events: 1, Samples: 1, Value: 1},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("kv:queue groups = %+v, want %+v", groups, want)
	}
}

// TestBridgeAggregateMatchesNDJSONAggregate compares the SQLite aggregate with
// the NDJSON aggregate over the same events, including grouping keys and the
// skipped bookkeeping for a field that is missing on some rows.
func TestBridgeAggregateMatchesNDJSONAggregate(t *testing.T) {
	db := t63Fixture(t)
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()

	// The NDJSON side reads the same database's source segment, which the
	// fixture keeps next to the database.
	seg := filepath.Join(filepath.Dir(db), "seg-0001.ndjson")
	for _, mode := range []string{"count", "sum", "avg", "p50", "p95"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			field := "dur"
			if mode == "count" {
				field = ""
			}
			bridgeRow, _, err := store.Aggregate(tracekit.QueryFilter{}, mode, field)
			if err != nil {
				t.Fatalf("bridge Aggregate: %v", err)
			}
			ndjsonRows, _, err := aggregateNDJSON(t, seg, mode, field, "")
			if err != nil {
				t.Fatalf("ndjson aggregate: %v", err)
			}
			if len(ndjsonRows) != 1 {
				t.Fatalf("ndjson rows = %d, want 1", len(ndjsonRows))
			}
			if !reflect.DeepEqual(bridgeRow, ndjsonRows[0]) {
				t.Fatalf("bridge %+v != ndjson %+v", bridgeRow, ndjsonRows[0])
			}
		})
	}

	for _, dim := range []string{"level", "event", "trace", "span", "parent", "kv:queue", "kv:reason"} {
		dim := dim
		t.Run("group/"+dim, func(t *testing.T) {
			bridgeRows, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", dim, 0)
			if err != nil {
				t.Fatalf("bridge AggregateGroups: %v", err)
			}
			ndjsonRows, _, err := aggregateNDJSON(t, seg, "count", "", dim)
			if err != nil {
				t.Fatalf("ndjson aggregate: %v", err)
			}
			if !reflect.DeepEqual(bridgeRows, ndjsonRows) {
				t.Fatalf("bridge groups %+v != ndjson %+v", bridgeRows, ndjsonRows)
			}
		})
	}
}

// aggregateNDJSON reduces the segment with the core query path and the shared
// internal/agg helpers, i.e. the same recipe "tracekit query --agg" uses. It is
// deliberately not implemented through bridge.Store, so the parity test compares
// two independent code paths over the same events.
func aggregateNDJSON(t *testing.T, seg, mode, field, groupBy string) ([]bridge.AggResult, tracekit.ScanStats, error) {
	t.Helper()
	type acc struct {
		res    bridge.AggResult
		sum    float64
		values []float64
	}
	fold := func(a *acc, ev tracekit.Event) {
		a.res.Events++
		if mode == "count" {
			a.res.Samples++
			return
		}
		raw, ok := ev.KV[field]
		if !ok {
			a.res.Skipped++
			return
		}
		value, ok := agg.NumericValue(raw)
		if !ok {
			a.res.Skipped++
			return
		}
		a.res.Samples++
		a.sum += value
		a.values = append(a.values, value)
	}
	finish := func(a *acc) {
		switch mode {
		case "count":
			a.res.Value = float64(a.res.Events)
		case "sum":
			a.res.Value = a.sum
		case "avg":
			if a.res.Samples > 0 {
				a.res.Value = a.sum / float64(a.res.Samples)
			}
		default:
			if p, ok := agg.Percentile(mode); ok {
				a.res.Value = agg.NearestRank(a.values, p)
			}
		}
	}

	single := &acc{res: bridge.AggResult{Agg: mode, Field: field}}
	groups := make(map[string]*acc)
	stats, err := tracekit.ScanWithStats(tracekit.QueryFilter{Files: []string{seg}}, func(ev tracekit.Event) error {
		if groupBy == "" {
			fold(single, ev)
			return nil
		}
		key := agg.GroupKey(ev, groupBy)
		a := groups[key]
		if a == nil {
			a = &acc{res: bridge.AggResult{Agg: mode, Field: field, GroupBy: groupBy, Group: key}}
			groups[key] = a
		}
		fold(a, ev)
		return nil
	})
	if err != nil {
		return nil, stats, err
	}
	if groupBy == "" {
		finish(single)
		return []bridge.AggResult{single.res}, stats, nil
	}
	rows := make([]bridge.AggResult, 0, len(groups))
	for _, a := range groups {
		finish(a)
		rows = append(rows, a.res)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Value != rows[j].Value {
			return rows[i].Value > rows[j].Value
		}
		return rows[i].Group < rows[j].Group
	})
	return rows, stats, nil
}
