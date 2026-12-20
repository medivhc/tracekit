package bridge

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"medivhc/tracekit"
)

// pruneFixture ingests three events spread over two source segments so prune
// can be checked per time bound, per source, and across both.
//
//	s1: ts 1000 (old), 2000 (mid)
//	s2: ts 3000 (new)
func pruneFixture(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	s1 := filepath.Join(dir, "seg-1.ndjson")
	s2 := filepath.Join(dir, "seg-2.ndjson")
	writePruneSegment(t, s1, pruneLine(1000, "a.old"), pruneLine(2000, "a.mid"))
	writePruneSegment(t, s2, pruneLine(3000, "a.new"))

	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	for _, seg := range []string{s1, s2} {
		res, err := store.Sync(seg, SyncOptions{})
		if err != nil {
			t.Fatalf("Sync(%s): %v", seg, err)
		}
		if res.Inserted != 2 && res.Inserted != 1 {
			t.Fatalf("Sync(%s) inserted = %d", seg, res.Inserted)
		}
	}
	return store
}

func pruneLine(tsNS int64, event string) string {
	return `{"v":1,"ts":"2026-12-20T00:00:00Z","ts_ns":` + itoa(tsNS) +
		`,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"` +
		event + `","kv":{"dur":1}}`
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func writePruneSegment(t *testing.T, path string, lines ...string) {
	t.Helper()
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// eventNames reads the database through the query path so a prune assertion
// checks observable rows, not just counters.
func eventNames(t *testing.T, store *Store) []string {
	t.Helper()
	var names []string
	if _, err := store.Query(tracekit.QueryFilter{}, func(row Row) error {
		names = append(names, row.Event.Name)
		return nil
	}); err != nil {
		t.Fatalf("Query: %v", err)
	}
	return names
}

func TestPruneBeforeBoundIsStrict(t *testing.T) {
	store := pruneFixture(t)
	res, err := store.Prune(PruneOptions{BeforeNS: 2000})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.EventsDeleted != 1 || res.EventsBefore != 3 || res.EventsAfter != 2 {
		t.Fatalf("counters = %+v, want deleted=1 before=3 after=2", res)
	}
	// ts_ns == 2000 must survive: the bound is strict, matching `--since`
	// being inclusive on the other end.
	if got, want := eventNames(t, store), []string{"a.mid", "a.new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("remaining events = %v, want %v", got, want)
	}
}

func TestPruneDryRunChangesNothing(t *testing.T) {
	store := pruneFixture(t)
	dry, err := store.Prune(PruneOptions{BeforeNS: 3000, DryRun: true})
	if err != nil {
		t.Fatalf("Prune dry run: %v", err)
	}
	if !dry.DryRun || dry.EventsDeleted != 2 {
		t.Fatalf("dry run = %+v, want dry_run=true deleted=2", dry)
	}
	if got := eventNames(t, store); len(got) != 3 {
		t.Fatalf("dry run removed rows: %v", got)
	}

	real, err := store.Prune(PruneOptions{BeforeNS: 3000})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	// A dry run and a real run over the same state must agree on every count.
	if real.EventsDeleted != dry.EventsDeleted || real.EventsBefore != dry.EventsBefore ||
		real.EventsAfter != dry.EventsAfter || real.SourcesBefore != dry.SourcesBefore {
		t.Fatalf("dry run %+v != real run %+v", dry, real)
	}
	if got, want := eventNames(t, store), []string{"a.new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("remaining events = %v, want %v", got, want)
	}
}

func TestPruneSourceFilterAndUnknownSource(t *testing.T) {
	store := pruneFixture(t)
	sources, err := store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(sources))
	}
	oldest := sources[0].Source

	// Restricting to one source deletes only that segment's rows, even though
	// the time bound would also match rows in the other source.
	res, err := store.Prune(PruneOptions{BeforeNS: 9999, Sources: []string{oldest}})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.EventsDeleted != 2 {
		t.Fatalf("deleted = %d, want 2 (only %s)", res.EventsDeleted, oldest)
	}
	if got, want := eventNames(t, store), []string{"a.new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("remaining events = %v, want %v", got, want)
	}

	if _, err := store.Prune(PruneOptions{Sources: []string{"/nope.ndjson"}}); err == nil {
		t.Fatal("Prune with an unknown source succeeded, want an error")
	}
	if _, err := store.Prune(PruneOptions{Sources: []string{"  "}}); err == nil {
		t.Fatal("Prune with a blank source succeeded, want an error")
	}
}

