package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStatsOutMatchesStdout pins `stats --out` to the exact bytes written to
// stdout for both the text and JSON forms, including --by group rows, parent
// directory creation and temp cleanup.
func TestStatsOutMatchesStdout(t *testing.T) {
	dir := statsByFixture(t)
	cases := []struct {
		name string
		args []string
	}{
		{"text", []string{"--dir", dir}},
		{"text-by", []string{"--dir", dir, "--by", "kv:queue", "--top", "0"}},
		{"json", []string{"--dir", dir, "--json"}},
		{"json-by", []string{"--dir", dir, "--by", "parent", "--top", "0", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var wantOut, wantErr bytes.Buffer
			if err := runStats(tc.args, &wantOut, &wantErr); err != nil {
				t.Fatalf("stdout stats: %v (%s)", err, wantErr.String())
			}
			outPath := filepath.Join(t.TempDir(), "nested", "stats.out")
			args := append(append([]string{}, tc.args...), "--out", outPath)
			var gotOut, gotErr bytes.Buffer
			if err := runStats(args, &gotOut, &gotErr); err != nil {
				t.Fatalf("--out stats: %v (%s)", err, gotErr.String())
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

// TestStatsOutGzipFileAndStdout verifies --gzip on stats and bridge stats in
// file and stdout modes; the compressed payload must decompress to plain bytes.
func TestStatsOutGzipFileAndStdout(t *testing.T) {
	dir := statsByFixture(t)
	db := filepath.Join(t.TempDir(), "trace.db")
	var syncOut, syncErr bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &syncOut, &syncErr); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, syncErr.String())
	}

	cases := []struct {
		name string
		args []string
	}{
		{"stats-text", []string{"--dir", dir, "--by", "kv:queue", "--top", "0"}},
		{"stats-json", []string{"--dir", dir, "--json"}},
		{"bridge-stats-text", []string{"stats", "--db", db, "--by", "parent", "--top", "0"}},
		{"bridge-stats-json", []string{"stats", "--db", db, "--by", "kv:queue", "--top", "0", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := func(extra ...string) (string, string, error) {
				var out, errOut bytes.Buffer
				var err error
				if len(tc.args) > 0 && tc.args[0] == "stats" {
					err = runBridge(append(append([]string{}, tc.args...), extra...), &out, &errOut)
				} else {
					err = runStats(append(append([]string{}, tc.args...), extra...), &out, &errOut)
				}
				return out.String(), errOut.String(), err
			}
			plain, _, err := run()
			if err != nil {
				t.Fatalf("plain: %v", err)
			}
			outPath := filepath.Join(t.TempDir(), "nested", "stats.gz")
			got, errOut, err := run("--out", outPath, "--gzip")
			if err != nil {
				t.Fatalf("--out --gzip: %v (%s)", err, errOut)
			}
			if got != "" {
				t.Fatalf("--out wrote to stdout: %q", got)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
				t.Fatalf("--gzip output is not a gzip stream: % x", data[:minInt(len(data), 4)])
			}
			if decoded := string(gunzipBytes(t, data)); decoded != plain {
				t.Fatalf("file gzip payload differs from plain:\ngot:\n%s\nwant:\n%s", decoded, plain)
			}
			assertNoOutTemps(t, outPath)

			gzStdout, _, err := run("--gzip")
			if err != nil {
				t.Fatalf("--gzip stdout: %v", err)
			}
			if decoded := string(gunzipBytes(t, []byte(gzStdout))); decoded != plain {
				t.Fatalf("stdout gzip payload differs from plain:\ngot:\n%s\nwant:\n%s", decoded, plain)
			}
		})
	}
}

// TestStatsOutRefusesOverwriteAndPreservesTargetOnError covers overwrite
// refusal, --force replacement and atomic cleanup for both stats commands.
func TestStatsOutRefusesOverwriteAndPreservesTargetOnError(t *testing.T) {
	dir := statsByFixture(t)
	db := filepath.Join(t.TempDir(), "trace.db")
	var syncOut, syncErr bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &syncOut, &syncErr); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, syncErr.String())
	}

	for _, cmd := range []struct {
		name string
		base []string
		isBr bool
	}{
		{"stats", []string{"--dir", dir}, false},
		{"bridge-stats", []string{"stats", "--db", db}, true},
	} {
		t.Run(cmd.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "stats.out")
			if err := os.WriteFile(target, []byte("existing\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			run := func(extra ...string) (string, error) {
				var out, errOut bytes.Buffer
				var err error
				args := append(append([]string{}, cmd.base...), extra...)
				if cmd.isBr {
					err = runBridge(args, &out, &errOut)
				} else {
					err = runStats(args, &out, &errOut)
				}
				if err != nil {
					return "", err
				}
				return out.String(), nil
			}
			if _, err := run("--out", target); err == nil || !strings.Contains(err.Error(), "exists") {
				t.Fatalf("overwrite error = %v, want exists", err)
			}
			if data, _ := os.ReadFile(target); string(data) != "existing\n" {
				t.Fatalf("refused overwrite changed target: %q", data)
			}
			want, err := run()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := run("--out", target, "--force"); err != nil {
				t.Fatalf("--force: %v", err)
			}
			if data, _ := os.ReadFile(target); string(data) != want {
				t.Fatalf("--force output differs from stdout")
			}
		})
	}

	// A scan error must leave an existing target untouched, remove the temp,
	// and never create a fresh target.
	target := filepath.Join(t.TempDir(), "stats.out")
	badDir := t.TempDir()
	writeSeg(t, badDir, "tracekit-1.ndjson", "{not json")
	if err := os.WriteFile(target, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", badDir, "--out", target, "--force"}, &out, &errOut); err == nil {
		t.Fatal("corrupt input unexpectedly succeeded")
	}
	if data, _ := os.ReadFile(target); string(data) != "original\n" {
		t.Fatalf("failed --force run replaced target: %q", data)
	}
	assertNoOutTemps(t, target)

	newTarget := filepath.Join(t.TempDir(), "never.out")
	if err := runStats([]string{"--dir", badDir, "--out", newTarget}, &out, &errOut); err == nil {
		t.Fatal("corrupt input unexpectedly succeeded")
	}
	if _, err := os.Stat(newTarget); !os.IsNotExist(err) {
		t.Fatalf("failed run created target: %v", err)
	}
	assertNoOutTemps(t, newTarget)

	// Missing bridge database with --force leaves an existing target intact.
	missingDB := filepath.Join(t.TempDir(), "missing.db")
	if err := os.WriteFile(target, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runBridge([]string{"stats", "--db", missingDB, "--out", target, "--force"}, &out, &errOut); err == nil {
		t.Fatal("missing bridge db unexpectedly succeeded")
	}
	if data, _ := os.ReadFile(target); string(data) != "original\n" {
		t.Fatalf("failed bridge run replaced target: %q", data)
	}
	assertNoOutTemps(t, target)
}

