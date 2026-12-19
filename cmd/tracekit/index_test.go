package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestIndexCommandBuildsAndQueryUsesIt(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "http.request", `"path":"/b"`, 1, 11),
	)
	writeSeg(t, dir, "tracekit-2.ndjson",
		testLine(3000, "error", "queue.drop", `"len":7`, 2, 12),
		testLine(4000, "info", "queue.drop", `"len":8`, 2, 13),
	)

	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("runIndex: %v (%s)", err, errOut.String())
	}
	var idx tracekit.SegmentIndex
	if err := json.Unmarshal(out.Bytes(), &idx); err != nil {
		t.Fatalf("decode index JSON: %v\n%s", err, out.String())
	}
	if idx.Version != tracekit.SegmentIndexVersion || len(idx.Segments) != 2 {
		t.Fatalf("index = %+v", idx)
	}
	path := tracekit.DefaultSegmentIndexPath(dir)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default index not written: %v", err)
	}
	if !strings.Contains(out.String(), "tracekit-1.ndjson") ||
		!strings.Contains(out.String(), "tracekit-2.ndjson") {
		t.Fatalf("index JSON does not include segment paths: %s", out.String())
	}

	// Query results must be identical with and without the cache.
	args := []string{"--dir", dir, "--event", "http.*", "--format", "jsonl"}
	plain, plainErr, err := runQueryString(t, args, "")
	if err != nil {
		t.Fatalf("plain query: %v (%s)", err, plainErr)
	}
	indexed, indexedErr, err := runQueryString(t, append(args, "--index", "auto"), "")
	if err != nil {
		t.Fatalf("indexed query: %v (%s)", err, indexedErr)
	}
	if plain != indexed {
		t.Fatalf("indexed query differs:\nplain:\n%s\nindexed:\n%s", plain, indexed)
	}
	if strings.Count(indexed, "\n") != 2 {
		t.Fatalf("indexed query rows = %d\n%s", strings.Count(indexed, "\n"), indexed)
	}

	// The cache file itself must never be scanned as a segment.
	var statsOut, statsErr bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--json"}, &statsOut, &statsErr); err != nil {
		t.Fatalf("runStats: %v (%s)", err, statsErr.String())
	}
	if !strings.Contains(statsOut.String(), `"events":4`) {
		t.Fatalf("stats counted the index file? %s", statsOut.String())
	}
}

func TestStatsUsesSegmentIndexCache(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "http.request", `"path":"/b"`, 1, 11),
	)
	writeSeg(t, dir, "tracekit-2.ndjson",
		testLine(3000, "error", "queue.drop", `"len":7`, 2, 12),
		testLine(4000, "info", "queue.drop", `"len":8`, 2, 13),
	)
	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("runIndex: %v (%s)", err, errOut.String())
	}
	args := []string{"--dir", dir, "--event", "http.*", "--by", "event", "--json"}
	var plain, plainErr bytes.Buffer
	if err := runStats(args, &plain, &plainErr); err != nil {
		t.Fatalf("plain stats: %v (%s)", err, plainErr.String())
	}
	var indexed, indexedErr bytes.Buffer
	if err := runStats(append(append([]string{}, args...), "--index", "auto"), &indexed, &indexedErr); err != nil {
		t.Fatalf("indexed stats: %v (%s)", err, indexedErr.String())
	}
	if plain.String() != indexed.String() {
		t.Fatalf("indexed stats differs:\nplain:\n%s\nindexed:\n%s", plain.String(), indexed.String())
	}
	if !strings.Contains(indexed.String(), `"events":2`) {
		t.Fatalf("unexpected indexed stats output: %s", indexed.String())
	}

	if err := runStats([]string{"--dir", dir, "--index", filepath.Join(dir, "missing.json")}, &out, &errOut); err == nil {
		t.Fatal("stats --index with a missing cache did not fail")
	}
	if err := runStats([]string{"--file", filepath.Join(dir, "tracekit-1.ndjson"), "--index", "auto"}, &out, &errOut); err == nil {
		t.Fatal("stats --index auto without --dir did not fail")
	}
}

func TestIndexCommandErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runIndex(nil, &out, &errOut); err == nil {
		t.Fatal("index without a source did not fail")
	}
	if err := runIndex([]string{"--dir", filepath.Join(t.TempDir(), "missing")}, &out, &errOut); err == nil {
		t.Fatal("index on a missing dir did not fail")
	}
	if err := runIndex([]string{"--dir", t.TempDir()}, &out, &errOut); err != nil {
		t.Fatalf("empty dir index: %v", err)
	}

	dir := t.TempDir()
	writeSeg(t, dir, "a.ndjson", testLine(1, "info", "e", ``, 1, 2))
	if _, _, err := runQueryString(t, []string{"--dir", dir, "--index", "auto"}, ""); err == nil {
		t.Fatal("--index auto without a cache did not fail")
	}
	if _, _, err := runQueryString(t, []string{"--dir", dir, "--file", "a.ndjson", "--index", "auto"}, ""); err == nil {
		t.Fatal("--index auto without --dir did not fail")
	}

	// An unrelated file at --out is only replaced with --force.
	outPath := filepath.Join(t.TempDir(), "custom.json")
	if err := os.WriteFile(outPath, []byte("not an index\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var forceOut, forceErr bytes.Buffer
	if err := runIndex([]string{"--dir", dir, "--out", outPath}, &forceOut, &forceErr); err == nil {
		t.Fatal("index overwrote a non-index file without --force")
	}
	if err := runIndex([]string{"--dir", dir, "--out", outPath, "--force"}, &forceOut, &forceErr); err != nil {
		t.Fatalf("index --force: %v", err)
	}
	if _, err := tracekit.LoadSegmentIndex(outPath); err != nil {
		t.Fatalf("forced index is not loadable: %v", err)
	}
}

func TestQueryExportFormatsMatchCoreEncoder(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "http.request", `"path":"/b"`, 1, 11),
		testLine(3000, "error", "queue.drop", `"len":7`, 2, 12),
	)
	for _, format := range []string{"jsonl", "json-array", "csv"} {
		t.Run(format, func(t *testing.T) {
			got, errOut, err := runQueryString(t, []string{
				"--dir", dir, "--event", "*.request", "--format", format,
			}, "")
			if err != nil {
				t.Fatalf("runQuery: %v (%s)", err, errOut)
			}
			var want bytes.Buffer
			if _, err := tracekit.Export(&want, tracekit.QueryFilter{
				Dir: dir, Event: "*.request",
			}, tracekit.ExportOptions{Format: format}); err != nil {
				t.Fatalf("tracekit.Export: %v", err)
			}
			if got != want.String() {
				t.Fatalf("CLI %s differs from core export:\n got %q\nwant %q",
					format, got, want.String())
			}
		})
	}
}

func TestIndexHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--help"}, &out, &errOut); err != nil {
		t.Fatalf("runIndex --help: %v", err)
	}
	for _, want := range []string{"tracekit index", "--dir", "--out", "--json", "--force", "--check"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("index help missing %q", want)
		}
	}
}

func TestIndexCheckReportsFreshAndStale(t *testing.T) {
	dir := t.TempDir()
	path := writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "queue.drop", `"len":7`, 2, 12),
	)
	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("build index: %v (%s)", err, errOut.String())
	}

	out.Reset()
	if err := runIndex([]string{"--dir", dir, "--check"}, &out, &errOut); err != nil {
		t.Fatalf("check fresh index: %v (%s)", err, out.String())
	}
	if !strings.Contains(out.String(), "1 fresh, 0 stale, 0 missing, 0 untracked") {
		t.Fatalf("fresh check output = %q", out.String())
	}

	// Growing the segment must make --check fail with a rebuild hint.
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "queue.drop", `"len":7`, 2, 12),
		testLine(3000, "info", "http.request", `"path":"/b"`, 1, 11),
	)
	out.Reset()
	err := runIndex([]string{"--dir", dir, "--check"}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "needs rebuild") {
		t.Fatalf("stale check error = %v (out %q)", err, out.String())
	}
	if !strings.Contains(out.String(), "stale") || !strings.Contains(out.String(), path) {
		t.Fatalf("stale check output = %q", out.String())
	}

	out.Reset()
	err = runIndex([]string{"--dir", dir, "--check", "--json"}, &out, &errOut)
	if err == nil {
		t.Fatal("stale JSON check did not fail")
	}
	var payload struct {
		Fresh   int  `json:"fresh"`
		Stale   int  `json:"stale"`
		OK      bool `json:"ok"`
		Entries []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decode check JSON: %v\n%s", err, out.String())
	}
	if payload.OK || payload.Stale != 1 || len(payload.Entries) != 1 ||
		payload.Entries[0].Status != string(tracekit.IndexStale) {
		t.Fatalf("check JSON = %+v", payload)
	}
}

func TestIndexCheckDetectsUntrackedAndMissing(t *testing.T) {
	dir := t.TempDir()
	first := writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
	)
	gone := writeSeg(t, dir, "tracekit-2.ndjson",
		testLine(2000, "info", "queue.drop", `"len":7`, 2, 12),
	)
	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("build index: %v", err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	writeSeg(t, dir, "tracekit-3.ndjson",
		testLine(3000, "info", "http.request", `"path":"/c"`, 1, 10),
	)

	out.Reset()
	err := runIndex([]string{"--dir", dir, "--check", "--json"}, &out, &errOut)
	if err == nil {
		t.Fatal("check with missing/untracked entries did not fail")
	}
	var payload struct {
		Fresh     int  `json:"fresh"`
		Stale     int  `json:"stale"`
		Missing   int  `json:"missing"`
		Untracked int  `json:"untracked"`
		OK        bool `json:"ok"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decode check JSON: %v\n%s", err, out.String())
	}
	if payload.Fresh != 1 || payload.Missing != 1 || payload.Untracked != 1 || payload.OK {
		t.Fatalf("check JSON = %+v", payload)
	}
	if !strings.Contains(out.String(), first) {
		t.Fatalf("check JSON does not mention the fresh segment: %s", out.String())
	}
}

func TestIndexCheckErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runIndex([]string{"--dir", t.TempDir(), "--check"}, &out, &errOut); err == nil {
		t.Fatal("check without a cache did not fail")
	}
	out.Reset()
	if err := runIndex([]string{"--check"}, &out, &errOut); err == nil {
		t.Fatal("check without a source did not fail")
	}
}