func TestPruneKeepsOffsetsSoResyncDoesNotResurrect(t *testing.T) {
	store := pruneFixture(t)
	before, err := store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if _, err := store.Prune(PruneOptions{BeforeNS: 2500}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	after, err := store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	// ingest_state must be untouched: pruning history is not "the file is
	// gone", so a later sync must not re-read from zero.
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("prune changed ingest_state:\nbefore=%+v\nafter=%+v", before, after)
	}
	for _, src := range before {
		res, err := store.Sync(src.Source, SyncOptions{})
		if err != nil {
			t.Fatalf("Sync(%s): %v", src.Source, err)
		}
		if res.Inserted != 0 {
			t.Fatalf("resync of %s re-inserted %d rows", src.Source, res.Inserted)
		}
	}
	if got, want := eventNames(t, store), []string{"a.new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("resync resurrected pruned rows: %v", got)
	}
}

func TestPruneDropEmptySourcesAndVacuum(t *testing.T) {
	store := pruneFixture(t)
	if _, err := store.Prune(PruneOptions{BeforeNS: 9999}); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if got := eventNames(t, store); len(got) != 0 {
		t.Fatalf("events remain: %v", got)
	}
	sources, err := store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("plain prune dropped ingest_state rows: %+v", sources)
	}

	res, err := store.Prune(PruneOptions{DropEmptySources: true, Vacuum: true})
	if err != nil {
		t.Fatalf("Prune drop-empty: %v", err)
	}
	if res.SourcesDeleted != 2 || res.SourcesAfter != 0 || !res.Vacuumed {
		t.Fatalf("counters = %+v, want 2 sources dropped and vacuumed", res)
	}
	sources, err = store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 0 {
		t.Fatalf("ingest_state still has %d rows", len(sources))
	}
	// A vacuumed, emptied database must still be queryable and re-syncable.
	if _, err := store.Sync(filepath.Join(t.TempDir(), "missing.ndjson"), SyncOptions{}); err == nil {
		t.Fatal("Sync of a missing file succeeded, want an error")
	}
}

func TestPruneDropEmptySourcesCombinedWithEventDelete(t *testing.T) {
	// T-65: a source emptied by the same pass must be counted in
	// SourcesDeleted/SourcesAfter, both for the dry-run prediction and the
	// real run. Before the fix both counted ingest_state rows that were
	// already empty before the event delete, so the dry run under-predicted
	// and the real run deleted more than it reported.
	t.Run("time bound empties one source", func(t *testing.T) {
		store := pruneFixture(t)
		opts := PruneOptions{BeforeNS: 3000, DropEmptySources: true}
		dryOpts := opts
		dryOpts.DryRun = true
		dry, err := store.Prune(dryOpts)
		if err != nil {
			t.Fatalf("Prune dry run: %v", err)
		}
		if dry.EventsDeleted != 2 || dry.SourcesDeleted != 1 ||
			dry.EventsBefore != 3 || dry.EventsAfter != 1 ||
			dry.SourcesBefore != 2 || dry.SourcesAfter != 1 {
			t.Fatalf("dry counters = %+v, want events 2/3/1 sources 1/2/1", dry)
		}
		if got := eventNames(t, store); len(got) != 3 {
			t.Fatalf("dry run changed events: %v", got)
		}
		if sources, err := store.Sources(); err != nil || len(sources) != 2 {
			t.Fatalf("dry run changed ingest_state: sources=%v err=%v", sources, err)
		}

		real, err := store.Prune(opts)
		if err != nil {
			t.Fatalf("Prune: %v", err)
		}
		if real.DryRun || real.EventsDeleted != dry.EventsDeleted ||
			real.SourcesDeleted != dry.SourcesDeleted ||
			real.EventsBefore != dry.EventsBefore || real.EventsAfter != dry.EventsAfter ||
			real.SourcesBefore != dry.SourcesBefore || real.SourcesAfter != dry.SourcesAfter {
			t.Fatalf("real run %+v != dry run %+v", real, dry)
		}
		if got, want := eventNames(t, store), []string{"a.new"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("remaining events = %v, want %v", got, want)
		}
		sources, err := store.Sources()
		if err != nil {
			t.Fatalf("Sources: %v", err)
		}
		if len(sources) != 1 {
			t.Fatalf("sources after prune = %+v, want only seg-2", sources)
		}
	})

	t.Run("time bound empties all sources", func(t *testing.T) {
		store := pruneFixture(t)
		dry, err := store.Prune(PruneOptions{BeforeNS: 9999, DropEmptySources: true, DryRun: true})
		if err != nil {
			t.Fatalf("Prune dry run: %v", err)
		}
		if dry.EventsDeleted != 3 || dry.SourcesDeleted != 2 || dry.SourcesAfter != 0 {
			t.Fatalf("dry counters = %+v, want 3 events and 2 sources deleted", dry)
		}
		real, err := store.Prune(PruneOptions{BeforeNS: 9999, DropEmptySources: true})
		if err != nil {
			t.Fatalf("Prune: %v", err)
		}
		if real.SourcesDeleted != 2 || real.SourcesAfter != 0 {
			t.Fatalf("real counters = %+v, want 2 sources deleted", real)
		}
		if sources, err := store.Sources(); err != nil || len(sources) != 0 {
			t.Fatalf("sources after prune = %v (err=%v), want none", sources, err)
		}
	})

	t.Run("source filter empties named source", func(t *testing.T) {
		store := pruneFixture(t)
		sources, err := store.Sources()
		if err != nil {
			t.Fatalf("Sources: %v", err)
		}
		oldest := sources[0].Source
		opts := PruneOptions{Sources: []string{oldest}, DropEmptySources: true}
		dryOpts := opts
		dryOpts.DryRun = true
		dry, err := store.Prune(dryOpts)
		if err != nil {
			t.Fatalf("Prune dry run: %v", err)
		}
		if dry.EventsDeleted != 2 || dry.SourcesDeleted != 1 ||
			dry.SourcesBefore != 2 || dry.SourcesAfter != 1 {
			t.Fatalf("dry counters = %+v, want source %s emptied", dry, oldest)
		}
		real, err := store.Prune(opts)
		if err != nil {
			t.Fatalf("Prune: %v", err)
		}
		if real.SourcesDeleted != dry.SourcesDeleted || real.SourcesAfter != dry.SourcesAfter {
			t.Fatalf("real run %+v != dry run %+v", real, dry)
		}
		sources, err = store.Sources()
		if err != nil {
			t.Fatalf("Sources: %v", err)
		}
		if len(sources) != 1 || sources[0].Source == oldest {
			t.Fatalf("sources after prune = %+v, want only the unpruned source", sources)
		}
	})

	t.Run("already empty source plus newly emptied source", func(t *testing.T) {
		store := pruneFixture(t)
		// Empty seg-1 without dropping its state row, so it is already empty
		// before the next pass removes seg-2's last event.
		if _, err := store.Prune(PruneOptions{BeforeNS: 2001}); err != nil {
			t.Fatalf("first Prune: %v", err)
		}
		dry, err := store.Prune(PruneOptions{BeforeNS: 9999, DropEmptySources: true, DryRun: true})
		if err != nil {
			t.Fatalf("Prune dry run: %v", err)
		}
		if dry.EventsDeleted != 1 || dry.SourcesDeleted != 2 ||
			dry.SourcesBefore != 2 || dry.SourcesAfter != 0 {
			t.Fatalf("dry counters = %+v, want 1 event and both sources deleted", dry)
		}
		real, err := store.Prune(PruneOptions{BeforeNS: 9999, DropEmptySources: true})
		if err != nil {
			t.Fatalf("Prune: %v", err)
		}
		if real.SourcesDeleted != 2 || real.SourcesAfter != 0 {
			t.Fatalf("real counters = %+v, want 2 sources deleted", real)
		}
		if sources, err := store.Sources(); err != nil || len(sources) != 0 {
			t.Fatalf("sources after prune = %v (err=%v), want none", sources, err)
		}
	})
}

