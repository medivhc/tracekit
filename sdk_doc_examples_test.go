package tracekit_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// sdkDocFences extracts fenced code blocks of one language from a Markdown
// file. The SDK READMEs keep their first two examples complete and copyable;
// the order check below turns a reorder into a review signal instead of
// silently testing a different snippet.
var sdkDocFences = regexp.MustCompile("(?s)```(go|python)\n(.*?)\n```")

// normalizeMarkdown makes README extraction independent of the checkout's
// line-ending policy. Windows runners check out text files with CRLF, which
// previously made "```go\r\n" unmatchable and reported zero examples. A UTF-8
// BOM (written by some editors) is dropped for the same reason.
func normalizeMarkdown(body []byte) string {
	text := strings.TrimPrefix(string(body), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// extractDocFences returns every fenced block of lang in document order.
func extractDocFences(body []byte, lang string) []string {
	text := normalizeMarkdown(body)
	var blocks []string
	for _, match := range sdkDocFences.FindAllStringSubmatch(text, -1) {
		if match[1] == lang {
			blocks = append(blocks, match[2])
		}
	}
	return blocks
}

func docFences(t *testing.T, rel, lang string) []string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	blocks := extractDocFences(body, lang)
	if len(blocks) < 2 {
		t.Fatalf("%s has %d %s examples, want at least 2", rel, len(blocks), lang)
	}
	return blocks
}

// findDocBlock selects a README example by a distinctive source fragment.
// Adding examples then does not renumber the quickstart that runs first.
func findDocBlock(t *testing.T, blocks []string, needle string) string {
	t.Helper()
	for _, block := range blocks {
		if strings.Contains(block, needle) {
			return block
		}
	}
	t.Fatalf("no documented example contains %q", needle)
	return ""
}

// TestDocFencesAcceptsPlatformLineEndings pins the regression that broke the
// first CI run: a CRLF checkout (Windows) must yield the same examples as LF.
func TestDocFencesAcceptsPlatformLineEndings(t *testing.T) {
	const lf = "```go\npackage main\n```\n\n```python\nprint(1)\n```\n"
	const crlf = "```go\r\npackage main\r\n```\r\n\r\n```python\r\nprint(1)\r\n```\r\n"

	for name, body := range map[string]string{
		"lf":       lf,
		"crlf":     crlf,
		"crlf+bom": "\ufeff" + crlf,
		"bare-cr":  strings.ReplaceAll(lf, "\n", "\r"),
	} {
		body := body
		t.Run(name, func(t *testing.T) {
			goBlocks := extractDocFences([]byte(body), "go")
			if len(goBlocks) != 1 || goBlocks[0] != "package main" {
				t.Fatalf("go blocks = %q, want [package main]", goBlocks)
			}
			pyBlocks := extractDocFences([]byte(body), "python")
			if len(pyBlocks) != 1 || pyBlocks[0] != "print(1)" {
				t.Fatalf("python blocks = %q, want [print(1)]", pyBlocks)
			}
		})
	}
}

// sdkDocEvent is the minimum wire shape a documented example must persist.
type sdkDocEvent struct {
	Version int            `json:"v"`
	TSNS    int64          `json:"ts_ns"`
	Level   string         `json:"level"`
	Event   string         `json:"event"`
	Trace   string         `json:"trace"`
	Span    string         `json:"span"`
	KV      map[string]any `json:"kv"`
}

// readDocEvents decodes every *.ndjson event under dir and checks the common
// schema. It returns the event names so each example can assert its documented
// business events, not just "some file was written".
func readDocEvents(t *testing.T, dir string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no *.ndjson segments under %s", dir)
	}
	names := make(map[string]bool)
	total := 0
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var ev sdkDocEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("%s: decode %q: %v", name, line, err)
			}
			if ev.Version != 1 || ev.TSNS <= 0 || ev.Level == "" || ev.Event == "" || ev.KV == nil {
				t.Fatalf("%s: incomplete event: %+v", name, ev)
			}
			names[ev.Event] = true
			total++
		}
	}
	if total < 4 {
		t.Fatalf("%s persisted %d events, want at least 4", dir, total)
	}
	return names
}

func requireEvents(t *testing.T, names map[string]bool, want ...string) {
	t.Helper()
	for _, name := range want {
		if !names[name] {
			t.Errorf("persisted events missing %q; got %v", name, names)
		}
	}
}

// goDocPrograms wraps the two fenced snippets from the Go SDK README into
// programs. The first block is already a main body; the second is a statement
// sequence that the README shows under "需要细调时". Both are copied verbatim
// apart from the package/import prelude, so stale identifiers fail to compile.
func goDocPrograms(t *testing.T, blocks []string) []string {
	t.Helper()
	if !strings.Contains(blocks[0], "tracekitx.New(") {
		t.Fatalf("first Go example no longer uses tracekitx.New:\n%s", blocks[0])
	}
	if !strings.Contains(blocks[1], "InitFromEnv(") {
		t.Fatalf("second Go example no longer uses InitFromEnv:\n%s", blocks[1])
	}
	first := "package main\n\nimport (\n\t\"log\"\n\n\t\"medivhc/tracekit/sdk/go/tracekitx\"\n)\n\n" +
		strings.Replace(blocks[0], "import \"medivhc/tracekit/sdk/go/tracekitx\"", "", 1) + "\n"
	second := "package main\n\nimport (\n\t\"context\"\n\t\"log\"\n\t\"time\"\n\n\t\"medivhc/tracekit/sdk/go/tracekitx\"\n)\n\nfunc main() {\n" +
		blocks[1] + "\n}\n"
	return []string{first, second}
}

