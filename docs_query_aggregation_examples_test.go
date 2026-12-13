package tracekit_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const aggregationExamplesDoc = "docs/query-aggregation-examples.md"

type aggregationExample struct {
	name  string
	line  string
	check func(t *testing.T, out string)
}

func aggregationExamples() []aggregationExample {
	return []aggregationExample{
		{
			name: "stats-event-top3",
			line: "./bin/tracekit stats --dir ./traces --by event --top 3",
			check: func(t *testing.T, out string) {
				t.Helper()
				for _, want := range []string{
					"events\t2000\n",
					"event\tcache.get=283 db.query=283 ext.call=283\n",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("stats output missing %q:\n%s", want, out)
					}
				}
			},
		},
		{
			name: "stats-level",
			line: "./bin/tracekit stats --dir ./traces --by level --top 4",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.Contains(out, "level\tinfo=1347 debug=566 warn=66 error=21\n") {
					t.Fatalf("unexpected level distribution:\n%s", out)
				}
			},
		},
		{
			name: "stats-trace-top5",
			line: "./bin/tracekit stats --dir ./traces --by trace --top 5",
			check: func(t *testing.T, out string) {
				t.Helper()
				if !strings.Contains(out, "trace\t") ||
					!strings.Contains(out, "0x9f00000000000017=8") {
					t.Fatalf("unexpected trace distribution:\n%s", out)
				}
			},
		},
		{
			name: "tail-http-5xx",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 4 --event 'http.request.done' --kv 'status>=500' --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 4 {
					t.Fatalf("tail 5xx lines = %d, want 4:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, `"status":500`) ||
						!strings.Contains(line, `"level":"error"`) {
						t.Fatalf("tail 5xx returned a non-5xx event:\n%s", line)
					}
				}
			},
		},
		{
			name: "tail-slow-db",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 4 --event 'db.query' --kv 'dur>=5ms' --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 4 {
					t.Fatalf("tail slow db lines = %d, want 4:\n%s", len(lines), out)
				}
				for _, line := range lines {
					var ev struct {
						Event string `json:"event"`
						KV    struct {
							Dur int64 `json:"dur"`
						} `json:"kv"`
					}
					if err := json.Unmarshal([]byte(line), &ev); err != nil {
						t.Fatalf("decode tail line: %v\n%s", err, line)
					}
					if ev.Event != "db.query" || ev.KV.Dur < 5_000_000 {
						t.Fatalf("tail slow db returned dur=%d event=%q", ev.KV.Dur, ev.Event)
					}
				}
			},
		},
		{
			name: "tail-level-error",
			line: "./bin/tracekit tail --dir ./traces -f=false -n 5 --level error --json",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 5 {
					t.Fatalf("tail error lines = %d, want 5:\n%s", len(lines), out)
				}
				for _, line := range lines {
					if !strings.Contains(line, `"level":"error"`) {
						t.Fatalf("tail --level error returned a lower level:\n%s", line)
					}
				}
			},
		},
		{
			name: "agg-p95-by-status",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg p95 --agg-field dur --group-by kv:status --top 5 --format text",
			check: exactOutput(strings.Join([]string{
				"p95 dur group=kv:status:404 = 39442169  events=12 samples=12 skipped=0",
				"p95 dur group=kv:status:500 = 35635444  events=11 samples=11 skipped=0",
				"p95 dur group=kv:status:200 = 33261873  events=260 samples=260 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "agg-error-by-event",
			line: "./bin/tracekit query --dir ./traces --level error --agg count --group-by event --top 10 --format text",
			check: exactOutput(strings.Join([]string{
				"count group=event:http.request.done = 11  events=11 samples=11 skipped=0",
				"count group=event:db.query = 6  events=6 samples=6 skipped=0",
				"count group=event:ext.call = 4  events=4 samples=4 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "agg-sum-bytes-csv",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg sum --agg-field bytes --group-by kv:status --format csv",
			check: exactOutput(strings.Join([]string{
				"agg,field,group_by,group,value,events,samples,skipped",
				"sum,bytes,kv:status,200,1029640,260,260,0",
				"sum,bytes,kv:status,500,54814,11,11,0",
				"sum,bytes,kv:status,404,39575,12,12,0",
				"",
			}, "\n")),
		},
		{
			name:  "agg-avg-by-table",
			line:  "./bin/tracekit query --dir ./traces --event 'db.query' --agg avg --agg-field dur --group-by kv:table --format text",
			check: exactOutput("avg dur group=kv:table:items = 6266658.989399293  events=283 samples=283 skipped=0\n"),
		},
		{
			name: "agg-count-by-svc",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg count --group-by kv:svc --top 5 --format text",
			check: exactOutput(strings.Join([]string{
				"count group=kv:svc:search = 75  events=75 samples=75 skipped=0",
				"count group=kv:svc:checkout = 74  events=74 samples=74 skipped=0",
				"count group=kv:svc:gateway = 68  events=68 samples=68 skipped=0",
				"count group=kv:svc:worker = 66  events=66 samples=66 skipped=0",
				"",
			}, "\n")),
		},
		{
			name:  "agg-count-db",
			line:  "./bin/tracekit query --dir ./traces --event 'db.query' --agg count --format text",
			check: exactOutput("count = 283  events=283 samples=283 skipped=0\n"),
		},
		{
			name: "agg-avg-by-event",
			line: "./bin/tracekit query --dir ./traces --agg avg --agg-field dur --group-by event --top 4 --format text",
			check: exactOutput(strings.Join([]string{
				"avg dur group=event:http.request.done = 22924273.017667845  events=283 samples=283 skipped=0",
				"avg dur group=event:ext.call = 9873161.392226148  events=283 samples=283 skipped=0",
				"avg dur group=event:db.query = 6266658.989399293  events=283 samples=283 skipped=0",
				"avg dur group=event:queue.retry = 3284919.5789473685  events=19 samples=19 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "export-events-csv-limit2",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --format csv --limit 2",
			check: func(t *testing.T, out string) {
				t.Helper()
				lines := nonEmptyExampleLines(out)
				if len(lines) != 3 {
					t.Fatalf("csv export lines = %d, want 3:\n%s", len(lines), out)
				}
				if lines[0] != "ts,ts_ns,level,event,trace,span,parent,kv" {
					t.Fatalf("csv export header = %q", lines[0])
				}
				for _, line := range lines[1:] {
					if !strings.Contains(line, ",http.request.done,") ||
						!strings.Contains(line, "status") {
						t.Fatalf("csv export row missing event/kv:\n%s", line)
					}
				}
			},
		},
		{
			name: "export-events-json-array-limit1",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --format json-array --limit 1",
			check: func(t *testing.T, out string) {
				t.Helper()
				var events []struct {
					Version int    `json:"v"`
					Event   string `json:"event"`
				}
				if err := json.Unmarshal([]byte(out), &events); err != nil {
					t.Fatalf("json-array export is not one document: %v\n%s", err, out)
				}
				if len(events) != 1 || events[0].Version != 1 ||
					events[0].Event != "http.request.done" {
					t.Fatalf("json-array export = %+v", events)
				}
			},
		},
	}
}

// TestDocsQueryAggregationExamples keeps the scenario page honest: every
// command is present verbatim, each of the three sections has at least two
// copyable examples, and all non-streaming commands run against the same
// deterministic dataset the page tells users to generate.
func TestDocsQueryAggregationExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI build and nested go run in -short mode")
	}
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(aggregationExamplesDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", aggregationExamplesDoc, err)
	}
	doc := string(body)
	normalized := unfoldDocCommands(doc)
	examples := aggregationExamples()

	for _, want := range []string{
		"go build -o ./bin/tracekit ./cmd/tracekit",
		"go run ./example/demo/seed -dir ./traces -events 2000 -seed 7",
		"scripts/verify-docs.sh",
		"go test . -run 'TestDocsQueryAggregationExamples' -v",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s does not show %q", aggregationExamplesDoc, want)
		}
	}

	// At least two copyable commands per command family.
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
			t.Errorf("%s has %d %s commands, want >= 2", aggregationExamplesDoc, counts[section], section)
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
			t.Errorf("%s does not show command %q", aggregationExamplesDoc, e.line)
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
		// Pipes need jq; follow loops need a running writer. The snapshots
		// above already cover the same syntax without external tools.
		if strings.ContainsAny(line, ">|\\") || !strings.Contains(line, "-f=false") &&
			strings.HasPrefix(line, "./bin/tracekit tail ") {
			continue
		}
		t.Errorf("%s:%d: runnable command is not covered by TestDocsQueryAggregationExamples: %s",
			aggregationExamplesDoc, i+1, line)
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
			e.check(t, string(out))
		})
	}
}

// TestDocsQueryAggregationExamplesLinks keeps the new page in the docsite
// graph: index, mkdocs nav, and the three query entry points must link it.
func TestDocsQueryAggregationExamplesLinks(t *testing.T) {
	root := repoRoot(t)
	checks := []struct {
		path string
		want string
	}{
		{"docs/index.md", "](query-aggregation-examples.md)"},
		{"mkdocs.yml", "query-aggregation-examples.md"},
		{"docs/query-examples.md", "](query-aggregation-examples.md)"},
		{"docs/query-stats-tail-agg.md", "](query-aggregation-examples.md)"},
		{"docs/query-cli-guide.md", "](query-aggregation-examples.md)"},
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

	// The aggregation page must keep a Python SDK counterpart next to the CLI
	// recipes, not only link to the SDK docs.
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(aggregationExamplesDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", aggregationExamplesDoc, err)
	}
	doc := string(body)
	for _, want := range []string{
		"Python SDK 对照",
		`Reader("./traces")`,
		"aggregate_groups(",
		"agg_results_to_csv(rows)",
		`min_level="error"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s does not contain Python counterpart %q", aggregationExamplesDoc, want)
		}
	}
}