func TestPruneRejectsEmptyAndNegativeOptions(t *testing.T) {
	store := pruneFixture(t)
	if _, err := store.Prune(PruneOptions{}); err == nil {
		t.Fatal("Prune with no criteria succeeded, want an error")
	}
	if _, err := store.Prune(PruneOptions{BeforeNS: -1}); err == nil {
		t.Fatal("Prune with a negative bound succeeded, want an error")
	}
}

// TestPruneExplicitEpochBoundDeletesNothing is the regression guard for the
// zero-value trap: BeforeNS 0 used to mean "no time bound", so
// --before 1970-01-01 combined with Sources deleted a whole segment instead of
// nothing. HasBefore separates the two spellings.
func TestPruneExplicitEpochBoundDeletesNothing(t *testing.T) {
	store := pruneFixture(t)
	sources, err := store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	oldest := sources[0].Source

	// Explicit epoch bound, restricted to one source: nothing is below 0.
	res, err := store.Prune(PruneOptions{BeforeNS: 0, HasBefore: true, Sources: []string{oldest}})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.EventsDeleted != 0 {
		t.Fatalf("epoch bound deleted %d rows, want 0", res.EventsDeleted)
	}
	if got := eventNames(t, store); len(got) != 3 {
		t.Fatalf("epoch bound removed rows: %v", got)
	}

	// The unset spelling must still mean "no time bound", so it deletes the
	// whole named source.
	res, err = store.Prune(PruneOptions{Sources: []string{oldest}})
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if res.EventsDeleted != 2 {
		t.Fatalf("unset bound deleted %d rows, want 2", res.EventsDeleted)
	}

	// A zero bound with no sources and no drop-empty is still "nothing to do".
	if _, err := store.Prune(PruneOptions{BeforeNS: 0}); err == nil {
		t.Fatal("Prune{BeforeNS:0} succeeded, want a nothing-to-do error")
	}
}
