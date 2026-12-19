// Package bridge ingests tracekit NDJSON segments into SQLite and serves
// historical queries from the resulting database.
//
// The ingester is offset-based and restart-safe: per-source byte offsets live
// in the same SQLite transaction as the inserted events, so re-running the
// bridge neither duplicates nor loses complete lines. Rotated segments are
// independent sources; a truncated or replaced segment is detected by a
// shrinking size and re-ingested from zero.
package bridge

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkwire"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no cgo
)

// SchemaVersion is the current SQLite schema version stored in PRAGMA
// user_version.
const SchemaVersion = 1

const (
	defaultBatchSize = 512
	maxLineBytes     = tkwire.MaxLineBytes
)

// Store owns a SQLite database. A Store is safe for concurrent queries, but
// ingest calls should be serialized by the caller (the CLI is single-writer).
type Store struct {
	db   *sql.DB
	path string
}

// Open opens or creates a SQLite database at path, enables WAL/busy timeout and
// creates the bridge schema when needed.
func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("bridge: empty database path")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("bridge: create %s: %w", dir, err)
			}
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("bridge: open %s: %w", path, err)
	}
	// One connection per process keeps writers serialized; WAL still allows
	// another process (query CLI) to read while the bridge ingests.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{
		"PRAGMA busy_timeout=5000",
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA foreign_keys=ON",
	} {
		if err := execPragma(db, pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("bridge: %s: %w", pragma, err)
		}
	}
	s := &Store{db: db, path: path}
	if err := s.ensureSchema(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// execPragma retries the WAL switch when another process is opening the same
// database at the same time. SQLite's busy_timeout covers statement locks but
// "PRAGMA journal_mode=WAL" can still return SQLITE_BUSY immediately while a
// second opener transitions the journal. The bridge CLI and query tool are
// expected to race like this, so wait for the short transition instead of
// making watch mode exit on a transient lock.
func execPragma(db *sql.DB, stmt string) error {
	const retryWindow = 5 * time.Second
	deadline := time.Now().Add(retryWindow)
	delay := 10 * time.Millisecond
	for {
		_, err := db.Exec(stmt)
		if err == nil {
			return nil
		}
		if !sqliteBusy(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
}

func sqliteBusy(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database table is locked")
}

// Path returns the database path.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) ensureSchema() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("bridge: read schema version: %w", err)
	}
	if version > SchemaVersion {
		return fmt.Errorf("bridge: database schema v%d is newer than supported v%d", version, SchemaVersion)
	}
	if version == SchemaVersion {
		return nil
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts_ns INTEGER NOT NULL,
			level INTEGER NOT NULL,
			level_name TEXT NOT NULL,
			trace TEXT NOT NULL,
			span TEXT NOT NULL,
			parent TEXT NOT NULL,
			event TEXT NOT NULL,
			kv TEXT NOT NULL,
			raw TEXT NOT NULL,
			source TEXT NOT NULL,
			line_offset INTEGER NOT NULL,
			line_no INTEGER NOT NULL,
			ingested_ns INTEGER NOT NULL,
			UNIQUE(source, line_offset)
		)`,
		`CREATE INDEX IF NOT EXISTS events_ts ON events(ts_ns)`,
		`CREATE INDEX IF NOT EXISTS events_level_ts ON events(level, ts_ns)`,
		`CREATE INDEX IF NOT EXISTS events_event_ts ON events(event, ts_ns)`,
		`CREATE INDEX IF NOT EXISTS events_trace ON events(trace)`,
		`CREATE INDEX IF NOT EXISTS events_span ON events(span)`,
		`CREATE TABLE IF NOT EXISTS ingest_state (
			source TEXT PRIMARY KEY,
			offset INTEGER NOT NULL,
			size INTEGER NOT NULL,
			line_no INTEGER NOT NULL,
			updated_ns INTEGER NOT NULL
		)`,
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("bridge: begin schema: %w", err)
	}
	defer tx.Rollback()
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("bridge: create schema: %w", err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion)); err != nil {
		return fmt.Errorf("bridge: set schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("bridge: commit schema: %w", err)
	}
	return nil
}

type sourceState struct {
	offset int64
	size   int64
	lineNo int64
	exists bool
}

func (s *Store) state(source string) (sourceState, error) {
	var st sourceState
	err := s.db.QueryRow(
		`SELECT offset, size, line_no FROM ingest_state WHERE source=?`, source,
	).Scan(&st.offset, &st.size, &st.lineNo)
	if errors.Is(err, sql.ErrNoRows) {
		return sourceState{}, nil
	}
	if err != nil {
		return sourceState{}, fmt.Errorf("bridge: read state %s: %w", source, err)
	}
	st.exists = true
	return st, nil
}

// SyncOptions controls one ingest pass over a source file.
type SyncOptions struct {
	// BatchSize is the number of events per SQLite transaction. Zero uses 512.
	BatchSize int
	// SeekEnd skips the existing content of a source that has no state yet.
	// It is used by --from end and has no effect after the first pass.
	SeekEnd bool
}

// SyncResult reports one ingest pass.
type SyncResult struct {
	Source     string
	Offset     int64
	Bytes      int64
	Lines      int64
	Inserted   int64
	Duplicates int64
	Skipped    int64
	Oversized  int64
	Truncated  bool
}

type eventRow struct {
	offset int64
	lineNo int64
	event  tracekit.Event
	raw    string
}

// Sync reads complete new lines from source and inserts them into SQLite.
// A missing source is an error; callers following a directory should only pass
// paths returned by the file glob.
func (s *Store) Sync(source string, opts SyncOptions) (SyncResult, error) {
	abs, err := filepath.Abs(source)
	if err != nil {
		return SyncResult{}, fmt.Errorf("bridge: resolve %s: %w", source, err)
	}
	res := SyncResult{Source: abs}
	info, err := os.Stat(abs)
	if err != nil {
		return res, fmt.Errorf("bridge: stat %s: %w", abs, err)
	}

	st, err := s.state(abs)
	if err != nil {
		return res, err
	}
	reset := false
	if st.exists && info.Size() < st.offset {
		res.Truncated = true
		if err := s.resetSource(abs); err != nil {
			return res, err
		}
		st = sourceState{}
		reset = true
	}
	if !st.exists && !reset && opts.SeekEnd {
		if err := s.setState(abs, info.Size(), info.Size(), 0); err != nil {
			return res, err
		}
		res.Offset = info.Size()
		return res, nil
	}
	if info.Size() == st.offset {
		res.Offset = st.offset
		return res, nil
	}

	f, err := os.Open(abs)
	if err != nil {
		return res, fmt.Errorf("bridge: open %s: %w", abs, err)
	}
	defer f.Close()
	if _, err := f.Seek(st.offset, io.SeekStart); err != nil {
		return res, fmt.Errorf("bridge: seek %s: %w", abs, err)
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}
	r := bufio.NewReaderSize(io.LimitReader(f, info.Size()-st.offset), 64<<10)
	pos := st.offset
	lineNo := st.lineNo
	offset := st.offset
	pendingLine := lineNo
	batch := make([]eventRow, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return s.setState(abs, offset, info.Size(), pendingLine)
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("bridge: begin: %w", err)
		}
		defer tx.Rollback()
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO events
			(ts_ns, level, level_name, trace, span, parent, event, kv, raw, source, line_offset, line_no, ingested_ns)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		if err != nil {
			return fmt.Errorf("bridge: prepare insert: %w", err)
		}
		defer stmt.Close()
		now := time.Now().UnixNano()
		var inserted, duplicates int64
		for _, row := range batch {
			kv, _ := json.Marshal(row.event.KV)
			out, err := stmt.Exec(
				row.event.TimeNS, int64(row.event.Level), row.event.Level.String(),
				tkwire.FormatID(row.event.TraceID), tkwire.FormatID(row.event.SpanID), tkwire.FormatID(row.event.ParentID),
				row.event.Name, string(kv), row.raw, abs, row.offset, row.lineNo, now,
			)
			if err != nil {
				return fmt.Errorf("bridge: insert %s:%d: %w", abs, row.lineNo, err)
			}
			if n, _ := out.RowsAffected(); n > 0 {
				inserted++
			} else {
				duplicates++
			}
		}
		if _, err := tx.Exec(`INSERT INTO ingest_state(source, offset, size, line_no, updated_ns)
			VALUES (?,?,?,?,?)
			ON CONFLICT(source) DO UPDATE SET
				offset=excluded.offset, size=excluded.size,
				line_no=excluded.line_no, updated_ns=excluded.updated_ns`,
			abs, offset, info.Size(), pendingLine, now); err != nil {
			return fmt.Errorf("bridge: update state: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("bridge: commit: %w", err)
		}
		res.Inserted += inserted
		res.Duplicates += duplicates
		batch = batch[:0]
		return nil
	}

	for {
		line, n, complete, oversized, err := readRecord(r, maxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return res, fmt.Errorf("bridge: read %s: %w", abs, err)
		}
		if !complete {
			// A live writer has not finished the last line yet. Leave it for
			// the next pass by not advancing the persisted offset.
			break
		}
		lineStart := pos
		pos += n
		res.Bytes += n
		lineNo++
		pendingLine = lineNo
		offset = pos

		if oversized {
			res.Oversized++
			res.Skipped++
			continue
		}
		line = tkwire.TrimLine(line)
		if len(line) == 0 {
			continue
		}
		res.Lines++
		ev, err := tracekit.DecodeLine(line)
		if err != nil {
			res.Skipped++
			continue
		}
		batch = append(batch, eventRow{offset: lineStart, lineNo: lineNo, event: ev, raw: string(line)})
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return res, err
			}
		}
	}
	if err := flush(); err != nil {
		return res, err
	}
	res.Offset = offset
	return res, nil
}

func (s *Store) setState(source string, offset, size, lineNo int64) error {
	_, err := s.db.Exec(`INSERT INTO ingest_state(source, offset, size, line_no, updated_ns)
		VALUES (?,?,?,?,?)
		ON CONFLICT(source) DO UPDATE SET
			offset=excluded.offset, size=excluded.size,
			line_no=excluded.line_no, updated_ns=excluded.updated_ns`,
		source, offset, size, lineNo, time.Now().UnixNano())
	if err != nil {
		return fmt.Errorf("bridge: update state %s: %w", source, err)
	}
	return nil
}

func (s *Store) resetSource(source string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("bridge: begin reset: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM events WHERE source=?`, source); err != nil {
		return fmt.Errorf("bridge: reset events %s: %w", source, err)
	}
	if _, err := tx.Exec(`DELETE FROM ingest_state WHERE source=?`, source); err != nil {
		return fmt.Errorf("bridge: reset state %s: %w", source, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("bridge: commit reset: %w", err)
	}
	return nil
}

// Row is one stored event returned by Query.
type Row struct {
	Event  tracekit.Event
	Raw    string
	Source string
	LineNo int64
}

// Query streams stored events matching f in timestamp order. It reuses
// tracekit.MatchEvent, so time/level/id/event/glob/kv semantics are identical
// to the NDJSON query path. f.Files and f.Dir are ignored. Exact event names
// (no glob metacharacters) and exact Levels are pre-filtered through the
// indexed columns; MatchEvent still runs on every decoded row.
func (s *Store) Query(f tracekit.QueryFilter, fn func(Row) error) (int, error) {
	n, _, err := s.QueryWithStats(f, fn)
	return n, err
}

// QueryWithStats is Query plus the tracekit.ScanStats counters for the rows
// actually examined. The bridge has no segment files, so Files and
// IndexSkipped stay zero; Lines counts SQL candidate rows decoded, BadLines
// counts raw rows that failed to decode, Skipped stays zero (bad rows never
// enter the database), and Matched counts rows delivered to fn. On an error
// the returned stats reflect work completed before the failure.
func (s *Store) QueryWithStats(f tracekit.QueryFilter, fn func(Row) error) (int, tracekit.ScanStats, error) {
	var stats tracekit.ScanStats
	if fn == nil {
		return 0, stats, nil
	}
	var q strings.Builder
	q.WriteString("SELECT raw, source, line_no FROM events WHERE 1=1")
	var args []any
	if !f.Since.IsZero() {
		q.WriteString(" AND ts_ns >= ?")
		args = append(args, f.Since.UnixNano())
	}
	if !f.Until.IsZero() {
		q.WriteString(" AND ts_ns <= ?")
		args = append(args, f.Until.UnixNano())
	}
	if f.MinLevel != nil {
		q.WriteString(" AND level >= ?")
		args = append(args, int64(*f.MinLevel))
	}
	if f.Trace != nil {
		q.WriteString(" AND trace = ?")
		args = append(args, tkwire.FormatID(*f.Trace))
	}
	if f.Span != nil {
		q.WriteString(" AND span = ?")
		args = append(args, tkwire.FormatID(*f.Span))
	}
	if f.Parent != nil {
		q.WriteString(" AND parent = ?")
		args = append(args, tkwire.FormatID(*f.Parent))
	}
	// Exact filters use the stored indexed columns. Glob patterns stay on the
	// decoded MatchEvent path because path.Match and SQLite GLOB differ.
	if f.Event != "" && !strings.ContainsAny(f.Event, "*?[") {
		q.WriteString(" AND event = ?")
		args = append(args, f.Event)
	}
	if len(f.Levels) > 0 {
		q.WriteString(" AND level IN (")
		for i, level := range f.Levels {
			if i > 0 {
				q.WriteString(",")
			}
			q.WriteString("?")
			args = append(args, int64(level))
		}
		q.WriteString(")")
	}
	q.WriteString(" ORDER BY ts_ns, id")

	rows, err := s.db.Query(q.String(), args...)
	if err != nil {
		return 0, stats, fmt.Errorf("bridge: query: %w", err)
	}
	defer rows.Close()

	matched := 0
	for rows.Next() {
		var raw, source string
		var lineNo int64
		stats.Lines++
		if err := rows.Scan(&raw, &source, &lineNo); err != nil {
			return matched, stats, fmt.Errorf("bridge: scan: %w", err)
		}
		ev, err := tracekit.DecodeLine([]byte(raw))
		if err != nil {
			stats.BadLines++
			return matched, stats, fmt.Errorf("bridge: decode %s:%d: %w", source, lineNo, err)
		}
		if !tracekit.MatchEvent(f, ev) {
			continue
		}
		if err := fn(Row{Event: ev, Raw: raw, Source: source, LineNo: lineNo}); err != nil {
			return matched, stats, err
		}
		matched++
		stats.Matched++
		if f.Limit > 0 && matched >= f.Limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return matched, stats, fmt.Errorf("bridge: rows: %w", err)
	}
	return matched, stats, nil
}

// readRecord reads one newline-terminated line. An oversized line is drained
// and reported with oversized=true; consumed counts every byte removed from r.
// complete is false only when EOF arrived before a newline.
func readRecord(r *bufio.Reader, max int) (line []byte, consumed int64, complete, oversized bool, err error) {
	var buf []byte
	for {
		frag, e := r.ReadSlice('\n')
		consumed += int64(len(frag))
		if len(buf)+len(frag) > max {
			// Drain the rest of this line, bounded by the limit reader.
			for e == bufio.ErrBufferFull {
				frag, e = r.ReadSlice('\n')
				consumed += int64(len(frag))
			}
			switch e {
			case nil, io.EOF:
				return nil, consumed, true, true, nil
			default:
				return nil, consumed, false, true, e
			}
		}
		buf = append(buf, frag...)
		switch e {
		case nil:
			return buf, consumed, true, false, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if len(buf) == 0 {
				return nil, consumed, false, false, io.EOF
			}
			return buf, consumed, false, false, nil
		default:
			return nil, consumed, false, false, e
		}
	}
}

// SourceInfo describes the persisted ingest state of one segment file.
type SourceInfo struct {
	Source    string
	Offset    int64
	Size      int64
	LineNo    int64
	UpdatedNS int64
}

// Stats summarises a bridge database.
type Stats struct {
	Path         string
	Sources      int
	Events       int64
	Bytes        int64
	FromNS       int64
	ToNS         int64
	Levels       map[string]int64
	EventsByName map[string]int64
}

// Sources returns the ingest state of every known segment file.
func (s *Store) Sources() ([]SourceInfo, error) {
	rows, err := s.db.Query(`SELECT source, offset, size, line_no, updated_ns
		FROM ingest_state ORDER BY source`)
	if err != nil {
		return nil, fmt.Errorf("bridge: list sources: %w", err)
	}
	defer rows.Close()
	var out []SourceInfo
	for rows.Next() {
		var si SourceInfo
		if err := rows.Scan(&si.Source, &si.Offset, &si.Size, &si.LineNo, &si.UpdatedNS); err != nil {
			return nil, fmt.Errorf("bridge: scan source: %w", err)
		}
		out = append(out, si)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bridge: sources: %w", err)
	}
	return out, nil
}

// Stats aggregates the whole database: event count, byte/segment totals, the
// timestamp range and per-level / per-event counts.
func (s *Store) Stats() (Stats, error) {
	st := Stats{Path: s.path, Levels: map[string]int64{}, EventsByName: map[string]int64{}}
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(ts_ns),0), COALESCE(MAX(ts_ns),0)
		FROM events`).Scan(&st.Events, &st.FromNS, &st.ToNS); err != nil {
		return st, fmt.Errorf("bridge: count events: %w", err)
	}
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size),0) FROM ingest_state`).
		Scan(&st.Sources, &st.Bytes)
	if err != nil {
		return st, fmt.Errorf("bridge: count sources: %w", err)
	}
	rows, err := s.db.Query(`SELECT level_name, COUNT(*) FROM events GROUP BY level_name`)
	if err != nil {
		return st, fmt.Errorf("bridge: count levels: %w", err)
	}
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			rows.Close()
			return st, fmt.Errorf("bridge: scan level: %w", err)
		}
		st.Levels[name] = n
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return st, fmt.Errorf("bridge: levels: %w", err)
	}
	rows.Close()

	rows, err = s.db.Query(`SELECT event, COUNT(*) FROM events GROUP BY event ORDER BY COUNT(*) DESC, event`)
	if err != nil {
		return st, fmt.Errorf("bridge: count events by name: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			return st, fmt.Errorf("bridge: scan event name: %w", err)
		}
		st.EventsByName[name] = n
	}
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("bridge: event names: %w", err)
	}
	return st, nil
}

// SyncDir ingests every *.ndjson segment in dir, in name order. It returns one
// result per file so the caller can report per-segment progress.
func (s *Store) SyncDir(dir string, opts SyncOptions) ([]SyncResult, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		return nil, fmt.Errorf("bridge: glob %s: %w", dir, err)
	}
	sort.Strings(matches)
	results := make([]SyncResult, 0, len(matches))
	for _, path := range matches {
		res, err := s.Sync(path, opts)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}
