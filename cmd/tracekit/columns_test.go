package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func csvHeader(t *testing.T, output string) []string {
	t.Helper()
	r := csv.NewReader(strings.NewReader(output))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v\n%s", err, output)
	}
	if len(rows) == 0 {
		t.Fatal("CSV output has no header")
	}
	return rows[0]
}

func TestQueryCSVColumnsMatchSDKAndOrder(t *testing.T) {
	dir := aggFixture(t)

	// Omitting --columns keeps the canonical header and byte-identical output.
	wantDefault, _, err := runQueryString(t, []string{"--dir", dir, "--format", "csv"}, "")
	if err != nil {
		t.Fatal(err)
	}
	full, _, err := runQueryString(t, []string{"--dir", dir, "--format", "csv", "--columns", "ts,ts_ns,level,event,trace,span,parent,kv"}, "")
	if err != nil {
		t.Fatalf("explicit full columns: %v", err)
	}
	if full != wantDefault {
		t.Fatalf("explicit full columns changed bytes:\n%s\nwant:\n%s", full, wantDefault)
	}

	cases := []struct {
		name string
		args []string
		cols []string
	}{
		{"ordered-subset", []string{"--format", "csv", "--columns", "event,level,kv"}, []string{"event", "level", "kv"}},
		{"repeatable-whitespace", []string{"--format", "csv", "--columns", " trace , ts ", "--columns", "event,kv"}, []string{"trace", "ts", "event", "kv"}},
		{"single-column", []string{"--format", "csv", "--columns", "parent"}, []string{"parent"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--dir", dir}, tc.args...)
			got, _, err := runQueryString(t, args, "")
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if header := csvHeader(t, got); strings.Join(header, ",") != strings.Join(tc.cols, ",") {
				t.Fatalf("header = %v, want %v", header, tc.cols)
			}

			// The CLI must stay byte-identical to the SDK encoder for the same
			// ordered column list.
			var sdk bytes.Buffer
			if _, err := tracekit.Export(&sdk, tracekit.QueryFilter{Dir: dir}, tracekit.ExportOptions{
				Format: tracekit.ExportCSV, Columns: tc.cols,
			}); err != nil {
				t.Fatalf("sdk export: %v", err)
			}
			if got != sdk.String() {
				t.Fatalf("CLI bytes differ from SDK:\n%s\nwant:\n%s", got, sdk.String())
			}

			if gzipOut, _, err := runQueryString(t, append(append([]string{}, args...), "--gzip"), ""); err != nil {
				t.Fatalf("query --gzip: %v", err)
			} else if string(gunzipBytes(t, []byte(gzipOut))) != sdk.String() {
				t.Fatalf("gzip payload differs from SDK bytes")
			}

			outPath := filepath.Join(t.TempDir(), "custom.csv")
			stdout, _, err := runQueryString(t, append(append([]string{}, args...), "--out", outPath), "")
			if err != nil {
				t.Fatalf("query --out: %v", err)
			}
			if stdout != "" {
				t.Fatalf("--out wrote to stdout: %q", stdout)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != sdk.String() {
				t.Fatalf("--out custom columns differ from SDK bytes")
			}
		})
	}

	// A filtered query keeps the same columns and only matching rows.
	filtered, _, err := runQueryString(t, []string{"--dir", dir, "--level", "warn", "--format", "csv", "--columns", "event,level"}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(filtered)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || strings.Join(rows[0], ",") != "event,level" || strings.Join(rows[1], ",") != "http.request,warn" {
		t.Fatalf("filtered custom CSV = %v", rows)
	}
}

func TestQueryCSVColumnsValidationFailsBeforeScan(t *testing.T) {
	dir := aggFixture(t)
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"requires-csv", []string{"--dir", missing, "--columns", "event"}, "requires --format csv"},
		{"requires-csv-explicit", []string{"--dir", missing, "--format", "jsonl", "--columns", "event"}, "requires --format csv"},
		{"unknown", []string{"--dir", missing, "--format", "csv", "--columns", "event,nope"}, `unknown column "nope"`},
		{"duplicate", []string{"--dir", missing, "--format", "csv", "--columns", "event,event"}, `duplicate column "event"`},
		{"empty", []string{"--dir", missing, "--format", "csv", "--columns", ""}, `unknown column ""`},
		{"agg-conflict", []string{"--dir", dir, "--agg", "count", "--format", "csv", "--columns", "event"}, "cannot be combined with --agg"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := runQueryString(t, tc.args, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if out != "" {
				t.Fatalf("stdout = %q, want empty", out)
			}
		})
	}

	// Validation runs before --out creates a temp/target file.
	target := filepath.Join(t.TempDir(), "never.csv")
	if out, _, err := runQueryString(t, []string{"--dir", dir, "--format", "csv", "--columns", "nope", "--out", target}, ""); err == nil {
		t.Fatal("invalid columns unexpectedly succeeded")
	} else if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid columns created --out target: %v", err)
	}
	assertNoOutTemps(t, target)
}

