package tracekit_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"medivhc/tracekit/bridge"
)

func t65PruneCounts(res bridge.PruneResult) map[string]any {
	return map[string]any{
		"events_deleted":  res.EventsDeleted,
		"sources_deleted": res.SourcesDeleted,
		"events_before":   res.EventsBefore,
		"events_after":    res.EventsAfter,
		"sources_before":  res.SourcesBefore,
		"sources_after":   res.SourcesAfter,
		"vacuumed":        res.Vacuumed,
		"dry_run":         res.DryRun,
	}
}

// TestT65PruneDropEmptyCombinedGoPythonParity is the T-65 cross-language guard
// for prune with drop_empty_sources combined with an event delete. Both stores
// must predict the newly emptied source in the dry run, leave the database
// untouched, and then report the same counters while really removing it.
func TestT65PruneDropEmptyCombinedGoPythonParity(t *testing.T) {
	goDB, _ := t64Fixture(t)
	pyDB, _ := t64Fixture(t)

	goStore, err := bridge.Open(goDB)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer goStore.Close()

	goDry, err := goStore.Prune(bridge.PruneOptions{
		BeforeNS: 3000, DropEmptySources: true, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Go Prune dry run: %v", err)
	}
	if goDry.EventsDeleted != 2 || goDry.SourcesDeleted != 1 ||
		goDry.SourcesBefore != 2 || goDry.SourcesAfter != 1 {
		t.Fatalf("Go dry counters = %+v, want 2 events and 1 source deleted", goDry)
	}
	goDrySources, err := goStore.Sources()
	if err != nil {
		t.Fatalf("Go Sources after dry run: %v", err)
	}
	goDryNames := t64QueryNames(t, goStore)
	if len(goDrySources) != 2 || len(goDryNames) != 3 {
		t.Fatalf("Go dry run changed database: sources=%d names=%v",
			len(goDrySources), goDryNames)
	}

	goReal, err := goStore.Prune(bridge.PruneOptions{
		BeforeNS: 3000, DropEmptySources: true,
	})
	if err != nil {
		t.Fatalf("Go Prune: %v", err)
	}
	if goReal.SourcesDeleted != 1 || goReal.SourcesAfter != 1 {
		t.Fatalf("Go real counters = %+v, want 1 source deleted", goReal)
	}
	goRealSources, err := goStore.Sources()
	if err != nil {
		t.Fatalf("Go Sources: %v", err)
	}
	goRealNames := t64QueryNames(t, goStore)
	if len(goRealSources) != 1 || !reflect.DeepEqual(goRealNames, []string{"a.new"}) {
		t.Fatalf("Go real run kept sources=%d names=%v, want 1 source and [a.new]",
			len(goRealSources), goRealNames)
	}

	body := `
import json, sys
from tracekit_embed.bridge import Store

store = Store(sys.argv[1])
try:
    dry = store.prune(before_ns=3000, drop_empty_sources=True, dry_run=True)
    dry_state = {
        "counts": dry.to_dict(),
        "sources": len(store.sources()),
        "names": [event.name for event in store.query()],
    }
    real = store.prune(before_ns=3000, drop_empty_sources=True)
    real_state = {
        "counts": real.to_dict(),
        "sources": len(store.sources()),
        "names": [event.name for event in store.query()],
    }
    print(json.dumps({"dry": dry_state, "real": real_state}))
finally:
    store.close()
`
	out := t47Python(t, t.TempDir(), body, pyDB)
	var py struct {
		Dry struct {
			Counts  map[string]any `json:"counts"`
			Sources int            `json:"sources"`
			Names   []string       `json:"names"`
		} `json:"dry"`
		Real struct {
			Counts  map[string]any `json:"counts"`
			Sources int            `json:"sources"`
			Names   []string       `json:"names"`
		} `json:"real"`
	}
	if err := json.Unmarshal([]byte(out), &py); err != nil {
		t.Fatalf("decode Python prune parity: %v\n%s", err, out)
	}

	compare := func(label string, want map[string]any, got map[string]any) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: Python keys = %v, want %v", label, got, want)
		}
		for key, wantValue := range want {
			gotValue, ok := got[key]
			if !ok {
				t.Fatalf("%s: Python result missing %q", label, key)
			}
			if !sameJSONScalar(wantValue, gotValue) {
				t.Fatalf("%s key %q: Go=%v Python=%v", label, key, wantValue, gotValue)
			}
		}
	}
	compare("dry", t65PruneCounts(goDry), py.Dry.Counts)
	compare("real", t65PruneCounts(goReal), py.Real.Counts)

	if py.Dry.Sources != 2 || len(py.Dry.Names) != 3 {
		t.Fatalf("Python dry run changed database: sources=%d names=%v",
			py.Dry.Sources, py.Dry.Names)
	}
	if py.Real.Sources != 1 || !reflect.DeepEqual(py.Real.Names, []string{"a.new"}) {
		t.Fatalf("Python real run kept sources=%d names=%v, want 1 source and [a.new]",
			py.Real.Sources, py.Real.Names)
	}
}
