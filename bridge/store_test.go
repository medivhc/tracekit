package bridge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

func wireLine(tsNS int64, level, event, kv string) string {
	return fmt.Sprintf(
		`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x1","span":"0x2","parent":"0","event":%q,"kv":{%s}}`,
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level, event, kv)
}

func writeFile(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, path string, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(data); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, s *Store) int64 {
	t.Helper()
	var n int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSyncIdempotentAndIncremental(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tracekit-0001.ndjson")
	writeFile(t, path,
		wireLine(1000, "info", "a.start", `"n":1`),
		wireLine(2000, "warn", "a.mid", `"n":2`),
		wireLine(3000, "error", "a.end", `"n":3`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	res, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 3 || res.Lines != 3 || res.Skipped != 0 || res.Truncated {
		t.Fatalf("first sync = %+v", res)
	}
	if got := countRows(t, store); got != 3 {
		t.Fatalf("rows = %d, want 3", got)
	}

	again, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Inserted != 0 || again.Bytes != 0 {
		t.Fatalf("second sync = %+v, want no-op", again)
	}

	appendFile(t, path, wireLine(4000, "info", "a.extra", `"n":4`)+"\n")
	third, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if third.Inserted != 1 || third.Lines != 1 {
		t.Fatalf("incremental sync = %+v", third)
	}

	// Reopen: persisted offsets must survive a restart.
	store.Close()
	store, err = Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Inserted != 0 {
		t.Fatalf("reopened sync = %+v, want 0 inserted", reopened)
	}
	if got := countRows(t, store); got != 4 {
		t.Fatalf("rows after reopen = %d, want 4", got)
	}
}

func TestSyncWaitsForCompleteLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	first := wireLine(1000, "info", "one", `"n":1`)
	second := wireLine(2000, "info", "two", `"n":2`)
	if err := os.WriteFile(path, []byte(first+"\n"+second[:20]), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	res, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 {
		t.Fatalf("partial sync inserted = %d, want 1", res.Inserted)
	}
	if got := countRows(t, store); got != 1 {
		t.Fatalf("rows = %d, want 1", got)
	}

	appendFile(t, path, second[20:]+"\n")
	res, err = store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 {
		t.Fatalf("completed sync inserted = %d, want 1", res.Inserted)
	}
	if got := countRows(t, store); got != 2 {
		t.Fatalf("rows = %d, want 2", got)
	}
}

func TestSyncSkipsBadAndOversizedLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	huge := `{"v":1,"event":"huge","kv":{"blob":"` + strings.Repeat("x", maxLineBytes+64) + `"}}`
	writeFile(t, path,
		wireLine(1000, "info", "good", `"n":1`),
		`{not json`,
		huge,
		wireLine(2000, "info", "also.good", `"n":2`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	res, err := store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 2 || res.Skipped != 2 || res.Oversized != 1 {
		t.Fatalf("sync = %+v", res)
	}
	if got := countRows(t, store); got != 2 {
		t.Fatalf("rows = %d, want 2", got)
	}
	// Bad lines must not be retried forever.
	res, err = store.Sync(path, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 0 || res.Bytes != 0 {
		t.Fatalf("second sync = %+v, want no-op", res)
	}
}

func TestSyncTruncationResetsSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	writeFile(t, path,
		wireLine(1000, "info", "a", `"n":1`),
		wireLine(2000, "info", "b", `"n":2`),
		wireLine(3000, "info", "c", `"n":3`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Sync(path, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, store); got != 3 {
		t.Fatalf("rows = %d, want 3", got)
	}

	// Segment rotated/replaced: shorter content is a different stream.
	writeFile(t, path,
		wireLine(4000, "info", "d", `"n":4`),
		wireLine(5000, "info", "e", `"n":5`),
	)
	res, err := store.Sync(path, SyncOptions{SeekEnd: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || res.Inserted != 2 {
		t.Fatalf("reset sync = %+v", res)
	}
	if got := countRows(t, store); got != 2 {
		t.Fatalf("rows after reset = %d, want 2", got)
	}
}

func TestSyncDirAndSeekEnd(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tracekit-0001.ndjson"),
		wireLine(1000, "info", "a", `"n":1`))
	writeFile(t, filepath.Join(dir, "tracekit-0002.ndjson"),
		wireLine(2000, "info", "b", `"n":2`))
	// Ignored by the glob.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	results, err := store.SyncDir(dir, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Inserted != 1 || results[1].Inserted != 1 {
		t.Fatalf("dir results = %+v", results)
	}
	if got := countRows(t, store); got != 2 {
		t.Fatalf("rows = %d, want 2", got)
	}

	// A brand-new source with --from end is skipped, then followed.
	late := filepath.Join(dir, "tracekit-0003.ndjson")
	writeFile(t, late, wireLine(3000, "info", "c", `"n":3`))
	res, err := store.Sync(late, SyncOptions{SeekEnd: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 0 {
		t.Fatalf("seek-end sync = %+v", res)
	}
	appendFile(t, late, wireLine(4000, "info", "d", `"n":4`)+"\n")
	res, err = store.Sync(late, SyncOptions{SeekEnd: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 1 {
		t.Fatalf("follow sync = %+v", res)
	}
}

func TestQueryFiltersMatchNDJSONSemantics(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	writeFile(t, path,
		wireLine(1000, "info", "http.request", `"path":"/a","status":200`),
		wireLine(2000, "warn", "http.request", `"path":"/b","status":404`),
		wireLine(3000, "error", "queue.drop", `"len":7,"queue":"inbound"`),
		wireLine(4000, "info", "queue.drop", `"len":9,"queue":"outbound"`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Sync(path, SyncOptions{}); err != nil {
		t.Fatal(err)
	}

	names := func(f tracekit.QueryFilter) []string {
		t.Helper()
		var got []string
		if _, err := store.Query(f, func(r Row) error { got = append(got, r.Event.Name); return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}

	if got := names(tracekit.QueryFilter{Event: "http.*"}); len(got) != 2 {
		t.Fatalf("http.* = %v", got)
	}
	if got := names(tracekit.QueryFilter{Event: "http.request"}); len(got) != 2 {
		t.Fatalf("exact http.request = %v", got)
	}
	if got := names(tracekit.QueryFilter{Event: "["}); len(got) != 0 {
		t.Fatalf("malformed pattern = %v", got)
	}
	warn := tracekit.LevelWarn
	if got := names(tracekit.QueryFilter{MinLevel: &warn}); len(got) != 2 {
		t.Fatalf("warn+ = %v", got)
	}
	if got := names(tracekit.QueryFilter{Levels: []tracekit.Level{tracekit.LevelError}}); len(got) != 1 || got[0] != "queue.drop" {
		t.Fatalf("levels=error = %v", got)
	}
	if got := names(tracekit.QueryFilter{
		MinLevel: &warn,
		Levels:   []tracekit.Level{tracekit.LevelInfo, tracekit.LevelWarn},
	}); len(got) != 1 || got[0] != "http.request" {
		t.Fatalf("warn+ and levels=info,warn = %v", got)
	}
	if got := names(tracekit.QueryFilter{
		Event:  "http.request",
		Levels: []tracekit.Level{tracekit.LevelError},
	}); len(got) != 0 {
		t.Fatalf("exact event + levels=error = %v", got)
	}
	if got := names(tracekit.QueryFilter{KV: []tracekit.KVFilter{{Key: "len", Value: "8", Op: ">="}}}); len(got) != 1 {
		t.Fatalf("len>=8 = %v", got)
	}
	if got := names(tracekit.QueryFilter{KV: []tracekit.KVFilter{{Key: "queue", Value: "inbound"}}}); len(got) != 1 {
		t.Fatalf("queue=inbound = %v", got)
	}
	if got := names(tracekit.QueryFilter{Since: time.Unix(0, 2500)}); len(got) != 2 {
		t.Fatalf("since 2500 = %v", got)
	}
	if got := names(tracekit.QueryFilter{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit = %v", got)
	}

	// Results are timestamp ordered, and Raw round-trips the source line.
	var raws []string
	if _, err := store.Query(tracekit.QueryFilter{}, func(r Row) error {
		raws = append(raws, r.Raw)
		if _, decErr := tracekit.DecodeLine([]byte(r.Raw)); decErr != nil {
			t.Fatalf("raw does not decode: %v", decErr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(raws) != 4 || !strings.Contains(raws[0], `"ts_ns":1000`) {
		t.Fatalf("raw order = %v", raws)
	}
}

func TestStats(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	writeFile(t, path,
		wireLine(1000, "info", "a", `"n":1`),
		wireLine(2000, "error", "a", `"n":2`),
		wireLine(3000, "warn", "b", `"n":3`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Sync(path, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Events != 3 || st.Sources != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if st.FromNS != 1000 || st.ToNS != 3000 {
		t.Fatalf("range = %d..%d", st.FromNS, st.ToNS)
	}
	if st.Levels["info"] != 1 || st.Levels["warn"] != 1 || st.Levels["error"] != 1 {
		t.Fatalf("levels = %v", st.Levels)
	}
	if st.EventsByName["a"] != 2 || st.EventsByName["b"] != 1 {
		t.Fatalf("events = %v", st.EventsByName)
	}
	if st.Bytes == 0 {
		t.Fatal("bytes = 0")
	}
	sources, err := store.Sources()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].LineNo != 3 || sources[0].Offset != st.Bytes {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestOpenCreatesParentDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deeper", "trace.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open nested: %v", err)
	}
	defer store.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
}

func TestQueryWithStatsCountsCandidatesMatchesAndLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	writeFile(t, path,
		wireLine(1000, "info", "http.request", `"status":200`),
		wireLine(2000, "warn", "http.request", `"status":404`),
		wireLine(3000, "error", "queue.drop", `"len":7`),
		wireLine(4000, "info", "queue.enqueue", `"len":3`),
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Sync(path, SyncOptions{}); err != nil {
		t.Fatal(err)
	}

	var seen []string
	n, stats, err := store.QueryWithStats(tracekit.QueryFilter{Event: "http.*"}, func(row Row) error {
		seen = append(seen, row.Event.Name)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(seen) != 2 {
		t.Fatalf("glob query n=%d seen=%v", n, seen)
	}
	if stats.Lines != 4 || stats.Matched != 2 || stats.BadLines != 0 ||
		stats.Files != 0 || stats.IndexSkipped != 0 || stats.Skipped != 0 {
		t.Fatalf("glob stats = %+v, want lines=4 matched=2", stats)
	}

	_, exact, err := store.QueryWithStats(tracekit.QueryFilter{Event: "http.request"}, func(Row) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if exact.Lines != 2 || exact.Matched != 2 {
		t.Fatalf("exact pushdown stats = %+v, want lines=2 matched=2", exact)
	}

	_, limited, err := store.QueryWithStats(tracekit.QueryFilter{Limit: 2}, func(Row) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if limited.Lines != 2 || limited.Matched != 2 {
		t.Fatalf("limit stats = %+v, want lines=2 matched=2", limited)
	}

	// An unmatched glob scans all candidate rows but delivers zero matches.
	_, empty, err := store.QueryWithStats(tracekit.QueryFilter{Event: "nope.*"}, func(Row) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if empty.Lines != 4 || empty.Matched != 0 {
		t.Fatalf("empty stats = %+v, want lines=4 matched=0", empty)
	}

	// Nil callbacks are a no-op and do not touch the database.
	if n, noop, err := store.QueryWithStats(tracekit.QueryFilter{}, nil); err != nil ||
		n != 0 || noop != (tracekit.ScanStats{}) {
		t.Fatalf("nil callback = n:%d stats:%+v err:%v", n, noop, err)
	}

	// Callback errors stop the scan and preserve the counters before failure.
	stop := errors.New("stop")
	n, partial, err := store.QueryWithStats(tracekit.QueryFilter{Event: "http.*"}, func(Row) error {
		return stop
	})
	if !errors.Is(err, stop) || n != 0 {
		t.Fatalf("callback error = n:%d err:%v", n, err)
	}
	if partial.Lines != 1 || partial.Matched != 0 {
		t.Fatalf("callback error stats = %+v, want lines=1 matched=0", partial)
	}

	// A corrupt raw row is counted in BadLines and stops the pass.
	if _, err := store.db.Exec(`UPDATE events SET raw = '{bad' WHERE event = 'http.request'`); err != nil {
		t.Fatal(err)
	}
	_, broken, err := store.QueryWithStats(tracekit.QueryFilter{Event: "http.request"}, func(Row) error { return nil })
	if err == nil {
		t.Fatal("corrupt raw row: want decode error")
	}
	if broken.Lines != 1 || broken.BadLines != 1 || broken.Matched != 0 {
		t.Fatalf("decode error stats = %+v", broken)
	}
}
