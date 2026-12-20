package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// buildTracekitBinary builds the real command so the tests exercise main,
// os.Exit and stream wiring instead of the run* helpers.
func buildTracekitBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, ".")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build .: %v\n%s", err, stderr.String())
	}
	return bin
}

type cliRun struct {
	code   int
	stdout string
	stderr string
}

func runTracekit(t *testing.T, bin string, args ...string) cliRun {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run %v: %v", args, err)
		}
		code = exit.ExitCode()
	}
	return cliRun{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// TestCLIExitCodeContract pins the user-facing exit codes and output streams:
// success (including empty results, help and version) is 0, data/usage/path
// failures are 1 with a "tracekit <cmd>:" prefix, and only a missing or unknown
// subcommand is 2. Errors never write stdout; help never writes stderr.
func TestCLIExitCodeContract(t *testing.T) {
	bin := buildTracekitBinary(t)
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1700000000123456789, "info", "ok", `"dur":1`, 1, 2))
	empty := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	badDir := t.TempDir()
	writeSeg(t, badDir, "bad.ndjson", `{"v":1,"ts_ns":1,"level":"info"`)

	cases := []struct {
		name      string
		args      []string
		code      int
		stdout    []string
		stderr    []string
		emptyOut  bool
		emptyErr  bool
		errorCase bool
	}{
		{
			name: "version", args: []string{"version"}, code: 0,
			stdout: []string{"tracekit "}, emptyErr: true,
		},
		{
			name: "help-subcommand", args: []string{"help"}, code: 0,
			stdout: []string{"Usage:", "tracekit query"}, emptyErr: true,
		},
		{
			name: "help-short-flag", args: []string{"-h"}, code: 0,
			stdout: []string{"Usage:"}, emptyErr: true,
		},
		{
			name: "help-long-flag", args: []string{"--help"}, code: 0,
			stdout: []string{"Usage:"}, emptyErr: true,
		},
		{
			name: "query-help", args: []string{"query", "--help"}, code: 0,
			stdout: []string{"tracekit query"}, emptyErr: true,
		},
		{
			name: "query-examples", args: []string{"query", "--examples"}, code: 0,
			stdout: []string{"tracekit query"}, emptyErr: true,
		},
		{
			name: "empty-dir-is-success", args: []string{"query", "--dir", empty}, code: 0,
			emptyOut: true, emptyErr: true,
		},
		{
			name: "match-is-success", args: []string{"query", "--dir", dir, "--limit", "1", "--format", "logfmt"}, code: 0,
			stdout: []string{"event=ok"}, emptyErr: true,
		},
		{
			name: "unknown-flag", args: []string{"query", "--evnt", "x"}, code: 1,
			stderr: []string{"tracekit query:", "unknown flag --evnt"}, errorCase: true,
		},
		{
			name: "missing-source", args: []string{"query"}, code: 1,
			stderr: []string{"tracekit query:", "provide --dir DIR or --file FILE"}, errorCase: true,
		},
		{
			name: "bad-format", args: []string{"query", "--dir", dir, "--format", "yaml"}, code: 1,
			stderr: []string{"tracekit query:", "--format: unknown"}, errorCase: true,
		},
		{
			name: "bad-level", args: []string{"query", "--dir", dir, "--level", "loud"}, code: 1,
			stderr: []string{"tracekit query:", "unknown level"}, errorCase: true,
		},
		{
			name: "bad-agg", args: []string{"query", "--dir", dir, "--agg", "median"}, code: 1,
			stderr: []string{"tracekit query:", "--agg: unknown"}, errorCase: true,
		},
		{
			name: "bad-stats-group", args: []string{"stats", "--dir", dir, "--by", "nope"}, code: 1,
			stderr: []string{"tracekit stats:", "unknown --by"}, errorCase: true,
		},
		{
			name: "tail-last-conflict", args: []string{"tail", "--dir", dir, "--last", "1m", "--since", "1h", "--follow=false"}, code: 1,
			stderr: []string{"tracekit tail:", "--last cannot be combined with --since or --until"}, errorCase: true,
		},
		{
			name: "query-missing-dir", args: []string{"query", "--dir", missing}, code: 1,
			stderr: []string{"tracekit query:", "--dir", "no such file"}, errorCase: true,
		},
		{
			name: "stats-missing-dir", args: []string{"stats", "--dir", missing}, code: 1,
			stderr: []string{"tracekit stats:", "--dir", "no such file"}, errorCase: true,
		},
		{
			name: "tail-missing-dir", args: []string{"tail", "--dir", missing, "--follow=false", "-n", "0"}, code: 1,
			stderr: []string{"tracekit tail:", "--dir", "no such file"}, errorCase: true,
		},
		{
			name: "bad-line", args: []string{"query", "--dir", badDir}, code: 1,
			stderr: []string{"tracekit query:", "bad.ndjson:"}, errorCase: true,
		},
		{
			name: "no-subcommand", args: nil, code: 2,
			stderr: []string{"Usage:"}, errorCase: true,
		},
		{
			name: "unknown-subcommand", args: []string{"bogus"}, code: 2,
			stderr: []string{"unknown command \"bogus\"", "Usage:"}, errorCase: true,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := runTracekit(t, bin, tc.args...)
			if got.code != tc.code {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s",
					got.code, tc.code, got.stdout, got.stderr)
			}
			for _, want := range tc.stdout {
				if !strings.Contains(got.stdout, want) {
					t.Errorf("stdout missing %q:\n%s", want, got.stdout)
				}
			}
			for _, want := range tc.stderr {
				if !strings.Contains(got.stderr, want) {
					t.Errorf("stderr missing %q:\n%s", want, got.stderr)
				}
			}
			if tc.emptyOut || tc.errorCase {
				if got.stdout != "" {
					t.Errorf("stdout = %q, want empty", got.stdout)
				}
			}
			if tc.emptyErr {
				if got.stderr != "" {
					t.Errorf("stderr = %q, want empty", got.stderr)
				}
			}
		})
	}
}

// TestCLIExitContractDocs keeps the published exit-code table aligned with the
// binary contract above.
func TestCLIExitContractDocs(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "docs", "api-reference", "cli.md"))
	if err != nil {
		t.Fatalf("read CLI reference: %v", err)
	}
	doc := string(body)
	for _, want := range []string{
		"## 0. 退出码与输出流",
		"| `0` | 正常结果与帮助写 stdout |",
		"| `1` | stderr，前缀 `tracekit <cmd>:` |",
		"| `2` | stderr，usage |",
		"`tracekit help`",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("docs/api-reference/cli.md does not document %q", want)
		}
	}
}