func TestBridgeQueryCSVColumnsMatchesQueryAndValidationBeforeDB(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")
	var syncOut, syncErr bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir, "--json"}, &syncOut, &syncErr); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, syncErr.String())
	}

	columnArgs := []string{"--format", "csv", "--columns", "event,level,kv"}
	wantOut, _, err := runQueryString(t, append([]string{"--dir", dir}, columnArgs...), "")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	var gotOut, errOut bytes.Buffer
	if err := runBridge(append([]string{"query", "--db", db}, columnArgs...), &gotOut, &errOut); err != nil {
		t.Fatalf("bridge query: %v (%s)", err, errOut.String())
	}
	if gotOut.String() != wantOut {
		t.Fatalf("bridge query custom CSV differs from query:\n%s\nwant:\n%s", gotOut.String(), wantOut)
	}
	if header := csvHeader(t, gotOut.String()); strings.Join(header, ",") != "event,level,kv" {
		t.Fatalf("header = %v", header)
	}

	// Repeatable/trimmed columns and --out produce the same bytes on the bridge.
	repeatArgs := []string{"--format", "csv", "--columns", " ts , event ", "--columns", "level"}
	gotOut.Reset()
	errOut.Reset()
	repeatPath := filepath.Join(t.TempDir(), "bridge-custom.csv")
	if err := runBridge(append([]string{"query", "--db", db, "--out", repeatPath}, repeatArgs...), &gotOut, &errOut); err != nil {
		t.Fatalf("bridge query --out: %v (%s)", err, errOut.String())
	}
	if gotOut.Len() != 0 {
		t.Fatalf("bridge --out wrote to stdout: %q", gotOut.String())
	}
	data, err := os.ReadFile(repeatPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "ts,event,level\n") {
		t.Fatalf("bridge --out custom header = %q", string(data))
	}

	root := t.TempDir()
	missing := filepath.Join(root, "missing.db")
	badCases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown", []string{"query", "--db", missing, "--format", "csv", "--columns", "nope"}, `unknown column "nope"`},
		{"requires-csv", []string{"query", "--db", missing, "--columns", "event"}, "requires --format csv"},
		{"duplicate", []string{"query", "--db", missing, "--format", "csv", "--columns", "event,event"}, `duplicate column "event"`},
		{"agg-conflict", []string{"query", "--db", db, "--agg", "count", "--format", "csv", "--columns", "event"}, "cannot be combined with --agg"},
		{"raw-conflict", []string{"query", "--db", missing, "--raw", "--columns", "event"}, "cannot be combined with --raw"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runBridge(tc.args, &out, &errOut)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", out.String())
			}
			if _, statErr := os.Stat(missing); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("invalid columns created database: %v", statErr)
			}
		})
	}
}

func TestColumnsHelpListsFlag(t *testing.T) {
	var buf bytes.Buffer
	writeQueryHelp(&buf)
	if !strings.Contains(buf.String(), "--columns LIST") {
		t.Fatal("query help missing --columns LIST")
	}
	buf.Reset()
	writeQueryExamples(&buf)
	if !strings.Contains(buf.String(), "--columns") {
		t.Fatal("query examples missing --columns")
	}
	buf.Reset()
	usage(&buf)
	if !strings.Contains(buf.String(), "--columns LIST") {
		t.Fatal("top-level usage missing --columns LIST")
	}
	buf.Reset()
	if err := runBridge([]string{"--help"}, &buf, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "--columns LIST") {
		t.Fatal("bridge help missing --columns LIST")
	}
}
