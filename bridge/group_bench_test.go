package bridge

import (
	"path/filepath"
	"testing"

	"medivhc/tracekit/bench/workload"
)

// groupBenchStore seeds a SQLite database from the shared deterministic
// workload so group counts run against a realistic row count.
func groupBenchStore(b *testing.B) *Store {
	b.Helper()
	spec, err := workload.WriteNDJSON(filepath.Join(b.TempDir(), "corpus"),
		workload.DefaultEvents, workload.DefaultSegmentBytes)
	if err != nil {
		b.Fatalf("WriteNDJSON: %v", err)
	}
	store, err := Open(filepath.Join(b.TempDir(), "group.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	if _, err := store.SyncDir(spec.Dir, SyncOptions{}); err != nil {
		b.Fatalf("SyncDir: %v", err)
	}
	b.Cleanup(func() { store.Close() })
	return store
}

// BenchmarkGroupCounts measures one full grouping pass per dimension. The id
// and level/event dimensions are answered by SQLite GROUP BY over the indexed
// columns; kv:KEY additionally decodes the stored compact kv object per row, so
// it is the expected slowest case.
func BenchmarkGroupCounts(b *testing.B) {
	store := groupBenchStore(b)
	for _, dim := range []string{"level", "event", "span", "trace", "parent", "kv:queue"} {
		dim := dim
		b.Run(dim, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var rows int
			for i := 0; i < b.N; i++ {
				counts, err := store.GroupCounts(dim)
				if err != nil {
					b.Fatalf("GroupCounts(%q): %v", dim, err)
				}
				if len(counts) == 0 {
					b.Fatalf("GroupCounts(%q) returned no groups", dim)
				}
				rows = len(counts)
			}
			b.ReportMetric(float64(rows), "groups")
		})
	}
}

// TestGroupCountsBenchWorkloadMatchesStats keeps the benchmark fixture honest:
// grouping the benchmark corpus by level and event must agree with the
// pre-aggregated Stats maps, so the benchmark cannot measure a broken path.
func TestGroupCountsBenchWorkloadMatchesStats(t *testing.T) {
	store := groupBenchStore(&testing.B{})
	st, err := store.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	for dim, want := range map[string]map[string]int64{
		"level": st.Levels,
		"event": st.EventsByName,
	} {
		got, err := store.GroupCounts(dim)
		if err != nil {
			t.Fatalf("GroupCounts(%q): %v", dim, err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: GroupCounts has %d groups, Stats has %d", dim, len(got), len(want))
		}
		for key, n := range want {
			if got[key] != n {
				t.Fatalf("%s group %q: GroupCounts %d, Stats %d", dim, key, got[key], n)
			}
		}
	}
}
