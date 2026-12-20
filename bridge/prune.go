package bridge

import (
	"errors"
	"fmt"
	"strings"
)

// PruneOptions selects the history a Prune call removes. Retention is a
// destructive operation, so every field is explicit and the zero value is
// rejected instead of silently deleting nothing.
type PruneOptions struct {
	// BeforeNS deletes events whose ts_ns is strictly below this Unix-nano
	// bound. Zero alone means "no time bound", because the zero value is also
	// how an unset field is spelled everywhere else in this repo; set
	// HasBefore to prune below the Unix epoch on purpose.
	BeforeNS int64
	// HasBefore makes BeforeNS meaningful even when it is 0. Without it an
	// explicit epoch bound ("delete everything before 1970") would be silently
	// reinterpreted as "no time bound", which combined with Sources would
	// delete a whole segment instead of nothing. Forgetting to set it can only
	// ever prune less than asked, never more.
	HasBefore bool
	// Sources restricts the delete to these source segment paths. An entry
	// that no ingest_state row mentions is an error so a typo cannot silently
	// prune nothing. Empty means "every source".
	Sources []string
	// DropEmptySources also removes ingest_state rows whose source has no
	// events left after this pass's event delete. This is the documented
	// cleanup for deleted segments; note that a later Sync of a still-present
	// file will re-ingest it from zero.
	DropEmptySources bool
	// Vacuum rewrites the database file after the delete commits so the freed
	// pages actually return to the filesystem. It is skipped for a dry run.
	Vacuum bool
	// DryRun counts what would be deleted and changes nothing.
	DryRun bool
}

// PruneResult reports one Prune pass. EventsBefore/After and SourcesBefore/
// After describe the whole database, so a dry run and a real run over the same
// state report the same "before" numbers and only differ in "after".
type PruneResult struct {
	EventsDeleted  int64
	SourcesDeleted int64
	EventsBefore   int64
	EventsAfter    int64
	SourcesBefore  int64
	SourcesAfter   int64
	Vacuumed       bool
	DryRun         bool
}

