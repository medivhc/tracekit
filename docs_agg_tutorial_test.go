package tracekit_test

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const aggTutorialDoc = "docs/aggregation-export-tutorial.md"

// tutorialQuery is one command printed in the tutorial. want is the exact
// stdout (without the trailing newline); check handles outputs that contain a
// timestamp or an abbreviated payload.
type tutorialQuery struct {
	name  string
	line  string
	want  string
	check func(t *testing.T, out string)
}

func aggregationTutorialQueries() []tutorialQuery {
	return []tutorialQuery{
		{
			name: "count-all",
			line: "./bin/tracekit query --dir ./traces-agg --agg count --format text",
			want: "count = 200  events=200 samples=200 skipped=0",
		},
		{
			name: "count-by-event",
			line: "./bin/tracekit query --dir ./traces-agg --agg count --group-by event --top 3 --format text",
			want: strings.Join([]string{
				"count group=event:http.request.end = 120  events=120 samples=120 skipped=0",
				"count group=event:db.query = 40  events=40 samples=40 skipped=0",
				"count group=event:queue.enqueue = 40  events=40 samples=40 skipped=0",
			}, "\n"),
		},
		{
			name: "count-by-level-jsonl",
			line: "./bin/tracekit query --dir ./traces-agg --agg count --group-by level --format jsonl",
			want: strings.Join([]string{
				`{"agg":"count","field":"","group_by":"level","group":"info","events":166,"samples":166,"skipped":0,"value":166}`,
				`{"agg":"count","field":"","group_by":"level","group":"warn","events":16,"samples":16,"skipped":0,"value":16}`,
				`{"agg":"count","field":"","group_by":"level","group":"debug","events":14,"samples":14,"skipped":0,"value":14}`,
				`{"agg":"count","field":"","group_by":"level","group":"error","events":4,"samples":4,"skipped":0,"value":4}`,
			}, "\n"),
		},
		{
			name: "count-by-kv-missing",
			line: "./bin/tracekit query --dir ./traces-agg --agg count --group-by kv:table --format text",
			want: strings.Join([]string{
				"count group=kv:table:(missing) = 160  events=160 samples=160 skipped=0",
				"count group=kv:table:items = 20  events=20 samples=20 skipped=0",
				"count group=kv:table:orders = 20  events=20 samples=20 skipped=0",
			}, "\n"),
		},
		{
			name: "sum-bytes-csv",
			line: "./bin/tracekit query --dir ./traces-agg --agg sum --agg-field bytes --group-by event --format csv",
			want: strings.Join([]string{
				"agg,field,group_by,group,value,events,samples,skipped",
				"sum,bytes,event,db.query,519680,40,40,0",
				"sum,bytes,event,http.request.end,73260,120,120,0",
				"sum,bytes,event,queue.enqueue,4020,40,40,0",
			}, "\n"),
		},
		{
			name: "p95-dur-by-event",
			line: "./bin/tracekit query --dir ./traces-agg --agg p95 --agg-field dur --group-by event --top 3 --format text",
			want: strings.Join([]string{
				"p95 dur group=event:http.request.end = 22000000  events=120 samples=120 skipped=0",
				"p95 dur group=event:db.query = 10000000  events=40 samples=40 skipped=0",
				"p95 dur group=event:queue.enqueue = 6000000  events=40 samples=40 skipped=0",
			}, "\n"),
		},
		{
			name: "avg-dur-json-array",
			line: "./bin/tracekit query --dir ./traces-agg --agg avg --agg-field dur --group-by event --format json-array",
			want: `[{"agg":"avg","field":"dur","group_by":"event","group":"http.request.end","events":120,"samples":120,"skipped":0,"value":11716666.666666666},{"agg":"avg","field":"dur","group_by":"event","group":"db.query","events":40,"samples":40,"skipped":0,"value":4975000},{"agg":"avg","field":"dur","group_by":"event","group":"queue.enqueue","events":40,"samples":40,"skipped":0,"value":3025000}]`,
		},
		{
			name: "events-csv",
			line: "./bin/tracekit query --dir ./traces-agg --format csv --limit 1",
			check: func(t *testing.T, out string) {
				t.Helper()
				records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
				if err != nil {
					t.Fatalf("parse csv: %v\n%s", err, out)
				}
				wantHeader := []string{"ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv"}
				if got := strings.Join(records[0], ","); got != strings.Join(wantHeader, ",") {
					t.Fatalf("csv header = %q, want %q", got, strings.Join(wantHeader, ","))
				}
				if len(records) != 2 {
					t.Fatalf("csv rows = %d, want header + 1:\n%s", len(records), out)
				}
				if records[1][3] != "http.request.end" {
					t.Fatalf("csv event = %q, want http.request.end", records[1][3])
				}
				var kv map[string]any
				if err := json.Unmarshal([]byte(records[1][7]), &kv); err != nil {
					t.Fatalf("csv kv is not compact JSON: %v", err)
				}
				if _, ok := kv["bytes"]; !ok {
					t.Fatalf("csv kv lost bytes: %v", kv)
				}
			},
		},
		{
			name: "events-json-array",
			line: "./bin/tracekit query --dir ./traces-agg --format json-array --limit 2",
			check: func(t *testing.T, out string) {
				t.Helper()
				var events []map[string]any
				if err := json.Unmarshal([]byte(out), &events); err != nil {
					t.Fatalf("parse json-array: %v\n%s", err, out)
				}
				if len(events) != 2 {
					t.Fatalf("json-array events = %d, want 2", len(events))
				}
				for _, ev := range events {
					if ev["event"] != "http.request.end" || ev["v"] != float64(1) {
						t.Fatalf("unexpected event shape: %v", ev)
					}
				}
			},
		},
		{
			name: "empty-csv",
			line: "./bin/tracekit query --dir ./traces-agg --event does.not.exist --format csv",
			want: "ts,ts_ns,level,event,trace,span,parent,kv",
		},
		{
			name: "empty-json-array",
			line: "./bin/tracekit query --dir ./traces-agg --event does.not.exist --format json-array",
			want: "[]",
		},
	}
}

