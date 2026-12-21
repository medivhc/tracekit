package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

// TestTailCSVMatchesQueryAndSDK pins tail --format csv (snapshot) to the same
// bytes as query --format csv and the shared SDK export encoder, including
// the default header, custom/reordered columns, filtering and -n truncation.
func TestTailCSVMatchesQueryAndSDK(t *testing.T) {
	dir := aggFixture(t)
	helper := aggFixture(t)
	cases := []struct {
		name      string
		tailArgs  []string
		queryArgs []string
		columns   []string
		minWarn   bool
	}{
		{
			name:      "default-header",
			tailArgs:  []string{"--format", "csv"},
			queryArgs: []string{"--format", "csv"},
		},
		{
			name:      "ordered-subset",
			tailArgs:  []string{"--format", "csv", "--columns", "event,level,kv"},
			queryArgs: []string{"--format", "csv", "--columns", "event,level,kv"},
			columns:   []string{"event", "level", "kv"},
		},
		{
			name:      "repeat-trim-single",
			tailArgs:  []string{"--format", "CSV", "--columns", " ts , trace ", "--columns", "event,level"},
			queryArgs: []string{"--format", "csv", "--columns", " ts , trace ", "--columns", "event,level"},
			columns:   []string{"ts", "trace", "event", "level"},
		},
		{
			name:      "filtered",
			tailArgs:  []string{"--level", "warn", "--format", "csv", "--columns", "event,level,ts_ns"},
			queryArgs: []string{"--level", "warn", "--format", "csv", "--columns", "event,level,ts_ns"},
			columns:   []string{"event", "level", "ts_ns"},
			minWarn:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--dir", dir, "--follow=false", "-n", "1000"}, tc.tailArgs...)
			if err := runTailContext(context.Background(), args, &out, &errOut); err != nil {
				t.Fatalf("tail: %v (%s)", err, errOut.String())
			}
			want, _, err := runQueryString(t, append([]string{"--dir", helper}, tc.queryArgs...), "")
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if out.String() != want {
				t.Fatalf("tail CSV differs from query:\ntail:\n%s\nquery:\n%s", out.String(), want)
			}

			var sdk bytes.Buffer
			filter := tracekit.QueryFilter{Dir: helper}
			if tc.minWarn {
				warn := tracekit.LevelWarn
				filter.MinLevel = &warn
			}
			if _, err := tracekit.Export(&sdk, filter, tracekit.ExportOptions{
				Format: tracekit.ExportCSV, Columns: tc.columns,
			}); err != nil {
				t.Fatalf("sdk export: %v", err)
			}
			if out.String() != sdk.String() {
				t.Fatalf("tail CSV differs from SDK:\ntail:\n%s\nsdk:\n%s", out.String(), sdk.String())
			}
			if tc.columns == nil {
				wantHeader := "ts,ts_ns,level,event,trace,span,parent,kv"
				if got := csvHeader(t, out.String()); strings.Join(got, ",") != wantHeader {
					t.Fatalf("default header = %v, want %s", got, wantHeader)
				}
			} else if got := csvHeader(t, out.String()); strings.Join(got, ",") != strings.Join(tc.columns, ",") {
				t.Fatalf("header = %v, want %v", got, tc.columns)
			}
		})
	}

	// -n truncates to the most recent matching rows but still emits exactly
	// one header, matching the tail ring behavior for the other formats.
	t.Run("last-n", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if err := runTailContext(context.Background(), []string{
			"--dir", dir, "--follow=false", "-n", "2",
			"--format", "csv", "--columns", "event,level,ts_ns",
		}, &out, &errOut); err != nil {
			t.Fatalf("tail -n 2: %v (%s)", err, errOut.String())
		}
		lines := nonEmptyLines(out.String())
		if len(lines) != 3 {
			t.Fatalf("tail -n 2 CSV lines = %d, want header + 2 rows:\n%s", len(lines), out.String())
		}
		if lines[0] != "event,level,ts_ns" {
			t.Fatalf("header = %q", lines[0])
		}
		if !strings.Contains(lines[1], ",4000") || !strings.Contains(lines[2], ",5000") {
			t.Fatalf("-n 2 rows = %v, want ts_ns 4000 and 5000", lines[1:])
		}
	})
}

