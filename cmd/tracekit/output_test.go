package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gunzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read gzip: %v", err)
	}
	return out
}

func assertNoOutTemps(t *testing.T, path string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary output files left behind: %v", matches)
	}
}

func TestQueryOutMatchesStdoutForFormatsAndAgg(t *testing.T) {
	dir := aggFixture(t)
	cases := []struct {
		name string
		args []string
	}{
		{"jsonl", []string{"--dir", dir}},
		{"json-array", []string{"--dir", dir, "--format", "json-array"}},
		{"table-filtered", []string{"--dir", dir, "--event", "http.*", "--level", "warn", "--format", "table"}},
		{"agg-csv", []string{"--dir", dir, "--agg", "sum", "--group-by", "event", "--format", "csv"}},
		{"agg-jsonl", []string{"--dir", dir, "--agg", "count", "--group-by", "level"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantOut, wantErr, err := runQueryString(t, tc.args, "")
			if err != nil {
				t.Fatalf("stdout query: %v (%s)", err, wantErr)
			}
			outPath := filepath.Join(t.TempDir(), "nested", "result.dat")
			args := append(append([]string{}, tc.args...), "--out", outPath)
			gotOut, gotErr, err := runQueryString(t, args, "")
			if err != nil {
				t.Fatalf("--out query: %v (%s)", err, gotErr)
			}
			if gotOut != "" {
				t.Fatalf("--out wrote to stdout: %q", gotOut)
			}
			if gotErr != wantErr {
				t.Fatalf("stderr with --out = %q, want %q", gotErr, wantErr)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("read --out: %v", err)
			}
			if string(data) != wantOut {
				t.Fatalf("--out bytes differ from stdout:\nfile:\n%s\nstdout:\n%s", data, wantOut)
			}
			assertNoOutTemps(t, outPath)
		})
	}
}

