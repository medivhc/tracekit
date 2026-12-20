package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"medivhc/tracekit"
)

// The prune benchmark corpus is 4 sources x 5000 events (20000 rows), and the
// cutoff deletes the oldest half. The correctness pin and both benchmarks use
// the same workload, so a reported number always describes "delete half of
// 20000 events" and never an accidental no-op.
const (
	pruneBenchSources    = 4
	pruneBenchEventsEach = 5000
	pruneBenchCutoffDiv  = 2
)

func pruneBenchTotal() int64 { return pruneBenchSources * pruneBenchEventsEach }

func pruneBenchCutoff() int64 { return pruneBenchTotal()/pruneBenchCutoffDiv + 1 }

// pruneBenchSeed creates the corpus directly through the schema, which keeps
// benchmark setup out of the measured path while still producing exactly the
// rows a real sync would insert (same columns, same ts distribution).
func pruneBenchSeed(tb testing.TB) *Store {
	tb.Helper()
	dir := tb.TempDir()
	store, err := Open(filepath.Join(dir, "bench.db"))
	if err != nil {
		tb.Fatalf("Open: %v", err)
	}
	tb.Cleanup(func() { store.Close() })
	if err := pruneBenchFill(store, 0, pruneBenchTotal()); err != nil {
		tb.Fatalf("seed: %v", err)
	}
	var got int64
	if _, err := store.Query(tracekit.QueryFilter{}, func(Row) error {
		got++
		return nil
	}); err != nil {
		tb.Fatalf("Query: %v", err)
	}
	if got != pruneBenchTotal() {
		tb.Fatalf("seeded %d events, want %d", got, pruneBenchTotal())
	}
	return store
}