// runGoDocExample runs a complete program in a temporary directory under the
// repository so the module and its dependencies are available.
func runGoDocExample(t *testing.T, src string, fromEnv bool) (string, string) {
	t.Helper()
	work, err := os.MkdirTemp(repoRoot(t), ".sdk-doc-go-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(work) })
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(work, "out")
	cmd := exec.Command("go", "run", "./main.go")
	cmd.Dir = work
	if fromEnv {
		cmd.Env = append(os.Environ(), "MYAPP_TRACE_DIR="+outDir)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run documented example: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr.String())
	}
	return outDir, string(stdout)
}

// sdkDocFixtureEvent is the subset of testdata/contract-matrix.json needed to
// materialize the shared read fixture for README examples.
type sdkDocFixtureEvent struct {
	ID     string         `json:"id"`
	Event  string         `json:"event"`
	Level  string         `json:"level"`
	Trace  string         `json:"trace"`
	Span   string         `json:"span"`
	Parent string         `json:"parent"`
	TSNS   int64          `json:"ts_ns"`
	KV     map[string]any `json:"kv"`
}

func writeDocContractFixture(t *testing.T, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "contract-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Events []sdkDocFixtureEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Events) == 0 {
		t.Fatal("contract-matrix.json has no events")
	}
	var lines []string
	for _, ev := range fixture.Events {
		line, err := json.Marshal(map[string]any{
			"v":      1,
			"ts":     time.Unix(0, ev.TSNS).UTC().Format(time.RFC3339Nano),
			"ts_ns":  ev.TSNS,
			"level":  ev.Level,
			"trace":  ev.Trace,
			"span":   ev.Span,
			"parent": ev.Parent,
			"event":  ev.Event,
			"kv":     ev.KV,
		})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "contract.ndjson"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSDKParityREADMEExamples executes the two README snippets that claim the
// same query/aggregate result in Go and Python. It runs them against the shared
// contract fixture in the same directory, so a formatting or API drift in
// either README is caught before users copy it.
func TestSDKParityREADMEExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping go run/python execution of documented parity examples in -short mode")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	goBlocks := docFences(t, "sdk/go/tracekitx/README.md", "go")
	goSrc := findDocBlock(t, goBlocks, `tracekitx.New("parity", "./out")`)
	pyBlocks := docFences(t, "sdk/python/README.md", "python")
	pySrc := findDocBlock(t, pyBlocks, `row = reader.aggregate(mode="p95"`)

	work, err := os.MkdirTemp(repoRoot(t), ".sdk-doc-parity-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(work) })
	writeDocContractFixture(t, filepath.Join(work, "out"))

	goProgram := "package main\n\nimport (\n\t\"fmt\"\n\t\"log\"\n\n\t\"medivhc/tracekit\"\n\t\"medivhc/tracekit/sdk/go/tracekitx\"\n)\n\nfunc main() {\n" +
		goSrc + "\n}\n"
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte(goProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	goCmd := exec.Command("go", "run", "./main.go")
	goCmd.Dir = work
	var goErr strings.Builder
	goCmd.Stderr = &goErr
	goOut, err := goCmd.Output()
	if err != nil {
		t.Fatalf("go run README parity example: %v\n%s", err, goErr.String())
	}

	script := filepath.Join(work, "parity.py")
	if err := os.WriteFile(script, []byte(pySrc+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TRACEKIT_") {
			env = append(env, kv)
		}
	}
	env = append(env, "PYTHONPATH="+filepath.Join(repoRoot(t), "sdk", "python"))
	pyCmd := exec.Command(python, script)
	pyCmd.Dir = work
	pyCmd.Env = env
	var pyErr strings.Builder
	pyCmd.Stderr = &pyErr
	pyOut, err := pyCmd.Output()
	if err != nil {
		t.Fatalf("python README parity example: %v\n%s", err, pyErr.String())
	}

	normalize := func(b []byte) string {
		return strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
	}
	goText, pyText := normalize(goOut), normalize(pyOut)
	for _, want := range []string{"0x11 500", "2 2 0 "} {
		if !strings.Contains(goText, want) {
			t.Fatalf("Go README parity output missing %q:\n%s", want, goText)
		}
		if !strings.Contains(pyText, want) {
			t.Fatalf("Python README parity output missing %q:\n%s", want, pyText)
		}
	}
	if pyText != goText {
		t.Fatalf("README parity examples disagree:\nGo:\n%s\nPython:\n%s", goText, pyText)
	}
}

// goDocStepPrograms wraps the two later README examples (write-then-query and
// close semantics) into complete programs. The snippets stay bare statement
// sequences in the README so they read like the existing InitFromEnv example.
func goDocStepPrograms(t *testing.T, blocks []string) (querySrc, closeSrc string) {
	t.Helper()
	query := findDocBlock(t, blocks, "rt.Query(tracekit.QueryFilter{")
	closeBlock := findDocBlock(t, blocks, "errors.Is(err, tracekitx.ErrClosed)")
	prelude := func(imports string) string {
		return "package main\n\nimport (\n" + imports + "\n)\n\nfunc main() {\n"
	}
	querySrc = prelude("\t\"log\"\n\t\"time\"\n\n\t\"medivhc/tracekit\"\n\t\"medivhc/tracekit/sdk/go/tracekitx\"") +
		query + "\n}\n"
	closeSrc = prelude("\t\"errors\"\n\t\"log\"\n\n\t\"medivhc/tracekit/sdk/go/tracekitx\"") +
		closeBlock + "\n}\n"
	return querySrc, closeSrc
}

// TestSDKDocGoExamples runs the Go SDK README examples end to end and checks
// the events they promise. The quickstart already covers the 5-step Go
// program; this fills the gap for the smaller README snippets users copy
// directly, including the write-then-query and close-semantics examples.
func TestSDKDocGoExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping go run of documented SDK examples in -short mode")
	}
	blocks := docFences(t, "sdk/go/tracekitx/README.md", "go")
	programs := goDocPrograms(t, blocks)
	querySrc, closeSrc := goDocStepPrograms(t, blocks)

	t.Run("minimal New", func(t *testing.T) {
		out, _ := runGoDocExample(t, programs[0], false)
		names := readDocEvents(t, out)
		requireEvents(t, names, "queue.enqueue", "queue.retry")
	})

	t.Run("InitFromEnv span", func(t *testing.T) {
		out, _ := runGoDocExample(t, programs[1], true)
		names := readDocEvents(t, out)
		requireEvents(t, names, "queue.enqueue", "span.start", "span.end")
	})

	t.Run("query and aggregate", func(t *testing.T) {
		out, _ := runGoDocExample(t, querySrc, false)
		names := readDocEvents(t, out)
		requireEvents(t, names, "http.request.end")
	})

	t.Run("close semantics", func(t *testing.T) {
		out, _ := runGoDocExample(t, closeSrc, false)
		names := readDocEvents(t, out)
		requireEvents(t, names, "shutdown.begin", "shutdown.drain")
	})
}