// TestStatsOutValidationFailsBeforeScan checks bad output flag combinations
// fail early with empty stdout and empty stderr, before touching sources.
func TestStatsOutValidationFailsBeforeScan(t *testing.T) {
	dir := statsByFixture(t)
	db := filepath.Join(t.TempDir(), "trace.db")
	var syncOut, syncErr bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &syncOut, &syncErr); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, syncErr.String())
	}
	existing := filepath.Join(t.TempDir(), "exists.out")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	cases := []struct {
		name string
		args []string
		want string
		br   bool
	}{
		{"force-without-out", []string{"--dir", dir, "--force"}, "--force requires --out", false},
		{"blank-out", []string{"--dir", dir, "--out", "  "}, "must not be empty", false},
		{"dash-out", []string{"--dir", dir, "--out=-"}, "no --out for stdout", false},
		{"exists-before-source", []string{"--dir", missing, "--out", existing}, "exists", false},
		{"bridge-force-without-out", []string{"stats", "--db", db, "--force"}, "--force requires --out", true},
		{"bridge-blank-out", []string{"stats", "--db", db, "--out", "  "}, "must not be empty", true},
		{"bridge-dash-out", []string{"stats", "--db", db, "--out=-"}, "no --out for stdout", true},
		{"bridge-exists", []string{"stats", "--db", db, "--out", existing}, "exists", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			var err error
			if tc.br {
				err = runBridge(tc.args, &out, &errOut)
			} else {
				err = runStats(tc.args, &out, &errOut)
			}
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

// TestStatsOutHelpListsFlags pins the usage help for both stats surfaces.
func TestStatsOutHelpListsFlags(t *testing.T) {
	var usageOut bytes.Buffer
	usage(&usageOut)
	text := usageOut.String()
	statsSection := text[strings.Index(text, "Stats flags:"):]
	statsSection = statsSection[:strings.Index(statsSection, "Tail flags:")]
	for _, want := range []string{"--out FILE", "--gzip", "--force"} {
		if !strings.Contains(statsSection, want) {
			t.Fatalf("usage Stats flags missing %q:\n%s", want, statsSection)
		}
	}

	var helpOut, helpErr bytes.Buffer
	if err := runBridge([]string{"--help"}, &helpOut, &helpErr); err != nil {
		t.Fatalf("bridge --help: %v", err)
	}
	if !strings.Contains(helpOut.String(), "bridge stats --db FILE") ||
		!strings.Contains(helpOut.String(), "--out FILE") {
		t.Fatalf("bridge help missing stats output flags:\n%s", helpOut.String())
	}
	if !strings.Contains(helpOut.String(), "stats\naccepts the same --out/--gzip/--force flags") {
		t.Fatalf("bridge help missing stats output note:\n%s", helpOut.String())
	}

	var flagOut, flagErr bytes.Buffer
	if err := runStats([]string{"--help"}, &flagOut, &flagErr); err != nil {
		t.Fatalf("stats --help: %v", err)
	}
	for _, want := range []string{"-out", "-gzip", "-force"} {
		if !strings.Contains(flagErr.String(), want) {
			t.Fatalf("stats flag help missing %q:\n%s", want, flagErr.String())
		}
	}
}
