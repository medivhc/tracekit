package tracekit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
)

// t64Fixture builds a database whose events straddle the prune bound and live
// in two sources, so a source filter and a time bound are both observable.
func t64Fixture(t *testing.T) (db string, segs []string) {
	t.Helper()
	dir := t.TempDir()
	segs = []string{
		filepath.Join(dir, "seg-1.ndjson"),
		filepath.Join(dir, "seg-2.ndjson"),
	}
	t47Write(t, segs[0],
		t62Line(1000, "info", "a.old", `"dur":1`, 1, 2, 0),
		t62Line(2000, "info", "a.mid", `"dur":2`, 1, 3, 0),
	)
	t47Write(t, segs[1],
		t62Line(3000, "warn", "a.new", `"dur":3`, 1, 4, 0),
	)
	db = filepath.Join(dir, "trace.db")
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()
	for _, seg := range segs {
		if _, err := store.Sync(seg, bridge.SyncOptions{}); err != nil {
			t.Fatalf("bridge.Sync(%s): %v", seg, err)
		}
	}
	return db, segs
}

// TestPruneDryRunCountersAreSharedAcrossLanguages is the parity guard: the Go
// store and the Python store must report the same dry-run counters over the
// same database. A dry run is used so both implementations observe the same
// unmodified state, which makes the comparison order-independent.
func TestPruneDryRunCountersAreSharedAcrossLanguages(t *testing.T) {
	db, segs := t64Fixture(t)

	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()

	cases := []bridge.PruneOptions{
		{BeforeNS: 2000},
		{BeforeNS: 3000},
		{BeforeNS: 9999},
		{Sources: []string{segs[0]}},
		{BeforeNS: 9999, Sources: []string{segs[0]}},
		{BeforeNS: 9999, Sources: []string{segs[0]}, DropEmptySources: true},
		{BeforeNS: 3000, DropEmptySources: true},
		{BeforeNS: 9999, DropEmptySources: true},
		{DropEmptySources: true},
	}
	goRows := make([]map[string]any, len(cases))
	for i, opts := range cases {
		opts.DryRun = true
		res, err := store.Prune(opts)
		if err != nil {
			t.Fatalf("Prune(%+v): %v", opts, err)
		}
		goRows[i] = map[string]any{
			"events_deleted":  res.EventsDeleted,
			"events_before":   res.EventsBefore,
			"events_after":    res.EventsAfter,
			"sources_deleted": res.SourcesDeleted,
			"sources_before":  res.SourcesBefore,
			"sources_after":   res.SourcesAfter,
			"dry_run":         res.DryRun,
		}
	}

	// The Python side receives the same options and prints its counters as
	// JSON. Sources are passed as a positional argv list because the fixture
	// paths are temporary directories.
	body := `
import json, sys
from tracekit_embed.bridge import Store

db = sys.argv[1]
segs = sys.argv[2:]
cases = [
    {"before_ns": 2000},
    {"before_ns": 3000},
    {"before_ns": 9999},
    {"sources": [segs[0]]},
    {"before_ns": 9999, "sources": [segs[0]]},
    {"before_ns": 9999, "sources": [segs[0]], "drop_empty_sources": True},
    {"before_ns": 3000, "drop_empty_sources": True},
    {"before_ns": 9999, "drop_empty_sources": True},
    {"drop_empty_sources": True},
]
store = Store(db)
try:
    rows = []
    for case in cases:
        result = store.prune(dry_run=True, **case)
        rows.append({
            "events_deleted": result.events_deleted,
            "events_before": result.events_before,
            "events_after": result.events_after,
            "sources_deleted": result.sources_deleted,
            "sources_before": result.sources_before,
            "sources_after": result.sources_after,
            "dry_run": result.dry_run,
        })
    print(json.dumps(rows))
finally:
    store.close()
`
	out := t47Python(t, t.TempDir(), body, append([]string{db}, segs...)...)
	var pyRows []map[string]any
	if err := json.Unmarshal([]byte(out), &pyRows); err != nil {
		t.Fatalf("decode Python prune rows: %v\n%s", err, out)
	}
	if len(pyRows) != len(goRows) {
		t.Fatalf("Python returned %d rows, want %d", len(pyRows), len(goRows))
	}
	for i := range goRows {
		for key, want := range goRows[i] {
			// JSON numbers decode as float64; compare through the same shape.
			got, ok := pyRows[i][key]
			if !ok {
				t.Fatalf("case %d: Python row missing %q", i, key)
			}
			if !sameJSONScalar(want, got) {
				t.Fatalf("case %d key %q: Go=%v Python=%v", i, key, want, got)
			}
		}
	}

	// The dry runs must not have touched the database.
	if got := t64QueryNames(t, store); len(got) != 3 {
		t.Fatalf("dry runs changed the database: %v", got)
	}
}

