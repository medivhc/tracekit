package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTailOutMatchesStdoutForFormatsAndColumns pins tail --out snapshots to the
// exact bytes written to stdout across raw, jsonl, table, csv and custom
// columns, including parent directory creation and temp cleanup.
func TestTailOutMatchesStdoutForFormatsAndColumns(t *testing.T) {
	dir := aggFixture(t)
	cases := []struct {
		name string
		args []string
	}{
		{"raw", []string{"--format", "raw"}},
		{"jsonl", []string{"--format", "jsonl"}},
		{"table", []string{"--format", "table"}},
		{"csv-default", []string{"--format", "csv"}},
		{"csv-columns", []string{"--format", "csv", "--columns", "event,level,kv"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := []string{"--dir", dir, "--follow=false", "-n", "1000"}
			var wantOut, wantErr bytes.Buffer
			if err := runTailContext(context.Background(), append(append([]string{}, base...), tc.args...), &wantOut, &wantErr); err != nil {
				t.Fatalf("stdout tail: %v (%s)", err, wantErr.String())
			}
			outPath := filepath.Join(t.TempDir(), "nested", "tail.out")
			var gotOut, gotErr bytes.Buffer
			args := append(append([]string{}, base...), tc.args...)
			args = append(args, "--out", outPath)
			if err := runTailContext(context.Background(), args, &gotOut, &gotErr); err != nil {
				t.Fatalf("--out tail: %v (%s)", err, gotErr.String())
			}
			if gotOut.Len() != 0 {
				t.Fatalf("--out wrote to stdout: %q", gotOut.String())
			}
			if gotErr.String() != wantErr.String() {
				t.Fatalf("stderr with --out = %q, want %q", gotErr.String(), wantErr.String())
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("read --out: %v", err)
			}
			if string(data) != wantOut.String() {
				t.Fatalf("--out bytes differ from stdout:\nfile:\n%s\nstdout:\n%s", data, wantOut.String())
			}
			assertNoOutTemps(t, outPath)
		})
	}
}

// TestTailOutGzipFileAndStdout verifies tail --gzip in both file and stdout
// modes, with the file payload decompressing to the plain snapshot bytes.
func TestTailOutGzipFileAndStdout(t *testing.T) {
	dir := aggFixture(t)
	base := []string{"--dir", dir, "--follow=false", "-n", "100", "--format", "csv", "--columns", "event,level,ts_ns"}
	var plain bytes.Buffer
	if err := runTailContext(context.Background(), base, &plain, io.Discard); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(t.TempDir(), "tail.csv.gz")
	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(), append(append([]string{}, base...), "--out", outPath, "--gzip"), &out, &errOut); err != nil {
		t.Fatalf("tail --out --gzip: %v (%s)", err, errOut.String())
	}
	if out.Len() != 0 {
		t.Fatalf("--out wrote to stdout: %q", out.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		t.Fatalf("--gzip output is not a gzip stream: % x", data[:minInt(len(data), 4)])
	}
	if got := string(gunzipBytes(t, data)); got != plain.String() {
		t.Fatalf("file gzip payload differs from plain stdout:\ngot:\n%s\nwant:\n%s", got, plain.String())
	}
	assertNoOutTemps(t, outPath)

	var gzOut, gzErr bytes.Buffer
	if err := runTailContext(context.Background(), append(append([]string{}, base...), "--gzip"), &gzOut, &gzErr); err != nil {
		t.Fatalf("tail --gzip stdout: %v (%s)", err, gzErr.String())
	}
	if got := string(gunzipBytes(t, gzOut.Bytes())); got != plain.String() {
		t.Fatalf("stdout gzip payload differs from plain stdout:\ngot:\n%s\nwant:\n%s", got, plain.String())
	}
}

