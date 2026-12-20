package bridge

import (
	"path/filepath"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bench/workload"
)

// aggBenchStore seeds a SQLite database from the shared deterministic workload
// so aggregate passes run against a realistic row count.
func aggBenchStore(b *testing.B) *Store {
	b.Helper()
	spec, err := workload.WriteNDJSON(filepath.Join(b.TempDir(), "corpus"),
		workload.DefaultEvents, workload.DefaultSegmentBytes)
	if err != nil {
		b.Fatalf("WriteNDJSON: %v", err)
	}
	store, err := Open(filepath.Join(b.TempDir(), "agg.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	if _, err := store.SyncDir(spec.Dir, SyncOptions{}); err != nil {
		b.Fatalf("SyncDir: %v", err)
	}
	b.Cleanup(func() { store.Close() })
	return store
}

// BenchmarkBridgeAggregate measures one aggregate pass over the fixed workload.
// Every mode decodes the stored raw line per row, so the numbers include the
// decode cost the bridge pays instead of scanning segment files.
func BenchmarkBridgeAggregate(b *testing.B) {
	store := aggBenchStore(b)
	cases := []struct {
		mode  string
		field string
	}{
		{"count", ""},
		{"sum", "dur"},
		{"avg", "dur"},
		{"p95", "dur"},
	}
	for _, tc := range cases {
		tc := tc
		b.Run(tc.mode, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var events int64
			for i := 0; i < b.N; i++ {
				row, _, err := store.Aggregate(tracekit.QueryFilter{}, tc.mode, tc.field)
				if err != nil {
					b.Fatalf("Aggregate(%q): %v", tc.mode, err)
				}
				if row.Events == 0 {
					b.Fatalf("Aggregate(%q) selected no events", tc.mode)
				}
				events = row.Events
			}
			b.ReportMetric(float64(events), "events")
		})
	}
}

// BenchmarkBridgeAggregateGroups measures one grouped pass per dimension.
// level/event/trace/span/parent group keys are cheap column/id renderings while
// kv:KEY additionally renders the decoded value, so it is the expected slowest
// case.
func BenchmarkBridgeAggregateGroups(b *testing.B) {
	store := aggBenchStore(b)
	for _, dim := range []string{"level", "event", "trace", "span", "parent", "kv:queue"} {
		dim := dim
		b.Run(dim, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var groups int
			for i := 0; i < b.N; i++ {
				rows, _, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", dim, 0)
				if err != nil {
					b.Fatalf("AggregateGroups(%q): %v", dim, err)
				}
				if len(rows) == 0 {
					b.Fatalf("AggregateGroups(%q) returned no groups", dim)
				}
				groups = len(rows)
			}
			b.ReportMetric(float64(groups), "groups")
		})
	}
}

// TestBridgeAggregateBenchWorkloadMatchesQuery keeps the benchmark honest: the
// ungrouped count over the corpus must equal the number of rows the row path
// delivers, and the grouped event totals must sum to that same count.
func TestBridgeAggregateBenchWorkloadMatchesQuery(t *testing.T) {
	store := aggBenchStore(&testing.B{})
	row, stats, err := store.Aggregate(tracekit.QueryFilter{}, "count", "")
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if row.Events != stats.Matched || row.Events != stats.Lines {
		t.Fatalf("count row = %+v stats = %+v", row, stats)
	}
	groups, gstats, err := store.AggregateGroups(tracekit.QueryFilter{}, "count", "", "event", 0)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	var total int64
	for _, g := range groups {
		total += g.Events
	}
	if total != row.Events || gstats.Matched != stats.Matched {
		t.Fatalf("grouped total %d != ungrouped %d (stats %+v vs %+v)", total, row.Events, gstats, stats)
	}
}
