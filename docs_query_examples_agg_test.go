package tracekit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const queryExamplesDoc = "docs/query-examples.md"

// queryExamplesAggregationExamples are the three practical recipes added to
// the task-oriented query index. They intentionally stay short: the deeper
// cookbook lives in query-aggregation-examples.md.
func queryExamplesAggregationExamples() []aggregationExample {
	return []aggregationExample{
		{
			name: "p95-by-status",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg p95 --agg-field dur --group-by 'kv:status' --top 5 --format text",
			check: exactOutput(strings.Join([]string{
				"p95 dur group=kv:status:404 = 39442169  events=12 samples=12 skipped=0",
				"p95 dur group=kv:status:500 = 35635444  events=11 samples=11 skipped=0",
				"p95 dur group=kv:status:200 = 33261873  events=260 samples=260 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "errors-by-event",
			line: "./bin/tracekit query --dir ./traces --level error --agg count --group-by event --top 10 --format text",
			check: exactOutput(strings.Join([]string{
				"count group=event:http.request.done = 11  events=11 samples=11 skipped=0",
				"count group=event:db.query = 6  events=6 samples=6 skipped=0",
				"count group=event:ext.call = 4  events=4 samples=4 skipped=0",
				"",
			}, "\n")),
		},
		{
			name: "bytes-by-status-csv",
			line: "./bin/tracekit query --dir ./traces --event 'http.request.done' --agg sum --agg-field bytes --group-by 'kv:status' --format csv",
			check: exactOutput(strings.Join([]string{
				"agg,field,group_by,group,value,events,samples,skipped",
				"sum,bytes,kv:status,200,1029640,260,260,0",
				"sum,bytes,kv:status,500,54814,11,11,0",
				"sum,bytes,kv:status,404,39575,12,12,0",
				"",
			}, "\n")),
		},
	}
}

// TestDocsQueryExamplesAggregation keeps the aggregation section of the query
// index honest: the page shows at least three copyable recipes, every command
// is present verbatim, and each one runs against the deterministic dataset
// from section 0 with the output printed in the page.
func TestDocsQueryExamplesAggregation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI build and nested go run in -short mode")
	}
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(queryExamplesDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", queryExamplesDoc, err)
	}
	doc := string(body)
	normalized := unfoldDocCommands(doc)
	examples := queryExamplesAggregationExamples()

	for _, want := range []string{
		"## 4. 聚合查询实战",
		"### 4.1 延迟尾部：按状态码看 p95",
		"### 4.2 错误分布：谁在刷错",
		"### 4.3 量级与导出：按状态码汇总响应字节",
		"](query-aggregation-examples.md)",
		"](aggregation-export-tutorial.md)",
		"](query-cli-guide.md#15-聚合)",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s is missing %q", queryExamplesDoc, want)
		}
	}

	aggCommands := 0
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "./bin/tracekit query ") && strings.Contains(line, "--agg") {
			aggCommands++
		}
	}
	if aggCommands < 3 {
		t.Errorf("%s has %d aggregation commands, want >= 3", queryExamplesDoc, aggCommands)
	}

	for _, e := range examples {
		if !strings.Contains(normalized, e.line) {
			t.Errorf("%s does not show command %q", queryExamplesDoc, e.line)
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

// TestDocsQueryExamplesAggregationNavigation pins the docsite navigation to the
// enhanced index page, so the aggregation recipes are reachable from the
// published nav and not only from the Markdown file.
func TestDocsQueryExamplesAggregationNavigation(t *testing.T) {
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, "mkdocs.yml"))
	if err != nil {
		t.Fatalf("read mkdocs.yml: %v", err)
	}
	text := string(body)
	for _, want := range []string{
		"查询示例与聚合实战: query-examples.md",
		"聚合与导出:",
		"聚合查询实战配方: query-aggregation-examples.md",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("mkdocs.yml is missing %q", want)
		}
	}

	index, err := os.ReadFile(filepath.Join(root, "docs", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "](query-examples.md)") {
		t.Error("docs/index.md does not link the query examples index")
	}
}
