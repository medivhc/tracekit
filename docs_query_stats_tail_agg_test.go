package tracekit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const commandExamplesDoc = "docs/query-stats-tail-agg.md"

// commandExample is one documented command that can run to completion without
// a pipe, redirect, or follow loop.
type commandExample struct {
	name  string
	line  string
	check func(t *testing.T, out string)
}

func commandExamples() []commandExample {
	return []commandExample{
		{
			name: "stats-by-event",
			line: "./bin/tracekit stats --dir ./traces --by event --top 5",
			check: func(t *testing.T, out string) {
				t.Helper()
				for _, want := range []string{
					"events\t2000\n",
					"event\tcache.get=283 db.query=283 ext.call=283 http.request.done=283 http.request.start=283\n",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("stats output missing %q:\n%s", want, out)
					}
				}
			},
		},
		{
			name: "stats-by-level",
			line: "./bin/tracekit stats --dir ./traces --by level --last 1h --top 3",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.Contains(out, "level\tinfo=1347 debug=566 warn=66 error=21\n") {
					t.Fatalf("unexpected level distribution:\n%s", out)
				}
			},
		},
		{
			name: "stats-by-span",
			line: "./bin/tracekit stats --dir ./traces --event 'db.query' --by span --top 10",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.Contains(out, "span\t") {
					t.Fatalf("stats --by span has no span row:\n%s", out)
				}
			},
		},
		{
			name: "stats-by-parent",
			line: "./bin/tracekit stats --dir ./traces --by parent --top 5",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.Contains(out, "parent\t0=") {
					t.Fatalf("stats --by parent has no parent row:\n%s", out)
				}
			},
		},
		{
			name: "stats-by-kv-queue",
			line: "./bin/tracekit stats --dir ./traces --by kv:queue --top 5",
			check: func(t *testing.T, out string) {
				t.Helper()
				for _, want := range []string{
					"events\t2000\n",
					"kv:queue\t(missing)=1415 inbound=220 outbound=189 retry=176\n",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("stats --by kv:queue missing %q:\n%s", want, out)
					}
				}
			},
		},
		{
			name: "tail-warn-snapshot",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 5 --level warn --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 5 {
					t.Fatalf("tail snapshot lines = %d, want 5:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, `"level":"warn"`) &&
						!strings.Contains(line, `"level":"error"`) &&
						!strings.Contains(line, `"level":"fatal"`) {
						t.Fatalf("tail --level warn returned a lower level:\n%s", line)
					}
				}
			},
		},
		{
			name: "tail-queue-snapshot",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 3 --event 'queue.*' --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 3 {
					t.Fatalf("tail snapshot lines = %d, want 3:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, `"event":"queue.`) {
						t.Fatalf("tail --event queue.* returned %s", line)
					}
				}
			},
		},
		{
			name: "tail-queue-table",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 3 --event 'queue.*' --format table",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 4 || !strings.HasPrefix(lines[0], "TIME") {
					t.Fatalf("tail table lines = %d, want header + 3 rows:\n%s", len(lines), out)
				}
				for _, line := range lines[1:] {
					if !strings.Contains(line, "queue.") {
						t.Fatalf("tail --event queue.* returned %s", line)
					}
				}
			},
		},
		{
			name: "tail-warn-logfmt",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 2 --level warn --format logfmt",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 2 {
					t.Fatalf("tail logfmt lines = %d, want 2:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, " level=warn ") &&
						!strings.Contains(line, " level=error ") &&
						!strings.Contains(line, " level=fatal ") {
						t.Fatalf("tail --level warn returned lower level: %s", line)
					}
					if !strings.Contains(line, "ts=") || !strings.Contains(line, " event=") {
						t.Fatalf("tail logfmt missing fields: %s", line)
					}
				}
			},
		},
		{
			name: "tail-last-warn-snapshot",
			line: "./bin/tracekit tail --dir ./traces --last 1h --level warn -n 5 -f=false --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 5 {
					t.Fatalf("tail --last snapshot lines = %d, want 5:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, `"level":"warn"`) &&
						!strings.Contains(line, `"level":"error"`) &&
						!strings.Contains(line, `"level":"fatal"`) {
						t.Fatalf("tail --last --level warn returned a lower level:\n%s", line)
					}
				}
			},
		},
		{
			name: "tail-last-queue-snapshot",
			line: "./bin/tracekit tail --dir ./traces --last 10m -n 3 --event 'queue.*' -f=false --format logfmt",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 3 {
					t.Fatalf("tail --last queue snapshot lines = %d, want 3:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, " event=queue.") {
						t.Fatalf("tail --last --event queue.* returned %s", line)
					}
				}
			},
		},
		{
			name:  "agg-p95",
			line:  "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg p95 --agg-field dur --format text",
			check: exactOutput("p95 dur = 33481966  events=283 samples=283 skipped=0\n"),
		},
		{
			name:  "agg-avg",
			line:  "./bin/tracekit query --dir ./traces --event 'db.query' --agg avg --agg-field dur --format logfmt",
			check: exactOutput("agg=avg field=dur value=6266658.989399293 events=283 samples=283 skipped=0\n"),
		},
		{
			name:  "agg-sum",
			line:  "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg sum --agg-field bytes --format text",
			check: exactOutput("sum bytes = 1124029  events=283 samples=283 skipped=0\n"),
		},
		{
			name: "agg-count-level",
			line: "./bin/tracekit query --dir ./traces --agg count --group-by level --top 3 --format text",
			check: exactOutput(strings.Join([]string{
				"count group=level:info = 1347  events=1347 samples=1347 skipped=0",
				"count group=level:debug = 566  events=566 samples=566 skipped=0",
				"count group=level:warn = 66  events=66 samples=66 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "agg-error-by-event",
			line: "./bin/tracekit query --dir ./traces --level error --agg count --group-by event --top 10 --format text",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.HasPrefix(out, "count group=event:") {
					t.Fatalf("unexpected error count:\n%s", out)
				}
			},
		},
	}
}

func exactOutput(want string) func(*testing.T, string) {
	return func(t *testing.T, out string) {
		t.Helper()
		if out != want {
			t.Fatalf("stdout:\n--- got ---\n%s\n--- want ---\n%s", out, want)
		}
	}
}

func nonEmptyExampleLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// unfoldDocCommands joins backslash-continued command lines so the page can
// wrap long commands for readability while the test still matches and executes
// one logical command string.
func unfoldDocCommands(doc string) string {
	return regexp.MustCompile(`[ \t]*\\\n[ \t]*`).ReplaceAllString(doc, " ")
}

// TestDocsQueryCommandExamples guards the stats/tail/agg page: every command is
// present verbatim, each section has enough copyable examples, and the
// non-streaming commands run against the deterministic demo dataset.
func TestDocsQueryCommandExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI build and nested go run in -short mode")
	}
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(commandExamplesDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", commandExamplesDoc, err)
	}
	doc := string(body)
	normalized := unfoldDocCommands(doc)
	examples := commandExamples()

	for _, want := range []string{
		"go build -o ./bin/tracekit ./cmd/tracekit",
		"go run ./example/demo/seed -dir ./traces -events 2000 -seed 7",
		"scripts/verify-docs.sh",
		"go test . -run 'TestDocsQueryCommandExamples' -v",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s does not show %q", commandExamplesDoc, want)
		}
	}

	// The page must keep at least two copyable commands in each section.
	counts := map[string]int{}
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "./bin/tracekit stats "):
			counts["stats"]++
		case strings.HasPrefix(line, "./bin/tracekit tail ") && strings.Contains(line, "-f=false"):
			counts["tail-snapshot"]++
		case strings.HasPrefix(line, "./bin/tracekit query ") && strings.Contains(line, "--agg"):
			counts["agg"]++
		}
	}
	for _, section := range []string{"stats", "tail-snapshot", "agg"} {
		if counts[section] < 2 {
			t.Errorf("%s has %d %s commands, want >= 2", commandExamplesDoc, counts[section], section)
		}
	}

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go binary not on PATH")
	}
	work := t.TempDir()
	traces := filepath.Join(work, "traces")
	seed := exec.Command(goBin, "run", "./example/demo/seed", "-dir", traces, "-events", "2000", "-seed", "7")
	seed.Dir = root
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatalf("go run ./example/demo/seed: %v\n%s", err, out)
	}

	binDir := filepath.Join(work, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command(goBin, "build", "-o", bin, "./cmd/tracekit")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/tracekit: %v\n%s", err, out)
	}

	covered := make(map[string]bool, len(examples))
	for _, e := range examples {
		covered[e.line] = true
		if !strings.Contains(normalized, e.line) {
			t.Errorf("%s does not show command %q", commandExamplesDoc, e.line)
		}
	}
	for i, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "./bin/tracekit stats ") &&
			!strings.HasPrefix(line, "./bin/tracekit tail ") &&
			!strings.HasPrefix(line, "./bin/tracekit query ") {
			continue
		}
		if covered[line] {
			continue
		}
		// Pipes, redirects and follow loops are documented but need external
		// tools or a running writer; the checked commands cover their syntax.
		if strings.ContainsAny(line, ">|\\") || !strings.Contains(line, "-f=false") &&
			strings.HasPrefix(line, "./bin/tracekit tail ") {
			continue
		}
		t.Errorf("%s:%d: runnable command is not covered by TestDocsQueryCommandExamples: %s",
			commandExamplesDoc, i+1, line)
	}

	for _, e := range examples {
		e := e
		t.Run(e.name, func(t *testing.T) {
			args := splitDocCommand(e.line)
			if len(args) < 2 || args[0] != "./bin/tracekit" {
				t.Fatalf("bad documented command %q", e.line)
			}
			cmd := exec.Command(bin, args[1:]...)
			cmd.Dir = work
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v\n%s", e.line, err, stderr.String())
			}
			if e.check != nil {
				e.check(t, string(out))
			}
		})
	}
}

// TestDocsQueryCommandExamplesLinks keeps the page reachable from the docs
// index, the query example index, and the CLI guide.
func TestDocsQueryCommandExamplesLinks(t *testing.T) {
	root := repoRoot(t)
	checks := []struct {
		path string
		want string
	}{
		{"docs/index.md", "](query-stats-tail-agg.md)"},
		{"docs/query-examples.md", "](query-stats-tail-agg.md)"},
		{"docs/query-cli-guide.md", "](query-stats-tail-agg.md)"},
	}
	for _, c := range checks {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.path)))
		if err != nil {
			t.Fatalf("read %s: %v", c.path, err)
		}
		if !strings.Contains(string(body), c.want) {
			t.Errorf("%s does not contain %q", c.path, c.want)
		}
	}
}