func TestQueryOutGzipFileAndStdout(t *testing.T) {
	dir := aggFixture(t)
	args := []string{"--dir", dir, "--format", "json-array"}
	plain, _, err := runQueryString(t, args, "")
	if err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(t.TempDir(), "events.ndjson.gz")
	_, errOut, err := runQueryString(t, append(append([]string{}, args...), "--out", outPath, "--gzip"), "")
	if err != nil {
		t.Fatalf("--out --gzip: %v (%s)", err, errOut)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		t.Fatalf("--gzip output is not a gzip stream: % x", data[:minInt(len(data), 4)])
	}
	if got := string(gunzipBytes(t, data)); got != plain {
		t.Fatalf("file gzip payload differs from plain stdout:\n%s\nwant:\n%s", got, plain)
	}
	assertNoOutTemps(t, outPath)

	// --gzip without --out also compresses stdout, useful for shell pipelines.
	gzStdout, _, err := runQueryString(t, append(append([]string{}, args...), "--gzip"), "")
	if err != nil {
		t.Fatalf("--gzip stdout: %v", err)
	}
	if got := string(gunzipBytes(t, []byte(gzStdout))); got != plain {
		t.Fatalf("stdout gzip payload differs from plain stdout:\n%s\nwant:\n%s", got, plain)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestQueryOutRefusesOverwriteAndPreservesTargetOnError(t *testing.T) {
	dir := aggFixture(t)
	target := filepath.Join(t.TempDir(), "out.ndjson")
	if err := os.WriteFile(target, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runQueryString(t, []string{"--dir", dir, "--out", target}, ""); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("overwrite error = %v, want exists", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "existing\n" {
		t.Fatalf("refused overwrite changed target: %q", data)
	}
	wantOut, _, err := runQueryString(t, []string{"--dir", dir}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runQueryString(t, []string{"--dir", dir, "--out", target, "--force"}, ""); err != nil {
		t.Fatalf("--force: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != wantOut {
		t.Fatalf("--force output differs from stdout")
	}

	// A scan error must leave an existing target untouched and remove the temp.
	badDir := t.TempDir()
	writeSeg(t, badDir, "tracekit-1.ndjson", "{not json")
	if err := os.WriteFile(target, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runQueryString(t, []string{"--dir", badDir, "--out", target, "--force"}, ""); err == nil {
		t.Fatal("corrupt input unexpectedly succeeded")
	}
	if data, _ := os.ReadFile(target); string(data) != "original\n" {
		t.Fatalf("failed --force run replaced target: %q", data)
	}
	assertNoOutTemps(t, target)

	newTarget := filepath.Join(t.TempDir(), "never.ndjson")
	if _, _, err := runQueryString(t, []string{"--dir", badDir, "--out", newTarget}, ""); err == nil {
		t.Fatal("corrupt input unexpectedly succeeded")
	}
	if _, err := os.Stat(newTarget); !os.IsNotExist(err) {
		t.Fatalf("failed run created target: %v", err)
	}
	assertNoOutTemps(t, newTarget)
}

func TestQueryOutValidationFailsBeforeScan(t *testing.T) {
	dir := aggFixture(t)
	target := filepath.Join(t.TempDir(), "exists.ndjson")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Existing output is rejected before a missing source is reported.
	if _, _, err := runQueryString(t, []string{"--out", target}, ""); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("error = %v, want --out exists", err)
	}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--force"}, "--force requires --out"},
		{[]string{"--dir", dir, "--out", "  "}, "must not be empty"},
		{[]string{"--dir", dir, "--out=-"}, "no --out for stdout"},
	}
	for _, tc := range cases {
		if _, _, err := runQueryString(t, tc.args, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("args %v error = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestQueryOutKeepsStatsOnStderr(t *testing.T) {
	dir := aggFixture(t)
	target := filepath.Join(t.TempDir(), "filtered.ndjson")
	stdout, stderr, err := runQueryString(t, []string{
		"--dir", dir, "--event", "http.*", "--format", "jsonl", "--stats", "--out", target,
	}, "")
	if err != nil {
		t.Fatalf("query --out --stats: %v (%s)", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("--out wrote to stdout: %q", stdout)
	}
	wantOut, _, err := runQueryString(t, []string{"--dir", dir, "--event", "http.*", "--format", "jsonl"}, "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != wantOut {
		t.Fatalf("--out bytes differ from stdout")
	}
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"matched":5`) {
		t.Fatalf("--stats stderr = %q, want one JSON counter line with matched=5", stderr)
	}
}

func TestQueryOutHelpListsFlags(t *testing.T) {
	var buf bytes.Buffer
	writeQueryHelp(&buf)
	for _, want := range []string{"--out FILE", "--gzip", "--force", "atomically"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("query help missing %q", want)
		}
	}
}

func seedBridgeForOutput(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}
	return db
}

func TestBridgeQueryOutMatchesStdoutAndGzip(t *testing.T) {
	db := seedBridgeForOutput(t)
	cases := []struct {
		name string
		args []string
	}{
		{"jsonl", []string{"query", "--db", db, "--event", "http.*"}},
		{"table", []string{"query", "--db", db, "--format", "table"}},
		{"agg-csv", []string{"query", "--db", db, "--agg", "sum", "--agg-field", "dur", "--group-by", "event", "--format", "csv"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var wantOut, wantErr, out, errOut bytes.Buffer
			if err := runBridge(tc.args, &wantOut, &wantErr); err != nil {
				t.Fatalf("stdout bridge query: %v (%s)", err, wantErr.String())
			}
			outPath := filepath.Join(t.TempDir(), "bridge.out")
			args := append(append([]string{}, tc.args...), "--out", outPath)
			if err := runBridge(args, &out, &errOut); err != nil {
				t.Fatalf("--out bridge query: %v (%s)", err, errOut.String())
			}
			if out.Len() != 0 {
				t.Fatalf("--out wrote to stdout: %q", out.String())
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != wantOut.String() {
				t.Fatalf("--out bytes differ from stdout:\n%s\nwant:\n%s", data, wantOut.String())
			}

			gzPath := filepath.Join(t.TempDir(), "bridge.out.gz")
			argsGz := append(append([]string{}, tc.args...), "--out", gzPath, "--gzip")
			out.Reset()
			errOut.Reset()
			if err := runBridge(argsGz, &out, &errOut); err != nil {
				t.Fatalf("--out --gzip bridge query: %v (%s)", err, errOut.String())
			}
			gzData, err := os.ReadFile(gzPath)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(gunzipBytes(t, gzData)); got != wantOut.String() {
				t.Fatalf("gzip payload differs from stdout:\n%s\nwant:\n%s", got, wantOut.String())
			}
		})
	}
}

func TestBridgeQueryOutValidationBeforeOpeningDB(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "missing.db")
	target := filepath.Join(root, "exists.out")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	err := runBridge([]string{"query", "--db", db, "--out", target}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("error = %v, want --out exists", err)
	}
	if _, statErr := os.Stat(db); !os.IsNotExist(statErr) {
		t.Fatalf("invalid --out created database: %v", statErr)
	}
	out.Reset()
	errOut.Reset()
	err = runBridge([]string{"query", "--db", db, "--force"}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--force requires --out") {
		t.Fatalf("error = %v, want --force requires --out", err)
	}
	if _, statErr := os.Stat(db); !os.IsNotExist(statErr) {
		t.Fatalf("invalid --force created database: %v", statErr)
	}
}
