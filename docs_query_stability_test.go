package tracekit_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const stabilityDoc = "docs/query-output-stability.md"

// stabilityQuery is one CLI command printed in the stability page. want is the
// exact stdout, including the trailing newline; the doc test requires the same
// command to produce the same bytes on three consecutive runs.
type stabilityQuery struct {
	name string
	line string
	want string
}

func stabilityQueries() []stabilityQuery {
	return []stabilityQuery{
		{
			name: "scan-order-and-limit",
			line: "./bin/tracekit query --dir ./traces-stability --limit 3 --format logfmt",
			want: strings.Join([]string{
				"ts=2026-12-13T00:00:00Z level=info event=http.request.end trace=0x100 span=0x101 bytes=100 dur=1000000 path=/alpha status=200",
				"ts=2026-12-13T00:00:00.001Z level=info event=http.request.end trace=0x100 span=0x102 bytes=100 dur=1000000 path=/beta status=200",
				"ts=2026-12-13T00:00:00.002Z level=info event=http.request.end trace=0x100 span=0x103 bytes=100 dur=1000000 path=/gamma status=200",
				"",
			}, "\n"),
		},
		{
			name: "aggregate-tie-break",
			line: "./bin/tracekit query --dir ./traces-stability --event 'http.*' --agg sum --agg-field bytes --group-by kv:path --format text",
			want: strings.Join([]string{
				"sum bytes group=kv:path:/alpha = 100  events=1 samples=1 skipped=0",
				"sum bytes group=kv:path:/beta = 100  events=1 samples=1 skipped=0",
				"sum bytes group=kv:path:/gamma = 100  events=1 samples=1 skipped=0",
				"",
			}, "\n"),
		},
		{
			name: "p95-skipped-and-order",
			line: "./bin/tracekit query --dir ./traces-stability --agg p95 --agg-field dur --group-by event --format jsonl",
			want: strings.Join([]string{
				`{"agg":"p95","field":"dur","group_by":"event","group":"db.query","events":1,"samples":1,"skipped":0,"value":3000000}`,
				`{"agg":"p95","field":"dur","group_by":"event","group":"queue.enqueue","events":2,"samples":1,"skipped":1,"value":2000000}`,
				`{"agg":"p95","field":"dur","group_by":"event","group":"http.request.end","events":3,"samples":3,"skipped":0,"value":1000000}`,
				"",
			}, "\n"),
		},
		{
			name: "csv-schema",
			line: "./bin/tracekit query --dir ./traces-stability --event 'queue.*' --format csv",
			want: strings.Join([]string{
				"ts,ts_ns,level,event,trace,span,parent,kv",
				`2026-12-13T00:00:00.003Z,1797120000003000000,info,queue.enqueue,0x100,0x104,,"{""bytes"":256,""dur"":2000000,""len"":64,""queue"":""inbound""}"`,
				`2026-12-13T00:00:00.004Z,1797120000004000000,warn,queue.enqueue,0x100,0x105,,"{""bytes"":32,""len"":8,""queue"":""outbound""}"`,
				"",
			}, "\n"),
		},
		{
			name: "stats-json-key-order",
			line: "./bin/tracekit stats --dir ./traces-stability --json",
			want: `{"segments":2,"events":6,"bytes":1255,"truncated":0,"from_ns":1797120000000000000,"to_ns":1797120000005000000,"levels":{"info":5,"warn":1},"events_by_name":{"db.query":1,"http.request.end":3,"queue.enqueue":2}}` + "\n",
		},
	}
}

// TestDocsQueryStability is the anti-drift and end-to-end check for the output
// stability page. It requires every printed query to be covered here, verifies
// the documented output verbatim, and runs each command three times to guard
// the byte-for-byte stability promise.
func TestDocsQueryStability(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI build and nested go run in -short mode")
	}
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(stabilityDoc)))
	if err != nil {
		t.Fatalf("read %s: %v", stabilityDoc, err)
	}
	doc := string(body)
	queries := stabilityQueries()

	for _, want := range []string{
		"go run ./example/query-stability -dir ./traces-stability",
		"go build -o ./bin/tracekit ./cmd/tracekit",
		"go test ./example/query-stability -v",
		"go test . -run 'TestDocsQueryStability' -v",
		"go test -run '^TestEmitHotPathBudget$' -count=5 -v .",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("%s does not show %q", stabilityDoc, want)
		}
	}

	covered := make(map[string]bool, len(queries))
	for _, q := range queries {
		covered[q.line] = true
		if !strings.Contains(doc, q.line) {
			t.Errorf("%s does not show command %q", stabilityDoc, q.line)
		}
		if q.want != "" && !strings.Contains(doc, q.want) {
			t.Errorf("%s does not show expected output for %s:\n%s", stabilityDoc, q.name, q.want)
		}
	}
	for i, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "./bin/tracekit query ") || covered[line] {
			continue
		}
		// The verification loop redirects to out.N and is exercised separately.
		if strings.ContainsAny(line, ">|\\") {
			continue
		}
		t.Errorf("%s:%d: query command is not covered by TestDocsQueryStability: %s",
			stabilityDoc, i+1, line)
	}

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go binary not on PATH")
	}
	work := t.TempDir()
	dataDir := filepath.Join(work, "traces-stability")
	gen := exec.Command(goBin, "run", "./example/query-stability", "-dir", dataDir)
	gen.Dir = root
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("go run ./example/query-stability: %v\n%s", err, out)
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
			args := splitDocCommand(q.line)
			if len(args) < 2 || args[0] != "./bin/tracekit" ||
				(args[1] != "query" && args[1] != "stats") {
				t.Fatalf("bad documented command %q", q.line)
			}
			run := func() string {
				cmd := exec.Command(bin, args[1:]...)
				cmd.Dir = work
				var stderr strings.Builder
				cmd.Stderr = &stderr
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("%s: %v\n%s", q.line, err, stderr.String())
				}
				return string(out)
			}
			first := run()
			if first != q.want {
				t.Fatalf("%s:\n--- got ---\n%s\n--- want ---\n%s", q.line, first, q.want)
			}
			for i := 0; i < 2; i++ {
				if got := run(); got != first {
					t.Fatalf("%s: run %d differs from run 0:\n--- first ---\n%s\n--- next ---\n%s",
						q.line, i+2, first, got)
				}
			}
		})
	}
}

// splitDocCommand splits a printed command line and removes the simple single
// or double quotes used around glob arguments such as 'http.*'. The documented
// commands only quote one field at a time, so a shell lexer is not needed here.
func splitDocCommand(line string) []string {
	fields := strings.Fields(line)
	for i, field := range fields {
		if len(field) >= 2 {
			first, last := field[0], field[len(field)-1]
			if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
				fields[i] = field[1 : len(field)-1]
			}
		}
	}
	return fields
}

// TestDocsQueryStabilityLinks keeps the stability contract discoverable from
// the docs index, the runnable example, and the top-level example table.
func TestDocsQueryStabilityLinks(t *testing.T) {
	root := repoRoot(t)
	checks := []struct {
		path string
		want string
	}{
		{"docs/index.md", "](query-output-stability.md)"},
		{"example/query-stability/README.md", "../../docs/query-output-stability.md"},
		{"README.md", "example/query-stability"},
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
