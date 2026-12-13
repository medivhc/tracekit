package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// TestT35ReleaseStatsTailExport pins the release regression surface that the
// Go/Python SDKs share with the CLI: stats counts, tail snapshot filters and
// the three export formats. The Python side of T-35 exercises the same
// commands against Python-written segments in
// sdk/python/tests/test_release_regression.py and scripts/verify-python-sdk.sh.
func TestT35ReleaseStatsTailExport(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "t35.one", `"phase":"import"`, 1, 10),
		testLine(2000, "warn", "t35.two", `"attempt":2`, 1, 11),
		testLine(3000, "error", "other.event", `"status":500`, 1, 12),
		testLine(4000, "info", "t35.three", `"phase":"done"`, 2, 13),
	)

	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("runStats: %v (%s)", err, errOut.String())
	}
	var stats struct {
		Events       int            `json:"events"`
		Segments     int            `json:"segments"`
		Levels       map[string]int `json:"levels"`
		EventsByName map[string]int `json:"events_by_name"`
	}
	if err := json.Unmarshal(out.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v\n%s", err, out.String())
	}
	if stats.Events != 4 || stats.Segments != 1 {
		t.Fatalf("stats events/segments = %d/%d, want 4/1", stats.Events, stats.Segments)
	}
	if stats.Levels["warn"] != 1 || stats.Levels["error"] != 1 {
		t.Fatalf("stats levels = %v", stats.Levels)
	}
	if stats.EventsByName["t35.two"] != 1 || stats.EventsByName["other.event"] != 1 {
		t.Fatalf("stats events_by_name = %v", stats.EventsByName)
	}

	out.Reset()
	errOut.Reset()
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--follow=false", "--event", "t35.*", "-n", "10"},
		&out, &errOut); err != nil {
		t.Fatalf("runTail: %v (%s)", err, errOut.String())
	}
	tailNames := make([]string, 0, 3)
	for _, line := range nonEmptyLines(out.String()) {
		var event struct {
			Name string `json:"event"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode tail line %q: %v", line, err)
		}
		tailNames = append(tailNames, event.Name)
	}
	if got, want := strings.Join(tailNames, ","), "t35.one,t35.two,t35.three"; got != want {
		t.Fatalf("tail names = %q, want %q", got, want)
	}

	for _, format := range []string{"jsonl", "json-array", "csv"} {
		t.Run(format, func(t *testing.T) {
			got, stderr, err := runQueryString(t, []string{
				"--dir", dir, "--event", "t35.*", "--format", format,
			}, "")
			if err != nil {
				t.Fatalf("runQuery %s: %v (%s)", format, err, stderr)
			}
			if !strings.Contains(got, "t35.one") || !strings.Contains(got, "t35.three") {
				t.Fatalf("%s export lost events:\n%s", format, got)
			}
			if strings.Contains(got, "other.event") {
				t.Fatalf("%s export leaked a filtered event:\n%s", format, got)
			}
			if format == "jsonl" && len(nonEmptyLines(got)) != 3 {
				t.Fatalf("jsonl rows = %d, want 3:\n%s", len(nonEmptyLines(got)), got)
			}
			if format == "csv" && !strings.HasPrefix(got, "ts,ts_ns,level,event") {
				t.Fatalf("csv header missing:\n%s", got)
			}
		})
	}
}

// TestT35ReleaseErrorPaths covers the CLI failures a release smoke test must
// keep visible: missing sources, invalid export/aggregate options and a corrupt
// segment all fail closed with a command-prefixed error instead of partial
// output.
func TestT35ReleaseErrorPaths(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", missing}, &out, &errOut); err == nil ||
		!strings.Contains(err.Error(), "--dir") {
		t.Fatalf("stats missing --dir = %v", err)
	}
	if err := runTailContext(context.Background(),
		[]string{"--dir", missing, "--follow=false", "-n", "0"}, &out, &errOut); err == nil ||
		!strings.Contains(err.Error(), "--dir") {
		t.Fatalf("tail missing --dir = %v", err)
	}

	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "t35.one", `"dur":1`, 1, 10),
	)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing-query-dir", []string{"--dir", missing}, "--dir"},
		{"bad-format", []string{"--dir", dir, "--format", "yaml"}, "unknown"},
		{"bad-agg", []string{"--dir", dir, "--agg", "median"}, "--agg"},
		{"bad-stats-group", []string{"--dir", dir, "--by", "nope"}, "--by"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "bad-stats-group" {
				var statsOut, statsErr bytes.Buffer
				err := runStats(tc.args, &statsOut, &statsErr)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("%v = %v, want %q", tc.args, err, tc.want)
				}
				return
			}
			_, _, err := runQueryString(t, tc.args, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v = %v, want %q", tc.args, err, tc.want)
			}
		})
	}

	badDir := t.TempDir()
	writeSeg(t, badDir, "bad.ndjson", `{"v":1,"ts_ns":1,"level":"info"`)
	_, _, err := runQueryString(t, []string{"--dir", badDir}, "")
	if err == nil || !strings.Contains(err.Error(), "bad.ndjson") {
		t.Fatalf("bad segment = %v, want bad.ndjson context", err)
	}
}