// Prune applies the documented retention policy (docs/p5-bridge.md §7) without
// hand-written SQL. It deletes events older than BeforeNS (optionally limited
// to Sources), optionally drops ingest_state rows that no longer have events,
// and optionally vacuums the file.
//
// ingest_state is deliberately preserved for sources that still have events:
// offsets survive the delete, so the next Sync neither re-reads the retained
// history nor resurrects the pruned lines. Deleting a source's state row is
// only done through DropEmptySources, which is exactly the "the segment file is
// gone" case.
//
// Prune takes the write path, so callers must respect the single-writer rule
// (one sync/prune process per database). Queries may run concurrently.
func (s *Store) Prune(opts PruneOptions) (PruneResult, error) {
	var res PruneResult
	if !opts.hasTimeBound() && len(opts.Sources) == 0 && !opts.DropEmptySources {
		return res, errors.New("bridge: prune: nothing to do (set a time bound, sources, or drop-empty-sources)")
	}
	if opts.BeforeNS < 0 {
		return res, fmt.Errorf("bridge: prune: before must be >= 0, got %d", opts.BeforeNS)
	}
	sources, err := s.resolvePruneSources(opts.Sources)
	if err != nil {
		return res, err
	}
	if err := s.countPruneTotals(&res); err != nil {
		return res, err
	}
	res.DryRun = opts.DryRun

	where, args := pruneWhere(opts.hasTimeBound(), opts.BeforeNS, sources)
	if opts.hasTimeBound() || len(sources) > 0 {
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE `+where, args...).
			Scan(&res.EventsDeleted); err != nil {
			return res, fmt.Errorf("bridge: prune: count events: %w", err)
		}
	}

	dropEmpty := opts.DropEmptySources
	if dropEmpty && opts.DryRun {
		// Predict the source cleanup after the same event predicate runs, so
		// sources emptied by this pass are included in SourcesDeleted and
		// SourcesAfter. Counting before the event delete only saw sources that
		// were already empty and made the dry run disagree with the real run.
		projectedWhere, projectedArgs := pruneWhereFor("e", opts.hasTimeBound(), opts.BeforeNS, sources)
		if err := s.db.QueryRow(
			`SELECT COUNT(*) FROM ingest_state s
			 WHERE NOT EXISTS (
				 SELECT 1 FROM events e
				 WHERE e.source = s.source AND NOT (`+projectedWhere+`)
			 )`, projectedArgs...).Scan(&res.SourcesDeleted); err != nil {
			return res, fmt.Errorf("bridge: prune: count sources: %w", err)
		}
	}

	res.EventsAfter = res.EventsBefore - res.EventsDeleted
	if opts.DryRun {
		res.SourcesAfter = res.SourcesBefore - res.SourcesDeleted
		return res, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return res, fmt.Errorf("bridge: prune: begin: %w", err)
	}
	defer tx.Rollback()
	if opts.hasTimeBound() || len(sources) > 0 {
		if _, err := tx.Exec(`DELETE FROM events WHERE `+where, args...); err != nil {
			return res, fmt.Errorf("bridge: prune: delete events: %w", err)
		}
	}
	if dropEmpty {
		// Run after the event delete so sources emptied by this pass are
		// included in the same transaction and in the reported counters.
		if err := tx.QueryRow(
			`SELECT COUNT(*) FROM ingest_state
			 WHERE source NOT IN (SELECT DISTINCT source FROM events)`).
			Scan(&res.SourcesDeleted); err != nil {
			return res, fmt.Errorf("bridge: prune: count sources: %w", err)
		}
		if _, err := tx.Exec(
			`DELETE FROM ingest_state
			 WHERE source NOT IN (SELECT DISTINCT source FROM events)`); err != nil {
			return res, fmt.Errorf("bridge: prune: delete sources: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("bridge: prune: commit: %w", err)
	}
	res.SourcesAfter = res.SourcesBefore - res.SourcesDeleted

	if opts.Vacuum {
		// VACUUM cannot run inside a transaction, so it follows the commit.
		// The delete is already durable; a failed vacuum is reported but the
		// pruned rows stay deleted.
		if _, err := s.db.Exec(`VACUUM`); err != nil {
			return res, fmt.Errorf("bridge: prune: vacuum: %w", err)
		}
		res.Vacuumed = true
	}
	return res, nil
}

// resolvePruneSources validates the requested source list against
// ingest_state and returns the canonical spellings. A nil/empty list means
// "every source" and yields nil.
func (s *Store) resolvePruneSources(want []string) ([]string, error) {
	if len(want) == 0 {
		return nil, nil
	}
	known, err := s.knownSources()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(want))
	seen := make(map[string]struct{}, len(want))
	for _, raw := range want {
		name := strings.TrimSpace(raw)
		if name == "" {
			return nil, errors.New("bridge: prune: source must not be empty")
		}
		if _, ok := seen[name]; ok {
			continue
		}
		if _, ok := known[name]; !ok {
			return nil, fmt.Errorf("bridge: prune: unknown source %q (see \"bridge info\")", name)
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out, nil
}

func (s *Store) knownSources() (map[string]struct{}, error) {
	rows, err := s.db.Query(`SELECT source FROM ingest_state`)
	if err != nil {
		return nil, fmt.Errorf("bridge: prune: list sources: %w", err)
	}
	defer rows.Close()
	known := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("bridge: prune: scan source: %w", err)
		}
		known[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bridge: prune: sources: %w", err)
	}
	return known, nil
}

func (s *Store) countPruneTotals(res *PruneResult) error {
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&res.EventsBefore); err != nil {
		return fmt.Errorf("bridge: prune: count events: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ingest_state`).Scan(&res.SourcesBefore); err != nil {
		return fmt.Errorf("bridge: prune: count sources: %w", err)
	}
	return nil
}

// hasTimeBound reports whether BeforeNS carries a bound, including the epoch.
func (o PruneOptions) hasTimeBound() bool { return o.BeforeNS != 0 || o.HasBefore }

// pruneWhere builds the shared DELETE/COUNT predicate so a dry run and a real
// run can never disagree about which rows match. hasBefore distinguishes an
// explicit epoch bound from an unset one.
func pruneWhere(hasBefore bool, beforeNS int64, sources []string) (string, []any) {
	return pruneWhereFor("", hasBefore, beforeNS, sources)
}

// pruneWhereFor is pruneWhere with an optional table alias, used by the
// dry-run source projection to apply the same predicate inside a subquery on
// events (alias "e").
func pruneWhereFor(alias string, hasBefore bool, beforeNS int64, sources []string) (string, []any) {
	col := func(name string) string {
		if alias == "" {
			return name
		}
		return alias + "." + name
	}
	clauses := make([]string, 0, 2)
	args := make([]any, 0, len(sources)+1)
	if hasBefore {
		clauses = append(clauses, col("ts_ns")+" < ?")
		args = append(args, beforeNS)
	}
	if len(sources) > 0 {
		placeholders := make([]string, len(sources))
		for i, name := range sources {
			placeholders[i] = "?"
			args = append(args, name)
		}
		clauses = append(clauses, col("source")+" IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(clauses) == 0 {
		// Only reachable when DropEmptySources is set on its own; the caller
		// guards the DELETE with the same condition.
		return "0", nil
	}
	return strings.Join(clauses, " AND "), args
}