// TestSDKDocPythonExamples runs the Python README examples: the two-argument
// new() shortcut, the explicit Config/span lifecycle, write-then-read
// aggregation, and child-span association. Each block is copied into a temp
// directory, so relative ./out writes stay isolated.
func TestSDKDocPythonExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping python execution of documented SDK examples in -short mode")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	blocks := docFences(t, "sdk/python/README.md", "python")
	if !strings.Contains(blocks[0], "new(") {
		t.Fatalf("first Python example no longer uses new():\n%s", blocks[0])
	}
	if !strings.Contains(blocks[1], "Config(") {
		t.Fatalf("second Python example no longer uses Config(...):\n%s", blocks[1])
	}

	run := func(t *testing.T, src string, want ...string) string {
		t.Helper()
		work := t.TempDir()
		script := filepath.Join(work, "example.py")
		if err := os.WriteFile(script, []byte(src+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(python, script)
		cmd.Dir = work
		cmd.Env = append(os.Environ(),
			"PYTHONPATH="+filepath.Join(repoRoot(t), "sdk", "python"))
		var stderr strings.Builder
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		if err != nil {
			t.Fatalf("python documented example: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr.String())
		}
		requireEvents(t, readDocEvents(t, filepath.Join(work, "out")), want...)
		return string(stdout)
	}

	querySrc := findDocBlock(t, blocks, `service="query-demo"`)
	spanSrc := findDocBlock(t, blocks, `service="span-demo"`)
	exportSrc := findDocBlock(t, blocks, `format="csv"`)

	t.Run("new shortcut", func(t *testing.T) {
		run(t, blocks[0], "acme.issue.start", "acme.issue.retry")
	})
	t.Run("Config span", func(t *testing.T) {
		run(t, blocks[1], "acme.issue.start", "acme.issue.done", "span.start", "span.end")
	})
	t.Run("read after write", func(t *testing.T) {
		stdout := run(t, querySrc, "job.start", "job.done")
		if !strings.Contains(stdout, "job.done p95:") {
			t.Fatalf("read-after-write example stdout = %q, want p95 result", stdout)
		}
	})
	t.Run("batch export", func(t *testing.T) {
		stdout := run(t, exportSrc, "job.done")
		if !strings.Contains(stdout, "written: 1") {
			t.Fatalf("batch-export example stdout = %q, want statistics", stdout)
		}
	})
	t.Run("child span", func(t *testing.T) {
		run(t, spanSrc, "job.dequeue", "span.start", "span.end")
	})
}
