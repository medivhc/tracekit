package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func readDataset(t *testing.T, dir string) (files []string, lines []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	return files, lines
}

func TestGenerateDatasetDecodesAndRolls(t *testing.T) {
	dir := t.TempDir()
	ds, err := generateDataset(dir, 300_000, 100<<10)
	if err != nil {
		t.Fatal(err)
	}
	if ds.bytes < 300_000 {
		t.Fatalf("bytes = %d, want >= 300000", ds.bytes)
	}
	if ds.segments < 3 {
		t.Fatalf("segments = %d, want >= 3 with 100KiB limit", ds.segments)
	}
	files, lines := readDataset(t, dir)
	if len(files) != ds.segments {
		t.Fatalf("files = %d, segments = %d", len(files), ds.segments)
	}
	if len(lines) != ds.events {
		t.Fatalf("lines = %d, events = %d", len(lines), ds.events)
	}

	names := map[string]int{}
	levels := map[string]int{}
	var httpWithStatus bool
	for _, line := range lines {
		ev, err := tracekit.DecodeLine([]byte(line))
		if err != nil {
			t.Fatalf("decode %q: %v", line[:min(len(line), 80)], err)
		}
		names[ev.Name]++
		levels[ev.Level.String()]++
		if ev.Name == "http.request" {
			if _, ok := ev.KV["status"]; ok {
				httpWithStatus = true
			}
		}
	}
	for _, want := range []string{"http.request", "queue.drop", "db.query"} {
		if names[want] == 0 {
			t.Fatalf("event %q missing from %v", want, names)
		}
	}
	if !httpWithStatus {
		t.Fatal("http.request rows are missing status")
	}
	for _, want := range []string{"info", "warn", "error"} {
		if levels[want] == 0 {
			t.Fatalf("level %q missing from %v", want, levels)
		}
	}
	if levels["info"] <= levels["warn"] || levels["info"] <= levels["error"] {
		t.Fatalf("level mix not realistic: %v", levels)
	}
}

func TestGenerateDatasetReplacesStaleSegments(t *testing.T) {
	dir := t.TempDir()
	first, err := generateDataset(dir, 300_000, 100<<10)
	if err != nil {
		t.Fatal(err)
	}
	if first.segments < 3 {
		t.Fatalf("setup segments = %d, want >= 3", first.segments)
	}
	second, err := generateDataset(dir, 80_000, segmentBytes)
	if err != nil {
		t.Fatal(err)
	}
	files, lines := readDataset(t, dir)
	if len(files) != second.segments {
		t.Fatalf("files = %d after regeneration, want %d", len(files), second.segments)
	}
	if len(lines) != second.events {
		t.Fatalf("lines = %d after regeneration, want %d", len(lines), second.events)
	}
}

func TestGenerateDatasetKeepsForeignSegments(t *testing.T) {
	dir := t.TempDir()
	foreign := filepath.Join(dir, "tracekit-1700000000000000000-000000.ndjson")
	if err := os.WriteFile(foreign, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generateDataset(dir, 10_000, segmentBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("unrelated segment was removed: %v", err)
	}
}

func TestBridgeScenariosCoverStatsRawAndPlaceholders(t *testing.T) {
	scenarios := bridgeScenarios("2026-12-12T00:00:00Z")
	if len(scenarios) < 17 {
		t.Fatalf("bridge scenarios = %d, want comprehensive coverage", len(scenarios))
	}
	names := map[string]bool{}
	stats, raw, formats := 0, 0, map[string]int{}
	for _, sc := range scenarios {
		if names[sc.name] {
			t.Fatalf("duplicate bridge scenario %q", sc.name)
		}
		names[sc.name] = true
		args := expandFlags(sc.flags, "/data", "/work/trace.db")
		if len(args) < 2 || args[0] != "--db" || args[1] != "/work/trace.db" {
			t.Fatalf("%s args = %v, want --db placeholder expanded first", sc.name, args)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "%DIR%") || strings.Contains(joined, "%DB%") {
			t.Fatalf("%s left placeholder unexpanded: %v", sc.name, args)
		}
		hasStats := strings.Contains(joined, "--stats")
		if hasStats != strings.Contains(sc.name, "--stats") {
			t.Fatalf("%s stats flag mismatch: %v", sc.name, args)
		}
		if hasStats {
			stats++
		}
		if strings.Contains(joined, "--raw") {
			raw++
		}
		if i := strings.Index(joined, "--format "); i >= 0 {
			format := strings.Fields(joined[i:])[1]
			formats[format]++
		}
	}
	if stats == 0 || raw == 0 {
		t.Fatalf("bridge scenarios stats=%d raw=%d, want both covered", stats, raw)
	}
	if !names["all"] || !names["all --stats"] || !names["limit-100"] ||
		!names["limit-100 --stats"] || !names["raw-1000 --stats"] {
		t.Fatalf("missing expected bridge scenarios: %v", names)
	}
	for _, format := range []string{"json-array", "csv", "text", "table", "logfmt"} {
		if formats[format] == 0 {
			t.Fatalf("bridge scenarios missing --format %s: %v", format, formats)
		}
	}
	if !names["format-table-1000 --stats"] {
		t.Fatalf("missing formatted --stats bridge scenario: %v", names)
	}
}

func TestGenerateDatasetDeterministic(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if _, err := generateDataset(a, 200_000, segmentBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := generateDataset(b, 200_000, segmentBytes); err != nil {
		t.Fatal(err)
	}
	fa, la := readDataset(t, a)
	fb, lb := readDataset(t, b)
	if len(fa) != len(fb) || len(la) != len(lb) {
		t.Fatalf("shape differs: %d/%d files, %d/%d lines", len(fa), len(fb), len(la), len(lb))
	}
	for i := range la {
		if la[i] != lb[i] {
			t.Fatalf("line %d differs:\n%s\n%s", i, la[i], lb[i])
		}
	}
	if filepath.Base(fa[0]) != filepath.Base(fb[0]) {
		t.Fatalf("segment names differ: %s vs %s", fa[0], fb[0])
	}
}

func TestStatsScenariosCoverIndexAndPlaceholders(t *testing.T) {
	scenarios := statsScenarios("2026-12-12T00:01:00Z")
	if len(scenarios) < 8 {
		t.Fatalf("stats scenarios = %d, want indexed/plain pairs", len(scenarios))
	}
	names := map[string]bool{}
	for _, sc := range scenarios {
		if names[sc.name] {
			t.Fatalf("duplicate stats scenario %q", sc.name)
		}
		names[sc.name] = true
		args := expandFlags(sc.flags, "/data", "/unused.db")
		if len(args) < 2 || args[0] != "--dir" || args[1] != "/data" {
			t.Fatalf("%s args = %v, want --dir placeholder expanded first", sc.name, args)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "%DIR%") || strings.Contains(joined, "%DB%") {
			t.Fatalf("%s left placeholder unexpanded: %v", sc.name, args)
		}
		indexed := strings.Contains(joined, "--index auto")
		if indexed != strings.HasSuffix(sc.name, " --index auto") {
			t.Fatalf("%s index flag mismatch: %v", sc.name, args)
		}
		if indexed && !names[strings.TrimSuffix(sc.name, " --index auto")] {
			t.Fatalf("%s has no plain counterpart in %v", sc.name, names)
		}
	}
	for _, want := range []string{"all", "all --index auto", "event-glob", "by-event-json", "recent-window", "recent-window --index auto"} {
		if !names[want] {
			t.Fatalf("missing stats scenario %q in %v", want, names)
		}
	}
}
