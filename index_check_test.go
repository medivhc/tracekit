package tracekit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSegmentIndexCheckLifecycle(t *testing.T) {
	dir := t.TempDir()
	a := writeIndexSegment(t, dir, "tracekit-1.ndjson", []string{
		indexSegLine(1000, "info", "http.request", `{"path":"/a"}`),
	}, false)
	b := writeIndexSegment(t, dir, "tracekit-2.ndjson", []string{
		indexSegLine(2000, "warn", "queue.drop", `{"len":7}`),
	}, false)

	idx, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("BuildSegmentIndex: %v", err)
	}
	check, err := idx.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !check.OK() || check.Fresh != 2 || len(check.Entries) != 2 {
		t.Fatalf("fresh check = %+v", check)
	}

	// Growing a segment invalidates only its entry.
	body, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, []byte(indexSegLine(1500, "error", "http.request", `{"path":"/b"}`)+"\n")...)
	if err := os.WriteFile(a, body, 0o644); err != nil {
		t.Fatal(err)
	}
	check, err = idx.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Check after append: %v", err)
	}
	if check.OK() || check.Stale != 1 || check.Fresh != 1 {
		t.Fatalf("stale check = %+v", check)
	}
	if !entryHasReason(check, a, "size") {
		t.Fatalf("stale entry does not explain the size change: %+v", check.Entries)
	}

	// A new segment is untracked; a removed one is missing.
	c := writeIndexSegment(t, dir, "tracekit-3.ndjson", []string{
		indexSegLine(3000, "info", "http.request", `{"path":"/c"}`),
	}, false)
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	check, err = idx.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Check after add/remove: %v", err)
	}
	if check.Stale != 1 || check.Missing != 1 || check.Untracked != 1 || check.Fresh != 0 {
		t.Fatalf("drift check = %+v", check)
	}

	// Rebuilding closes every gap; the index file itself is never a segment.
	rebuilt, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	check, err = rebuilt.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Check rebuilt: %v", err)
	}
	if !check.OK() || check.Fresh != 2 {
		t.Fatalf("rebuilt check = %+v", check)
	}
	if _, ok := rebuilt.Segments[c]; !ok {
		t.Fatalf("rebuilt index is missing %s", c)
	}
}

func TestSegmentIndexCheckScopesToSelectedDirectory(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	seg1 := writeIndexSegment(t, dir1, "tracekit-1.ndjson", []string{
		indexSegLine(1000, "info", "http.request", `{}`),
	}, false)
	seg2 := writeIndexSegment(t, dir2, "tracekit-2.ndjson", []string{
		indexSegLine(2000, "info", "queue.drop", `{}`),
	}, false)

	idx, err := BuildSegmentIndex(QueryFilter{Files: []string{dir1, dir2}})
	if err != nil {
		t.Fatalf("BuildSegmentIndex: %v", err)
	}
	check, err := idx.Check(QueryFilter{Dir: dir1})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !check.OK() || check.Fresh != 1 {
		t.Fatalf("checking dir1 must ignore dir2 entries: %+v", check)
	}
	if len(check.Entries) != 1 || check.Entries[0].Path != seg1 {
		t.Fatalf("entries = %+v", check.Entries)
	}
	if _, err := idx.Check(QueryFilter{Files: []string{seg2}}); err != nil {
		t.Fatalf("Check single file: %v", err)
	}
}

func TestSegmentIndexCheckNilIndexAndEmptyFilter(t *testing.T) {
	dir := t.TempDir()
	writeIndexSegment(t, dir, "tracekit-1.ndjson", []string{
		indexSegLine(1000, "info", "http.request", `{}`),
	}, false)

	var idx *SegmentIndex
	check, err := idx.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("nil index Check: %v", err)
	}
	if check.OK() || check.Untracked != 1 {
		t.Fatalf("nil index check = %+v", check)
	}
	if _, err := idx.Check(QueryFilter{}); err == nil {
		t.Fatal("Check without sources did not fail")
	}
}

func TestScanStatsCountsIndexedFiles(t *testing.T) {
	dir := t.TempDir()
	writeIndexSegment(t, dir, "tracekit-1.ndjson", []string{
		indexSegLine(1000, "info", "http.request", `{}`),
	}, false)
	writeIndexSegment(t, dir, "tracekit-2.ndjson", []string{
		indexSegLine(2000, "warn", "queue.drop", `{}`),
	}, false)

	idx, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("BuildSegmentIndex: %v", err)
	}
	f := QueryFilter{Dir: dir, Event: "http.*"}
	plain, err := ScanWithStats(f, func(Event) error { return nil })
	if err != nil {
		t.Fatalf("plain ScanWithStats: %v", err)
	}
	if plain.Files != 2 || plain.IndexSkipped != 0 {
		t.Fatalf("plain scan stats = %+v", plain)
	}
	f.Index = idx
	indexed, err := ScanWithStats(f, func(Event) error { return nil })
	if err != nil {
		t.Fatalf("indexed ScanWithStats: %v", err)
	}
	if indexed.Files != 1 || indexed.IndexSkipped != 1 {
		t.Fatalf("indexed scan stats = %+v", indexed)
	}
	if indexed.Matched != plain.Matched {
		t.Fatalf("matched events differ: plain=%d indexed=%d", plain.Matched, indexed.Matched)
	}
}

func entryHasReason(check IndexCheck, path, needle string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for _, entry := range check.Entries {
		if entry.Path == filepath.Clean(abs) && strings.Contains(entry.Reason, needle) {
			return true
		}
	}
	return false
}