// TestPruneRealRunAgreesWithPython applies the same real prune through Go and
// Python on two copies of one fixture and compares the surviving rows.
func TestPruneRealRunAgreesWithPython(t *testing.T) {
	goDB, _ := t64Fixture(t)
	pyDB, _ := t64Fixture(t)

	goStore, err := bridge.Open(goDB)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer goStore.Close()
	goRes, err := goStore.Prune(bridge.PruneOptions{BeforeNS: 2500})
	if err != nil {
		t.Fatalf("Go Prune: %v", err)
	}
	goNames := t64QueryNames(t, goStore)

	body := `
import json, sys
from tracekit_embed.bridge import Store

store = Store(sys.argv[1])
try:
    result = store.prune(before_ns=2500)
    print(json.dumps({
        "names": [event.name for event in store.query()],
        "deleted": result.events_deleted,
    }))
finally:
    store.close()
`
	out := t47Python(t, t.TempDir(), body, pyDB)
	var py struct {
		Names   []string `json:"names"`
		Deleted int64    `json:"deleted"`
	}
	if err := json.Unmarshal([]byte(out), &py); err != nil {
		t.Fatalf("decode Python prune result: %v\n%s", err, out)
	}
	if len(goNames) != len(py.Names) {
		t.Fatalf("Go kept %v, Python kept %v", goNames, py.Names)
	}
	for i := range goNames {
		if goNames[i] != py.Names[i] {
			t.Fatalf("row %d: Go=%q Python=%q", i, goNames[i], py.Names[i])
		}
	}
	// ts 1000 and 2000 are both below the bound, so two rows go.
	if py.Deleted != 2 || goRes.EventsDeleted != py.Deleted {
		t.Fatalf("deleted: Go=%d Python=%d, want 2 each", goRes.EventsDeleted, py.Deleted)
	}
}

func t64QueryNames(t *testing.T, store *bridge.Store) []string {
	t.Helper()
	var names []string
	if _, err := store.Query(tracekit.QueryFilter{}, func(row bridge.Row) error {
		names = append(names, row.Event.Name)
		return nil
	}); err != nil {
		t.Fatalf("Query: %v", err)
	}
	return names
}

// sameJSONScalar compares a Go int64/bool against the float64/bool shape that
// encoding/json produces when decoding a Python row.
func sameJSONScalar(want, got any) bool {
	switch w := want.(type) {
	case bool:
		g, ok := got.(bool)
		return ok && g == w
	case int64:
		g, ok := got.(float64)
		return ok && g == float64(w)
	case int:
		g, ok := got.(float64)
		return ok && g == float64(w)
	}
	return false
}

// t64Sanity keeps the fixture paths readable in failure messages and proves
// the helper segment writer produced real files.
func TestT64FixtureWritesSegments(t *testing.T) {
	_, segs := t64Fixture(t)
	for _, seg := range segs {
		info, err := os.Stat(seg)
		if err != nil {
			t.Fatalf("stat %s: %v", seg, err)
		}
		if info.Size() == 0 {
			t.Fatalf("%s is empty", seg)
		}
	}
}
