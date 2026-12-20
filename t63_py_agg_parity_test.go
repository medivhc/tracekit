package tracekit_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
)

// TestPythonBridgeAggregateParity runs the Python store against a Go-ingested
// database and requires identical aggregate rows for every mode and grouping
// dimension. The kv corpus includes a boolean, a float and a string with spaces,
// so a naive str() rendering of group keys cannot pass by accident.
func TestPythonBridgeAggregateParity(t *testing.T) {
	db := t63Fixture(t)
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()

	key := func(mode, field, groupBy string) string {
		return mode + "|" + field + "|" + groupBy
	}
	goRows := map[string][]bridge.AggResult{}
	for _, mode := range []string{"count", "sum", "avg", "p50", "p95"} {
		field := "dur"
		if mode == "count" {
			field = ""
		}
		row, _, err := store.Aggregate(tracekit.QueryFilter{}, mode, field)
		if err != nil {
			t.Fatalf("bridge Aggregate(%q): %v", mode, err)
		}
		goRows[key(mode, field, "")] = []bridge.AggResult{row}
	}
	for _, dim := range []string{"level", "event", "trace", "span", "parent", "kv:queue", "kv:ok", "kv:ratio"} {
		rows, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", dim, 0)
		if err != nil {
			t.Fatalf("bridge AggregateGroups(%q): %v", dim, err)
		}
		goRows[key("count", "", dim)] = rows
	}

	out := t47Python(t, t.TempDir(), `
import json, sys
from tracekit_embed.bridge import Store

db = sys.argv[1]
store = Store(db)
try:
    rows = {}
    for mode in ("count", "sum", "avg", "p50", "p95"):
        field = "" if mode == "count" else "dur"
        result, stats = store.aggregate(mode=mode, field=field)
        rows[mode + "|" + field + "|"] = [result.to_dict()]
    for dim in ("level", "event", "trace", "span", "parent", "kv:queue", "kv:ok", "kv:ratio"):
        results, stats = store.aggregate_groups(mode="count", group_by=dim, top=0)
        rows["count||" + dim] = [r.to_dict() for r in results]
    print(json.dumps(rows, separators=(",", ":")))
finally:
    store.close()
`, db)

	var pyRows map[string][]bridge.AggResult
	if err := json.Unmarshal([]byte(out), &pyRows); err != nil {
		t.Fatalf("decode Python aggregate rows %q: %v", out, err)
	}
	if len(pyRows) != len(goRows) {
		t.Fatalf("Python reported %d aggregates, want %d", len(pyRows), len(goRows))
	}
	for wantKey, want := range goRows {
		got, ok := pyRows[wantKey]
		if !ok {
			t.Fatalf("Python did not report %q", wantKey)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: Python %+v != Go %+v", wantKey, got, want)
		}
	}
}