// TestTailCSVFollowWritesHeaderOnce proves a following tail streams CSV rows
// after a single header and keeps writing appended events as rows.
func TestTailCSVFollowWritesHeaderOnce(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "first", `"n":1`, 1, 1),
	)
	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{
			"--dir", dir, "--format", "csv", "--columns", "event,level",
			"-n", "1", "--interval", "10ms",
		}, &out, io.Discard)
	}()
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), "first,info") })
	appendFile(t, dir+"/tracekit-1.ndjson",
		testLine(2000, "warn", "appended", `"n":2`, 1, 2))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), "appended,warn") })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 3 {
		t.Fatalf("CSV lines = %d, want header + 2 rows:\n%s", len(lines), out.String())
	}
	if lines[0] != "event,level" {
		t.Fatalf("header = %q, want event,level", lines[0])
	}
	if lines[1] != "first,info" || lines[2] != "appended,warn" {
		t.Fatalf("rows = %v", lines[1:])
	}
	if n := strings.Count(out.String(), "event,level\n"); n != 1 {
		t.Fatalf("CSV header count = %d, want 1:\n%s", n, out.String())
	}
}

// TestTailCSVColumnsValidationFailsBeforeOutput verifies that invalid column
// selections and format combinations fail before any header, snapshot or
// source error is emitted.
func TestTailCSVColumnsValidationFailsBeforeOutput(t *testing.T) {
	dir := aggFixture(t)
	missing := dir + "/does-not-exist"
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"requires-csv-default", []string{"--dir", dir, "--follow=false", "--columns", "event"}, "requires --format csv"},
		{"requires-csv-explicit", []string{"--dir", dir, "--follow=false", "--format", "jsonl", "--columns", "event"}, "requires --format csv"},
		{"unknown", []string{"--dir", missing, "--follow=false", "--format", "csv", "--columns", "event,nope"}, `unknown column "nope"`},
		{"duplicate", []string{"--dir", dir, "--follow=false", "--format", "csv", "--columns", "event,event"}, `duplicate column "event"`},
		{"empty", []string{"--dir", dir, "--follow=false", "--format", "csv", "--columns", ""}, `unknown column ""`},
		{"json-array-still-rejected", []string{"--dir", dir, "--follow=false", "--format", "json-array"}, "unknown"},
		{"json-conflict", []string{"--dir", dir, "--follow=false", "--json", "--format", "csv"}, "--json cannot be combined"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runTailContext(context.Background(), tc.args, &out, &errOut)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty (no CSV header)", out.String())
			}
			if errOut.Len() != 0 {
				t.Fatalf("stderr = %q, want empty before main prefix", errOut.String())
			}
		})
	}
}

// TestTailCSVHelpListsFlag checks the top-level usage and tail flag help
// advertise the streaming CSV format and column selection.
func TestTailCSVHelpListsFlag(t *testing.T) {
	var buf bytes.Buffer
	usage(&buf)
	text := buf.String()
	if !strings.Contains(text, "raw (default) | jsonl | csv | text | table | logfmt") {
		t.Fatalf("top-level usage missing tail csv format:\n%s", text)
	}
	if !strings.Contains(text, "--columns LIST     CSV columns in order") {
		t.Fatalf("top-level usage missing tail --columns:\n%s", text)
	}
	buf.Reset()
	var helpOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{"--help"}, &helpOut, &buf); err != nil {
		t.Fatalf("tail --help: %v", err)
	}
	help := buf.String()
	if !strings.Contains(help, "raw|jsonl|csv|text|table|logfmt") {
		t.Fatalf("tail --help missing csv format:\n%s", help)
	}
	if !strings.Contains(help, "CSV columns") {
		t.Fatalf("tail --help missing --columns help:\n%s", help)
	}
}
