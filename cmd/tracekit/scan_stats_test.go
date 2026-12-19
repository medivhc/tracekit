package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// decodeQueryStats parses the single JSON line written by "query --stats" and
// requires the exact public key set, so adding/renaming a counter is caught.
func decodeQueryStats(t *testing.T, errOut string) map[string]int64 {
	t.Helper()
	lines := nonEmptyLines(errOut)
	if len(lines) != 1 {
		t.Fatalf("stderr stats lines = %d, want exactly 1:\n%s", len(lines), errOut)
	}
	var got map[string]int64
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("decode --stats JSON %q: %v", lines[0], err)
	}
	wantKeys := []string{"files", "index_skipped", "lines", "bad_lines", "skipped", "matched"}
	if len(got) != len(wantKeys) {
		t.Fatalf("--stats keys = %v, want %v", got, wantKeys)
	}
	for _, key := range wantKeys {
		if _, ok := got[key]; !ok {
			t.Fatalf("--stats missing key %q: %v", key, got)
		}
	}
	return got
}

func assertQueryStats(t *testing.T, got, want map[string]int64) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("--stats = %v, want %v", got, want)
	}
}

func TestQueryStatsFileScanKeepsStdoutUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "a.ndjson",
		testLine(1000, "info", "queue.enqueue", `"len":1`, 1, 1),
		"",
		testLine(2000, "warn", "queue.drop", `"len":2`, 1, 2),
	)
	writeSeg(t, dir, "b.ndjson",
		testLine(3000, "info", "http.done", `"status":200`, 2, 3),
	)
	base := []string{"--dir", dir, "--event", "queue.*", "--format", "jsonl"}
	plain, plainErr, err := runQueryString(t, base, "")
	if err != nil {
		t.Fatalf("plain query: %v (%s)", err, plainErr)
	}
	withStats, statsErr, err := runQueryString(t, append(append([]string{}, base...), "--stats"), "")
	if err != nil {
		t.Fatalf("query --stats: %v (%s)", err, statsErr)
	}
	if withStats != plain {
		t.Fatalf("--stats changed stdout:\nplain:\n%s\nwith stats:\n%s", plain, withStats)
	}
	assertQueryStats(t, decodeQueryStats(t, statsErr), map[string]int64{
		"files": 2, "index_skipped": 0, "lines": 3,
		"bad_lines": 0, "skipped": 0, "matched": 2,
	})
}

func TestQueryStatsBadLinesSkipBadAndStrictError(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "bad.ndjson",
		testLine(1000, "info", "queue.one", ``, 1, 1),
		"not json",
		testLine(2000, "info", "queue.two", ``, 1, 2),
		"",
	)

	// SkipBad consumes and counts the corrupt line, then keeps matching.
	out, errOut, err := runQueryString(t,
		[]string{"--dir", dir, "--event", "queue.*", "--skip-bad", "--stats"}, "")
	if err != nil {
		t.Fatalf("query --stats --skip-bad: %v (%s)", err, errOut)
	}
	if got := nonEmptyLines(out); len(got) != 2 {
		t.Fatalf("--skip-bad stdout lines = %d, want 2: %q", len(got), out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 1, "index_skipped": 0, "lines": 3,
		"bad_lines": 1, "skipped": 1, "matched": 2,
	})

	// Strict mode still fails on the corrupt line, but the counters observed
	// before the error are emitted so partial progress is diagnosable.
	// Buffered stdout is not flushed on a strict scan error; stats still reports
	// what the scanner observed before failing.
	out, errOut, err = runQueryString(t,
		[]string{"--dir", dir, "--event", "queue.*", "--stats"}, "")
	if err == nil || !strings.Contains(err.Error(), "bad.ndjson:2") {
		t.Fatalf("strict query error = %v, want bad.ndjson:2", err)
	}
	if out != "" {
		t.Fatalf("strict query stdout = %q, want empty (unflushed buffer)", out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 1, "index_skipped": 0, "lines": 2,
		"bad_lines": 1, "skipped": 0, "matched": 1,
	})
}

func TestQueryStatsStdinCountsAndLimit(t *testing.T) {
	input := strings.Join([]string{
		testLine(1000, "info", "queue.one", ``, 1, 1),
		"",
		"not json",
		testLine(2000, "info", "queue.two", ``, 1, 2),
	}, "\n") // final line has no newline and must still be decoded
	out, errOut, err := runQueryString(t,
		[]string{"-", "--event", "queue.*", "--skip-bad", "--stats"}, input)
	if err != nil {
		t.Fatalf("stdin query --stats: %v (%s)", err, errOut)
	}
	if got := nonEmptyLines(out); len(got) != 2 {
		t.Fatalf("stdin --skip-bad stdout lines = %d, want 2: %q", len(got), out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 3,
		"bad_lines": 1, "skipped": 1, "matched": 2,
	})

	// --limit stops stdin scanning at the same point as the SDK/core scanner.
	out, errOut, err = runQueryString(t,
		[]string{"-", "--limit", "1", "--stats"},
		testLine(1000, "info", "one", ``, 1, 1)+"\n"+
			testLine(2000, "info", "two", ``, 1, 2)+"\n")
	if err != nil {
		t.Fatalf("stdin query --limit --stats: %v (%s)", err, errOut)
	}
	if got := nonEmptyLines(out); len(got) != 1 {
		t.Fatalf("stdin --limit stdout lines = %d, want 1: %q", len(got), out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 1,
		"bad_lines": 0, "skipped": 0, "matched": 1,
	})

	// Strict stdin errors surface only the consumed prefix; no stdout is written.
	out, errOut, err = runQueryString(t, []string{"-", "--stats"}, "not json\n")
	if err == nil || !strings.Contains(err.Error(), "stdin:1") {
		t.Fatalf("stdin strict error = %v, want stdin:1", err)
	}
	if out != "" {
		t.Fatalf("stdin strict stdout = %q, want empty", out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 1,
		"bad_lines": 1, "skipped": 0, "matched": 0,
	})
}

