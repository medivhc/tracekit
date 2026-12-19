package bridge

import (
	"fmt"
	"path/filepath"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bench/workload"
)

func fixedCorpus(b *testing.B) workload.Spec {
	b.Helper()
	spec, err := workload.WriteNDJSON(filepath.Join(b.TempDir(), "corpus"), workload.DefaultEvents, workload.DefaultSegmentBytes)
	if err != nil {
		b.Fatalf("WriteNDJSON: %v", err)
	}
	return spec
}

// BenchmarkIngestFixedWorkload measures a cold SQLite ingest of the same
// deterministic corpus used by the NDJSON query benchmarks.
func BenchmarkIngestFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	tmp := b.TempDir()
	b.SetBytes(spec.Bytes)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		store, err := Open(filepath.Join(tmp, fmt.Sprintf("ingest-%d.db", i)))
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		results, err := store.SyncDir(spec.Dir, SyncOptions{})
		b.StopTimer()
		store.Close()
		if err != nil {
			b.Fatalf("SyncDir: %v", err)
		}
		inserted := int64(0)
		for _, res := range results {
			inserted += res.Inserted
		}
		if inserted != int64(spec.Events) {
			b.Fatalf("inserted = %d, want %d", inserted, spec.Events)
		}
		b.StartTimer()
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

func seededStore(b *testing.B, spec workload.Spec) *Store {
	b.Helper()
	store, err := Open(filepath.Join(b.TempDir(), "query.db"))
	if err != nil {
		b.Fatal(err)
	}
	results, err := store.SyncDir(spec.Dir, SyncOptions{})
	if err != nil {
		b.Fatalf("SyncDir: %v", err)
	}
	inserted := int64(0)
	for _, res := range results {
		inserted += res.Inserted
	}
	if inserted != int64(spec.Events) {
		b.Fatalf("inserted = %d, want %d", inserted, spec.Events)
	}
	b.Cleanup(func() { store.Close() })
	return store
}

func requireBridgeStats(b *testing.B, n int, stats tracekit.ScanStats, wantLines, wantMatched int) {
	b.Helper()
	if n != wantMatched || stats.Lines != int64(wantLines) ||
		stats.Matched != int64(wantMatched) || stats.Files != 0 ||
		stats.IndexSkipped != 0 || stats.BadLines != 0 || stats.Skipped != 0 {
		b.Fatalf("matched=%d stats=%+v, want lines=%d matched=%d", n, stats, wantLines, wantMatched)
	}
}

// BenchmarkBridgeQueryFixedWorkload reads the whole corpus back through the
// SQLite and JSON decode path.
func BenchmarkBridgeQueryFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(tracekit.QueryFilter{}, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != spec.Events {
			b.Fatalf("matched = %d, want %d", n, spec.Events)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryWithStatsFixedWorkload measures the T-49 stats-aware
// entry point directly, including per-candidate lines/matched accounting and
// the returned ScanStats value on the same fixed corpus as Query.
func BenchmarkBridgeQueryWithStatsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, stats, err := store.QueryWithStats(tracekit.QueryFilter{}, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != spec.Events || stats.Lines != int64(spec.Events) ||
			stats.Matched != int64(spec.Events) || stats.Files != 0 ||
			stats.IndexSkipped != 0 || stats.BadLines != 0 || stats.Skipped != 0 {
			b.Fatalf("matched=%d stats=%+v, want lines=matched=%d", n, stats, spec.Events)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryFilteredFixedWorkload exercises the indexed level
// pre-filter plus the shared MatchEvent path.
func BenchmarkBridgeQueryFilteredFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	warn := tracekit.LevelWarn
	f := tracekit.QueryFilter{MinLevel: &warn, Event: "http.request"}
	want := 0
	for i := 0; i < spec.Events; i++ {
		s := workload.At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryFilteredWithStatsFixedWorkload is the stats-aware
// counterpart of the indexed level + exact event filtered path.
func BenchmarkBridgeQueryFilteredWithStatsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	warn := tracekit.LevelWarn
	f := tracekit.QueryFilter{MinLevel: &warn, Event: "http.request"}
	want := 0
	for i := 0; i < spec.Events; i++ {
		s := workload.At(i)
		if s.Level >= warn && s.Event == "http.request" {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, stats, err := store.QueryWithStats(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		requireBridgeStats(b, n, stats, want, want)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryExactEventFixedWorkload measures an exact event name,
// which is pushed into the indexed event column instead of decoding every row
// that passes the level filter.
func BenchmarkBridgeQueryExactEventFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Event: "http.request"}
	want := 0
	for i := 0; i < spec.Events; i++ {
		if workload.At(i).Event == "http.request" {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryExactEventWithStatsFixedWorkload is the stats-aware
// counterpart of exact-event pushdown.
func BenchmarkBridgeQueryExactEventWithStatsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Event: "http.request"}
	want := 0
	for i := 0; i < spec.Events; i++ {
		if workload.At(i).Event == "http.request" {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, stats, err := store.QueryWithStats(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		requireBridgeStats(b, n, stats, want, want)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryLevelsFixedWorkload measures an exact Levels set, which
// is pushed into the indexed level column before JSON decoding.
func BenchmarkBridgeQueryLevelsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Levels: []tracekit.Level{tracekit.LevelWarn, tracekit.LevelError}}
	want := 0
	for i := 0; i < spec.Events; i++ {
		level := workload.At(i).Level
		if level == tracekit.LevelWarn || level == tracekit.LevelError {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != want {
			b.Fatalf("matched = %d, want %d", n, want)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryLevelsWithStatsFixedWorkload is the stats-aware
// counterpart of exact-level-set pushdown.
func BenchmarkBridgeQueryLevelsWithStatsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Levels: []tracekit.Level{tracekit.LevelWarn, tracekit.LevelError}}
	want := 0
	for i := 0; i < spec.Events; i++ {
		level := workload.At(i).Level
		if level == tracekit.LevelWarn || level == tracekit.LevelError {
			want++
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, stats, err := store.QueryWithStats(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		requireBridgeStats(b, n, stats, want, want)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N*spec.Events)/b.Elapsed().Seconds(), "events/s")
}

// BenchmarkBridgeQueryLimit100FixedWorkload measures the early-exit path on
// the indexed store.
func BenchmarkBridgeQueryLimit100FixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Limit: 100}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != 100 {
			b.Fatalf("matched = %d, want 100", n)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
}

// BenchmarkBridgeQueryLimit100WithStatsFixedWorkload is the stats-aware
// counterpart of the early-exit limit path.
func BenchmarkBridgeQueryLimit100WithStatsFixedWorkload(b *testing.B) {
	spec := fixedCorpus(b)
	store := seededStore(b, spec)
	f := tracekit.QueryFilter{Limit: 100}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, stats, err := store.QueryWithStats(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		requireBridgeStats(b, n, stats, 100, 100)
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
}