// TestDocsAggregationTutorial is the anti-drift and end-to-end check for the
// aggregation/export tutorial. It verifies that every plain `tracekit query`
// command printed in the page is executed here, that the documented result
// lines appear verbatim, and that the commands still produce those results
// against the deterministic dataset from example/query-agg.
func TestDocsAggregationTutorial(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI build and nested go run in -short mode")
	}
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(aggTutorialDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", aggTutorialDoc, err)
	}
	doc := string(body)
	queries := aggregationTutorialQueries()

	for _, want := range []string{
		"go run ./example/query-agg -dir ./traces-agg",
		"go build -o ./bin/tracekit ./cmd/tracekit",
		"go test ./example/query-agg -v",
		"go test . -run 'TestDocsAggregationTutorial' -v",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s does not show %q", aggTutorialDoc, want)
		}
	}

	covered := make(map[string]bool, len(queries))
	for _, q := range queries {
		covered[q.line] = true
		if !strings.Contains(doc, q.line) {
			t.Errorf("%s does not show query %q", aggTutorialDoc, q.line)
		}
		if q.want != "" && !strings.Contains(doc, q.want) {
			t.Errorf("%s does not show expected output for %s:\n%s", aggTutorialDoc, q.name, q.want)
		}
	}
	for i, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "./bin/tracekit query ") || covered[line] {
			continue
		}
		// Redirection examples in section 6 write files instead of stdout and
		// are covered by the "stdout is data only" statement, not this test.
		if strings.ContainsAny(line, ">|\\") {
			continue
		}
		t.Errorf("%s:%d: query command is not covered by TestDocsAggregationTutorial: %s",
			aggTutorialDoc, i+1, line)
	}

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go binary not on PATH")
	}
	work := t.TempDir()
	dataDir := filepath.Join(work, "traces-agg")
	gen := exec.Command(goBin, "run", "./example/query-agg", "-dir", dataDir)
	gen.Dir = root
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("go run ./example/query-agg: %v\n%s", err, out)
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

	for _, q := range queries {
		q := q
		t.Run(q.name, func(t *testing.T) {
			args := strings.Fields(q.line)
			if len(args) < 2 || args[0] != "./bin/tracekit" || args[1] != "query" {
				t.Fatalf("bad documented command %q", q.line)
			}
			cmd := exec.Command(bin, args[1:]...)
			cmd.Dir = work
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v\n%s", q.line, err, stderr.String())
			}
			got := strings.TrimRight(string(out), "\r\n")
			if q.want != "" && got != q.want {
				t.Fatalf("%s:\n--- got ---\n%s\n--- want ---\n%s", q.line, got, q.want)
			}
			if q.check != nil {
				q.check(t, got)
			}
			if got == "" && q.want == "" && q.check == nil {
				t.Fatal("command produced no output")
			}
		})
	}
}

// TestDocsAggregationTutorialLinks keeps the tutorial discoverable from the
// query section of the documentation index and from the runnable example.
func TestDocsAggregationTutorialLinks(t *testing.T) {
	root := repoRoot(t)
	index, err := os.ReadFile(filepath.Join(root, "docs", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "](aggregation-export-tutorial.md)") {
		t.Errorf("docs/index.md does not link the aggregation/export tutorial")
	}
	example, err := os.ReadFile(filepath.Join(root, "example", "query-agg", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), "../../docs/aggregation-export-tutorial.md") {
		t.Errorf("example/query-agg/README.md does not link the tutorial")
	}
}