// pruneBenchFill inserts events 1..upto. Seeding uses the full range; a refill
// uses the deleted half. gen distinguishes refills so the
// UNIQUE(source, line_offset) constraint stays satisfied while every row keeps
// its original ts_ns.
func pruneBenchFill(store *Store, gen int, upto int64) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO events
		(ts_ns, level, level_name, trace, span, parent, event, kv, raw,
		 source, line_offset, line_no, ingested_ns)
		VALUES (?, 2, 'info', '0x1', ?, '0', 'bench.event', ?, ?, ?, ?, ?, 0)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i := int64(0); i < upto; i++ {
		ts := i + 1
		source := fmt.Sprintf("bench-%02d.ndjson", ts/pruneBenchEventsEach)
		offset := gen*100000 + int(ts)
		raw := fmt.Sprintf(
			`{"v":1,"ts":"2026-12-20T00:00:00Z","ts_ns":%d,"level":"info","trace":"0x1","span":"0x%x","parent":"0","event":"bench.event","kv":{"dur":%d}}`,
			ts, ts, ts)
		if _, err := stmt.Exec(ts, fmt.Sprintf("0x%x", ts), `{"dur":`+fmt.Sprint(ts)+`}`,
			raw, source, offset, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TestPruneBenchWorkloadDeletesHalf pins the corpus so the benchmark numbers
// cannot drift into measuring a no-op.
func TestPruneBenchWorkloadDeletesHalf(t *testing.T) {
	store := pruneBenchSeed(t)
	res, err := store.Prune(PruneOptions{BeforeNS: pruneBenchCutoff(), DryRun: true})
	if err != nil {
		t.Fatalf("Prune dry run: %v", err)
	}
	if res.EventsBefore != pruneBenchTotal() {
		t.Fatalf("events_before = %d, want %d", res.EventsBefore, pruneBenchTotal())
	}
	if want := pruneBenchCutoff() - 1; res.EventsDeleted != want {
		t.Fatalf("events_deleted = %d, want %d", res.EventsDeleted, want)
	}
	if res.EventsAfter != pruneBenchTotal()-res.EventsDeleted {
		t.Fatalf("events_after = %d", res.EventsAfter)
	}
}

// pruneBenchSeedWithIngestState adds the four ingest_state rows a real sync
// would have left behind, so the T-65 dry-run source projection measures the
// same shape a production database has. Event rows alone leave ingest_state
// empty and would make the projection a no-op.
func pruneBenchSeedWithIngestState(tb testing.TB) *Store {
	tb.Helper()
	store := pruneBenchSeed(tb)
	tx, err := store.db.Begin()
	if err != nil {
		tb.Fatalf("begin ingest_state seed: %v", err)
	}
	defer tx.Rollback()
	for i := 0; i < pruneBenchSources; i++ {
		source := fmt.Sprintf("bench-%02d.ndjson", i)
		if _, err := tx.Exec(`INSERT INTO ingest_state
			(source, offset, size, line_no, updated_ns)
			VALUES (?, 0, 0, ?, 0)`, source, pruneBenchEventsEach); err != nil {
			tb.Fatalf("seed ingest_state %s: %v", source, err)
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatalf("commit ingest_state seed: %v", err)
	}
	return store
}

// TestPruneBenchWorkloadDropEmptyProjectsTwoSources pins the source
// projection for the benchmark corpus: deleting the oldest half empties
// bench-00 and bench-01 exactly.
func TestPruneBenchWorkloadDropEmptyProjectsTwoSources(t *testing.T) {
	store := pruneBenchSeedWithIngestState(t)
	res, err := store.Prune(PruneOptions{
		BeforeNS: pruneBenchCutoff(), DropEmptySources: true, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Prune dry run: %v", err)
	}
	if res.SourcesBefore != pruneBenchSources {
		t.Fatalf("sources_before = %d, want %d", res.SourcesBefore, pruneBenchSources)
	}
	if res.EventsDeleted != pruneBenchCutoff()-1 {
		t.Fatalf("events_deleted = %d, want %d", res.EventsDeleted, pruneBenchCutoff()-1)
	}
	if res.SourcesDeleted != 2 || res.SourcesAfter != pruneBenchSources-2 {
		t.Fatalf("sources_deleted/after = %d/%d, want 2/%d",
			res.SourcesDeleted, res.SourcesAfter, pruneBenchSources-2)
	}
}

// pruneBenchQuiesce flushes the seed WAL and disables autocheckpoint so a
// checkpoint inside the measured delete cannot dominate the sample. Both are
// setup concerns; a real deployment keeps SQLite's defaults.
func pruneBenchQuiesce(store *Store) error {
	if _, err := store.db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		return err
	}
	_, err := store.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// BenchmarkPruneDryRun measures retention planning: count only, no writes.
func BenchmarkPruneDryRun(b *testing.B) {
	store := pruneBenchSeed(b)
	cutoff := pruneBenchCutoff()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := store.Prune(PruneOptions{BeforeNS: cutoff, DryRun: true})
		if err != nil {
			b.Fatalf("Prune: %v", err)
		}
		if want := cutoff - 1; res.EventsDeleted != want {
			b.Fatalf("deleted %d, want %d", res.EventsDeleted, want)
		}
	}
}

// BenchmarkPruneDryRunDropEmpty adds the T-65 source projection to the dry
// run: the correlated NOT EXISTS must count the two sources emptied by this
// pass without touching the database.
func BenchmarkPruneDryRunDropEmpty(b *testing.B) {
	store := pruneBenchSeedWithIngestState(b)
	cutoff := pruneBenchCutoff()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := store.Prune(PruneOptions{
			BeforeNS: cutoff, DropEmptySources: true, DryRun: true,
		})
		if err != nil {
			b.Fatalf("Prune: %v", err)
		}
		if want := cutoff - 1; res.EventsDeleted != want {
			b.Fatalf("deleted %d, want %d", res.EventsDeleted, want)
		}
		if res.SourcesDeleted != 2 || res.SourcesAfter != pruneBenchSources-2 {
			b.Fatalf("sources_deleted/after = %d/%d, want 2/%d",
				res.SourcesDeleted, res.SourcesAfter, pruneBenchSources-2)
		}
	}
}

// pruneBenchOnce seeds a throwaway database, prunes the oldest half with the
// timer running, and removes the directory again. Seeding and the WAL
// checkpoint stay outside the measured window: reusing one database made ns/op
// grow with the WAL between iterations, which measured SQLite page
// accumulation rather than the prune transaction.
func pruneBenchOnce(b *testing.B, vacuum bool) {
	b.Helper()
	cutoff := pruneBenchCutoff()
	dir, err := os.MkdirTemp("", "prune-bench-")
	if err != nil {
		b.Fatalf("mkdtemp: %v", err)
	}
	// Remove the directory on every exit path, including b.Fatalf, so a failed
	// sample cannot fill /tmp and turn the next run into a disk I/O error.
	defer os.RemoveAll(dir)

	b.StopTimer()
	store, err := Open(filepath.Join(dir, "bench.db"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	if err := pruneBenchFill(store, 0, pruneBenchTotal()); err != nil {
		store.Close()
		b.Fatalf("seed: %v", err)
	}
	if err := pruneBenchQuiesce(store); err != nil {
		store.Close()
		b.Fatalf("quiesce: %v", err)
	}
	b.StartTimer()

	res, err := store.Prune(PruneOptions{BeforeNS: cutoff, Vacuum: vacuum})
	if err != nil {
		store.Close()
		b.Fatalf("Prune: %v", err)
	}
	if want := cutoff - 1; res.EventsDeleted != want {
		store.Close()
		b.Fatalf("deleted %d, want %d", res.EventsDeleted, want)
	}
	if res.Vacuumed != vacuum {
		store.Close()
		b.Fatalf("vacuumed = %v, want %v", res.Vacuumed, vacuum)
	}

	b.StopTimer()
	if err := store.Close(); err != nil {
		b.Fatalf("Close: %v", err)
	}
}

// BenchmarkPruneDelete measures the destructive path without VACUUM.
func BenchmarkPruneDelete(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		pruneBenchOnce(b, false)
	}
}

// BenchmarkPruneDeleteVacuum adds the VACUUM step so the cost of returning
// freed pages to the filesystem is visible separately.
func BenchmarkPruneDeleteVacuum(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		pruneBenchOnce(b, true)
	}
}
