package tracekitx

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

func TestAggregateAndQueryWithSegmentIndexMatch(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	idx, err := rt.BuildIndex(tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	if len(idx.Segments) == 0 {
		t.Fatal("BuildIndex returned no segments")
	}
	path := filepath.Join(dir, SegmentIndexFilename)
	if err := idx.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := rt.LoadIndex(path)
	if err != nil {
		t.Fatalf("LoadIndex: %v", err)
	}

	warn := LevelWarn
	filters := []tracekit.QueryFilter{
		{},
		{Event: "agg.*"},
		{Event: "agg.one"},
		{MinLevel: &warn},
		{Since: time.Unix(0, 0)},
	}
	for _, base := range filters {
		plainQuery, plainErr := rt.Query(base)
		indexed := base
		indexed.Index = loaded
		indexedQuery, indexedErr := rt.Query(indexed)
		if (plainErr == nil) != (indexedErr == nil) {
			t.Fatalf("filter %+v: query errors plain=%v indexed=%v", base, plainErr, indexedErr)
		}
		if plainErr == nil && !reflect.DeepEqual(plainQuery, indexedQuery) {
			t.Fatalf("filter %+v: query results differ", base)
		}

		for _, mode := range []string{AggCount, AggSum, AggAvg, AggP95} {
			plain, err := rt.Aggregate(base, mode, "dur")
			if err != nil {
				t.Fatalf("Aggregate plain %s: %v", mode, err)
			}
			withIndex, err := rt.Aggregate(indexed, mode, "dur")
			if err != nil {
				t.Fatalf("Aggregate indexed %s: %v", mode, err)
			}
			if !reflect.DeepEqual(plain, withIndex) {
				t.Fatalf("filter %+v mode %s: aggregate differs\n plain %+v\nindexed %+v",
					base, mode, plain, withIndex)
			}
		}

		for _, groupBy := range []string{"level", "event", "kv:phase"} {
			plain, err := rt.AggregateGroups(base, AggCount, "dur", groupBy, 0)
			if err != nil {
				t.Fatalf("AggregateGroups plain %s: %v", groupBy, err)
			}
			withIndex, err := rt.AggregateGroups(indexed, AggCount, "dur", groupBy, 0)
			if err != nil {
				t.Fatalf("AggregateGroups indexed %s: %v", groupBy, err)
			}
			if !reflect.DeepEqual(plain, withIndex) {
				t.Fatalf("filter %+v group %s: aggregate groups differ\n plain %+v\nindexed %+v",
					base, groupBy, plain, withIndex)
			}
		}
	}
}

func TestRuntimeExportMatchesCore(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	f := tracekit.QueryFilter{Event: "agg.*"}
	var viaRuntime, viaCore bytes.Buffer
	rtStats, err := rt.Export(&viaRuntime, f, ExportOptions{Format: ExportJSONL})
	if err != nil {
		t.Fatalf("Runtime.Export: %v", err)
	}
	coreFilter := f
	coreFilter.Dir = rt.Dir()
	coreStats, err := tracekit.Export(&viaCore, coreFilter, tracekit.ExportOptions{Format: tracekit.ExportJSONL})
	if err != nil {
		t.Fatalf("tracekit.Export: %v", err)
	}
	if viaRuntime.String() != viaCore.String() {
		t.Fatalf("runtime/core export differ:\n%s\n%s", viaRuntime.String(), viaCore.String())
	}
	if rtStats.Written != coreStats.Written || rtStats.Matched != coreStats.Matched {
		t.Fatalf("stats runtime=%+v core=%+v", rtStats, coreStats)
	}

	var grouped bytes.Buffer
	if _, err := rt.Export(&grouped, f, ExportOptions{Format: ExportJSONArray}); err != nil {
		t.Fatalf("Runtime.Export array: %v", err)
	}
	if !strings.HasPrefix(grouped.String(), "[") || !strings.HasSuffix(grouped.String(), "]\n") {
		t.Fatalf("json-array shape = %q", grouped.String())
	}
}

func TestRuntimeExportFileAndIndexErrors(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	target := filepath.Join(t.TempDir(), "export.jsonl")
	stats, err := rt.ExportFile(target, tracekit.QueryFilter{Event: "agg.*"}, ExportOptions{})
	if err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	if stats.Written == 0 {
		t.Fatalf("ExportFile stats = %+v", stats)
	}
	if _, err := rt.ExportFile(target, tracekit.QueryFilter{}, ExportOptions{}); err == nil {
		t.Fatal("ExportFile overwrote without Overwrite")
	}

	if _, err := rt.LoadIndex(filepath.Join(dir, "missing.json")); err == nil ||
		!strings.Contains(err.Error(), "tracekitx: load index") {
		t.Fatalf("missing index error = %v", err)
	}

	// A single file passed as Dir is a common mistake; Export must explain it.
	if _, err := rt.Export(&bytes.Buffer{}, tracekit.QueryFilter{Dir: target}, ExportOptions{}); err == nil ||
		!strings.Contains(err.Error(), "use Files for a single segment") {
		t.Fatalf("file-as-dir error = %v", err)
	}
}