// TestTailOutRefusesOverwriteAndPreservesTargetOnError covers refusal, --force
// replacement, and atomic cleanup when source validation fails.
func TestTailOutRefusesOverwriteAndPreservesTargetOnError(t *testing.T) {
	dir := aggFixture(t)
	target := filepath.Join(t.TempDir(), "tail.out")
	if err := os.WriteFile(target, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	err := runTailContext(context.Background(), []string{"--dir", dir, "--follow=false", "-n", "100", "--out", target}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("overwrite error = %v, want exists", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "existing\n" {
		t.Fatalf("refused overwrite changed target: %q", data)
	}

	var want bytes.Buffer
	if err := runTailContext(context.Background(), []string{"--dir", dir, "--follow=false", "-n", "100"}, &want, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := runTailContext(context.Background(), []string{"--dir", dir, "--follow=false", "-n", "100", "--out", target, "--force"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("--force: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != want.String() {
		t.Fatalf("--force output differs from stdout")
	}

	// A missing source must fail before the temp file is created and leave an
	// existing target untouched even with --force.
	if err := os.WriteFile(target, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if err := runTailContext(context.Background(), []string{"--dir", missing, "--follow=false", "--out", target, "--force"}, io.Discard, io.Discard); err == nil {
		t.Fatal("missing source unexpectedly succeeded")
	}
	if data, _ := os.ReadFile(target); string(data) != "original\n" {
		t.Fatalf("failed --force run replaced target: %q", data)
	}
	assertNoOutTemps(t, target)

	newTarget := filepath.Join(t.TempDir(), "never.out")
	if err := runTailContext(context.Background(), []string{"--dir", missing, "--follow=false", "--out", newTarget}, io.Discard, io.Discard); err == nil {
		t.Fatal("missing source unexpectedly succeeded")
	}
	if _, err := os.Stat(newTarget); !os.IsNotExist(err) {
		t.Fatalf("failed run created target: %v", err)
	}
	assertNoOutTemps(t, newTarget)
}

// TestTailOutValidationFailsBeforeOutput checks that bad --out/--gzip/--force
// combinations fail before writing a header, scanning sources, or touching
// the target path.
func TestTailOutValidationFailsBeforeOutput(t *testing.T) {
	dir := aggFixture(t)
	existing := filepath.Join(t.TempDir(), "exists.out")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"force-without-out", []string{"--dir", dir, "--follow=false", "--force"}, "--force requires --out"},
		{"blank-out", []string{"--dir", dir, "--follow=false", "--out", "  "}, "must not be empty"},
		{"dash-out", []string{"--dir", dir, "--follow=false", "--out=-"}, "no --out for stdout"},
		{"exists-before-source", []string{"--dir", missing, "--follow=false", "--out", existing}, "exists"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runTailContext(context.Background(), tc.args, &out, &errOut)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", out.String())
			}
			if errOut.Len() != 0 {
				t.Fatalf("stderr = %q, want empty before main prefix", errOut.String())
			}
		})
	}
}

// TestTailOutFollowCommitsOnCleanStop proves follow mode streams into the temp
// file while running and publishes it atomically on context cancellation,
// with no duplicate CSV header and no leftover temp file.
func TestTailOutFollowCommitsOnCleanStop(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "first", `"n":1`, 1, 1),
	)
	outPath := filepath.Join(t.TempDir(), "tail-follow.csv")
	var errOut syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{
			"--dir", dir, "--format", "csv", "--columns", "event,level",
			"-n", "1", "--interval", "10ms", "--out", outPath,
		}, io.Discard, &errOut)
	}()
	waitFor(t, 2*time.Second, func() bool {
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(outPath), "."+filepath.Base(outPath)+".tmp-*"))
		if len(matches) != 1 {
			return false
		}
		data, err := os.ReadFile(matches[0])
		return err == nil && strings.Contains(string(data), "first,info")
	})
	appendFile(t, dir+"/tracekit-1.ndjson",
		testLine(2000, "warn", "appended", `"n":2`, 1, 2))
	waitFor(t, 2*time.Second, func() bool {
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(outPath), "."+filepath.Base(outPath)+".tmp-*"))
		if len(matches) != 1 {
			return false
		}
		data, err := os.ReadFile(matches[0])
		return err == nil && strings.Contains(string(data), "appended,warn")
	})
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("target published before clean stop: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v (%s)", err, errOut.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read committed output: %v", err)
	}
	lines := nonEmptyLines(string(data))
	if len(lines) != 3 {
		t.Fatalf("committed CSV lines = %d, want header + 2 rows:\n%s", len(lines), data)
	}
	if lines[0] != "event,level" || lines[1] != "first,info" || lines[2] != "appended,warn" {
		t.Fatalf("committed CSV = %v", lines)
	}
	if n := strings.Count(string(data), "event,level\n"); n != 1 {
		t.Fatalf("CSV header count = %d, want 1:\n%s", n, data)
	}
	assertNoOutTemps(t, outPath)
}

// TestTailOutFollowGzipCommitsOnCleanStop exercises gzip streaming during
// follow: Flush must make compressed progress visible in the temp file while
// the final Commit writes a valid gzip footer before publishing.
func TestTailOutFollowGzipCommitsOnCleanStop(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "first", `"n":1`, 1, 1),
	)
	outPath := filepath.Join(t.TempDir(), "tail-follow.ndjson.gz")
	var errOut syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{
			"--dir", dir, "--format", "jsonl", "-n", "1",
			"--interval", "10ms", "--out", outPath, "--gzip",
		}, io.Discard, &errOut)
	}()
	waitFor(t, 2*time.Second, func() bool {
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(outPath), "."+filepath.Base(outPath)+".tmp-*"))
		if len(matches) != 1 {
			return false
		}
		info, err := os.Stat(matches[0])
		return err == nil && info.Size() > 10
	})
	appendFile(t, dir+"/tracekit-1.ndjson",
		testLine(2000, "warn", "appended", `"n":2`, 1, 2))
	// Let at least one poll flush the appended row into the gzip stream.
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v (%s)", err, errOut.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read committed gzip output: %v", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read committed gzip: %v", err)
	}
	_ = zr.Close()
	lines := nonEmptyLines(string(plain))
	if len(lines) != 2 || !strings.Contains(lines[0], `"event":"first"`) || !strings.Contains(lines[1], `"event":"appended"`) {
		t.Fatalf("committed gzip lines = %v, want first + appended", lines)
	}
	assertNoOutTemps(t, outPath)
}

// TestTailOutHelpListsFlags checks top-level usage and tail --help advertise
// the shared output flags.
func TestTailOutHelpListsFlags(t *testing.T) {
	var buf bytes.Buffer
	usage(&buf)
	text := buf.String()
	for _, want := range []string{"--out FILE", "--gzip", "--force"} {
		if !strings.Contains(text, want) {
			t.Fatalf("top-level usage missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "snapshot commits on exit") {
		t.Fatalf("top-level usage missing tail --out semantics:\n%s", text)
	}
	buf.Reset()
	var helpOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{"--help"}, &helpOut, &buf); err != nil {
		t.Fatalf("tail --help: %v", err)
	}
	help := buf.String()
	for _, want := range []string{"-out", "-gzip", "-force"} {
		if !strings.Contains(help, want) {
			t.Fatalf("tail --help missing %q:\n%s", want, help)
		}
	}
}