func TestQueryStatsCoversAggregateAndIndexedScans(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "a.ndjson",
		testLine(1000, "info", "queue.one", `"dur":1000000`, 1, 1),
		testLine(2000, "warn", "queue.two", `"dur":3000000`, 1, 2),
	)
	writeSeg(t, dir, "b.ndjson",
		testLine(3000, "info", "http.done", `"dur":9000000,"status":200`, 2, 3),
	)

	// Aggregate mode uses the same scan counters and still keeps stdout pure.
	base := []string{"--dir", dir, "--agg", "avg", "--agg-field", "dur", "--format", "csv"}
	plain, plainErr, err := runQueryString(t, base, "")
	if err != nil {
		t.Fatalf("aggregate: %v (%s)", err, plainErr)
	}
	withStats, statsErr, err := runQueryString(t, append(append([]string{}, base...), "--stats"), "")
	if err != nil {
		t.Fatalf("aggregate --stats: %v (%s)", err, statsErr)
	}
	if withStats != plain {
		t.Fatalf("--stats changed aggregate stdout:\nplain:\n%s\nwith stats:\n%s", plain, withStats)
	}
	assertQueryStats(t, decodeQueryStats(t, statsErr), map[string]int64{
		"files": 2, "index_skipped": 0, "lines": 3,
		"bad_lines": 0, "skipped": 0, "matched": 3,
	})

	// A segment index that eliminates b.ndjson is reflected in both counters.
	var indexOut, indexErr bytes.Buffer
	if err := runIndex([]string{"--dir", dir}, &indexOut, &indexErr); err != nil {
		t.Fatalf("runIndex: %v (%s)", err, indexErr.String())
	}
	out, errOut, err := runQueryString(t,
		[]string{"--dir", dir, "--index", "auto", "--event", "queue.*", "--stats"}, "")
	if err != nil {
		t.Fatalf("indexed query --stats: %v (%s)", err, errOut)
	}
	if got := nonEmptyLines(out); len(got) != 2 {
		t.Fatalf("indexed query stdout lines = %d, want 2: %q", len(got), out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 1, "index_skipped": 1, "lines": 2,
		"bad_lines": 0, "skipped": 0, "matched": 2,
	})
}

func TestQueryStatsEmptyDirAndPreScanErrors(t *testing.T) {
	empty := t.TempDir()
	out, errOut, err := runQueryString(t, []string{"--dir", empty, "--stats"}, "")
	if err != nil {
		t.Fatalf("empty dir --stats: %v (%s)", err, errOut)
	}
	if out != "" {
		t.Fatalf("empty dir stdout = %q, want empty", out)
	}
	assertQueryStats(t, decodeQueryStats(t, errOut), map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 0,
		"bad_lines": 0, "skipped": 0, "matched": 0,
	})

	// Validation failures happen before a scan exists, so no stats line is
	// emitted; stdout and stderr stay empty as usual.
	for _, args := range [][]string{
		{"--dir", empty, "--level", "loud", "--stats"},
		{"--dir", empty, "--format", "yaml", "--stats"},
		{"--stats"},
	} {
		out, errOut, err := runQueryString(t, args, "")
		if err == nil {
			t.Fatalf("runQuery(%v) accepted, want error", args)
		}
		if out != "" || errOut != "" {
			t.Fatalf("runQuery(%v) wrote out=%q err=%q, want both empty", args, out, errOut)
		}
	}
}

func TestQueryStatsHelpAndExamples(t *testing.T) {
	help, errOut, err := runQueryString(t, []string{"--help"}, "")
	if err != nil {
		t.Fatalf("--help: %v (%s)", err, errOut)
	}
	for _, want := range []string{"--stats", "stderr", "bad_lines", "index_skipped"} {
		if !strings.Contains(help, want) {
			t.Errorf("query --help missing %q:\n%s", want, help)
		}
	}
	examples, errOut, err := runQueryString(t, []string{"--examples"}, "")
	if err != nil {
		t.Fatalf("--examples: %v (%s)", err, errOut)
	}
	if !strings.Contains(examples, "--stats") {
		t.Errorf("query --examples missing --stats:\n%s", examples)
	}
}
