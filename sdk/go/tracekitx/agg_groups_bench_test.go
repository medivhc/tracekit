package tracekitx

import (
	"sort"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bench/workload"
)

// aggGroupsCorpus materializes the shared fixed workload once per test and
// returns a memory-only runtime. Like sdkQueryCorpus it passes the corpus
// directory explicitly so Init's trace.start event never enters the results.
func aggGroupsCorpus(t *testing.T) (workload.Spec, *Runtime) {
	t.Helper()
	spec, err := workload.WriteNDJSON(t.TempDir(), workload.DefaultEvents, workload.DefaultSegmentBytes)
	if err != nil {
		t.Fatalf("write workload: %v", err)
	}
	rt, err := Init(Config{Service: "agg-groups-bench"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	return spec, rt
}

// TestAggregateGroupsFixedWorkloadOracle pins the group-by results used by the
// benchmarks against an independent tally of bench/workload.At, so a broken
// accumulator cannot silently make a benchmark look fast. The oracle shares no
// code with AggregateGroups: it walks the generator directly.
func TestAggregateGroupsFixedWorkloadOracle(t *testing.T) {
	spec, rt := aggGroupsCorpus(t)

	wantLevel := make(map[string]int64)
	wantEvent := make(map[string]int64)
	wantQueue := make(map[string]int64)
	var total int64
	for i := 0; i < workload.DefaultEvents; i++ {
		s := workload.At(i)
		wantLevel[s.Level.String()]++
		wantEvent[s.Event]++
		if s.Event == "queue.drop" {
			wantQueue[s.Queue]++
		}
		total++
	}
	if total != int64(workload.DefaultEvents) {
		t.Fatalf("oracle total = %d, want %d", total, workload.DefaultEvents)
	}

	rowsByLevel, err := rt.AggregateGroups(
		tracekit.QueryFilter{Dir: spec.Dir}, AggCount, "", "level", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(level): %v", err)
	}
	if len(rowsByLevel) != len(wantLevel) {
		t.Fatalf("level rows = %d, want %d: %+v", len(rowsByLevel), len(wantLevel), rowsByLevel)
	}
	var levelEvents int64
	for _, row := range rowsByLevel {
		if row.GroupBy != "level" || row.Agg != AggCount {
			t.Fatalf("level row shape = %+v", row)
		}
		if want := wantLevel[row.Group]; row.Events != want {
			t.Fatalf("level %q events = %d, want %d", row.Group, row.Events, want)
		}
		if row.Samples != row.Events || row.Skipped != 0 || row.Value != float64(row.Events) {
			t.Fatalf("count row %q counters = %+v", row.Group, row)
		}
		levelEvents += row.Events
	}
	if levelEvents != total {
		t.Fatalf("level rows sum to %d events, want %d", levelEvents, total)
	}
	// Rows must be sorted by value descending, then group ascending.
	if !sort.SliceIsSorted(rowsByLevel, func(i, j int) bool {
		if rowsByLevel[i].Value != rowsByLevel[j].Value {
			return rowsByLevel[i].Value > rowsByLevel[j].Value
		}
		return rowsByLevel[i].Group < rowsByLevel[j].Group
	}) {
		t.Fatalf("level rows not sorted: %+v", rowsByLevel)
	}

	rowsByEvent, err := rt.AggregateGroups(
		tracekit.QueryFilter{Dir: spec.Dir}, AggCount, "", "event", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(event): %v", err)
	}
	if len(rowsByEvent) != len(wantEvent) {
		t.Fatalf("event rows = %d, want %d: %+v", len(rowsByEvent), len(wantEvent), rowsByEvent)
	}
	for _, row := range rowsByEvent {
		if want := wantEvent[row.Group]; row.Events != want {
			t.Fatalf("event %q events = %d, want %d", row.Group, row.Events, want)
		}
	}

	// kv:queue only exists on queue.drop, so the two queue values must add up
	// to that family's event count and nothing else may be grouped in.
	rowsByQueue, err := rt.AggregateGroups(
		tracekit.QueryFilter{Dir: spec.Dir, Event: "queue.drop"},
		AggCount, "", "kv:queue", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(kv:queue): %v", err)
	}
	if len(rowsByQueue) != len(wantQueue) {
		t.Fatalf("queue rows = %d, want %d: %+v", len(rowsByQueue), len(wantQueue), rowsByQueue)
	}
	for _, row := range rowsByQueue {
		if want := wantQueue[row.Group]; row.Events != want {
			t.Fatalf("queue %q events = %d, want %d", row.Group, row.Events, want)
		}
	}

	// Percentile grouping must keep every numeric dur sample: queue.drop always
	// carries dur, so samples per group equal events and none are skipped.
	rowsP95, err := rt.AggregateGroups(
		tracekit.QueryFilter{Dir: spec.Dir, Event: "queue.drop"}, AggP95, "dur", "kv:queue", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(p95): %v", err)
	}
	var p95Samples int64
	for _, row := range rowsP95 {
		if row.Skipped != 0 || row.Samples != row.Events {
			t.Fatalf("p95 row %+v lost dur samples", row)
		}
		if row.Value < 0 {
			t.Fatalf("p95 row %+v has negative value", row)
		}
		p95Samples += row.Samples
	}
	if want := wantQueue["inbound"] + wantQueue["outbound"]; p95Samples != want {
		t.Fatalf("p95 samples = %d, want %d", p95Samples, want)
	}

	// top must be a prefix of the full ordering, not a re-sorted subset.
	top, err := rt.AggregateGroups(
		tracekit.QueryFilter{Dir: spec.Dir}, AggCount, "", "level", 2)
	if err != nil {
		t.Fatalf("AggregateGroups(top=2): %v", err)
	}
	if len(top) != 2 || top[0].Group != rowsByLevel[0].Group || top[1].Group != rowsByLevel[1].Group {
		t.Fatalf("top rows = %+v, want prefix of %+v", top, rowsByLevel)
	}
}

// aggGroupsBenchmark runs one AggregateGroups call per operation and verifies
// the row count so a regression that drops groups cannot masquerade as a speedup.
func aggGroupsBenchmark(b *testing.B, filter QueryFilter, mode, field, groupBy string, want int) {
	spec, rt := sdkQueryCorpus(b, workload.DefaultSegmentBytes)
	filter.Dir = spec.Dir
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := rt.AggregateGroups(filter, mode, field, groupBy, 0)
		if err != nil {
			b.Fatal(err)
		}
		if len(rows) != want {
			b.Fatalf("groups = %d, want %d", len(rows), want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "scans/s")
}

// BenchmarkSDKAggregateGroupsCountLevelFixedWorkload groups all 20k events by
// level: four groups over the whole corpus, the cheapest grouping shape.
func BenchmarkSDKAggregateGroupsCountLevelFixedWorkload(b *testing.B) {
	aggGroupsBenchmark(b, QueryFilter{}, AggCount, "", "level", 4)
}

// BenchmarkSDKAggregateGroupsP95DurLevelFixedWorkload keeps one duration sample
// slice per level, so it adds percentile bookkeeping to the same scan.
func BenchmarkSDKAggregateGroupsP95DurLevelFixedWorkload(b *testing.B) {
	aggGroupsBenchmark(b, QueryFilter{}, AggP95, "dur", "level", 4)
}

// BenchmarkSDKAggregateGroupsKVPathFixedWorkload groups the 12k HTTP subset by
// kv:path. The generator reuses 1000 path suffixes but only 60% of indices are
// HTTP, so each 1000-block contributes 600 distinct paths; it stresses map
// growth and key formatting rather than the scan itself.
func BenchmarkSDKAggregateGroupsKVPathFixedWorkload(b *testing.B) {
	want := distinctHTTPPaths(workload.DefaultEvents)
	aggGroupsBenchmark(b, QueryFilter{Event: "http.request"}, AggCount, "", "kv:path", want)
}

// distinctHTTPPaths counts distinct kv:path values in the first n samples, so
// the benchmark expectation follows bench/workload instead of a magic number.
func distinctHTTPPaths(n int) int {
	seen := make(map[string]struct{}, n)
	for i := 0; i < n; i++ {
		s := workload.At(i)
		if s.Event == "http.request" {
			seen[s.Path] = struct{}{}
		}
	}
	return len(seen)
}
