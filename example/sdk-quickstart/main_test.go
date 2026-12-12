package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// snippetRE matches the marker followed by the first fenced block, mirroring
// example/adoption/guide_test.go. Every embedded block must equal its source.
var snippetRE = regexp.MustCompile("(?s)<!-- e2e: ([^\\s]+) -->\\s*\\n```[a-zA-Z0-9]*\\n(.*?)\\n```")

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("tests must run from the repository: %v", err)
	}
	return root
}

func norm(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n")
}

// TestDocAndExamplesStayInSync is the anti-drift check for the quickstart.
// The guide embeds the two runnable files verbatim, so a change to either side
// fails here instead of shipping stale instructions.
func TestDocAndExamplesStayInSync(t *testing.T) {
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, "docs", "sdk-quickstart.md"))
	if err != nil {
		t.Fatalf("read guide: %v", err)
	}
	matches := snippetRE.FindAllSubmatch(body, -1)
	want := map[string]bool{
		"example/sdk-quickstart/main.go":    false,
		"sdk/python/examples/quickstart.py": false,
	}
	if len(matches) != len(want) {
		t.Fatalf("guide has %d embedded snippets, want %d", len(matches), len(want))
	}
	for _, m := range matches {
		rel := string(m[1])
		seen, ok := want[rel]
		if !ok {
			t.Fatalf("unexpected embedded snippet %q", rel)
		}
		if seen {
			t.Fatalf("duplicate embedded snippet %q", rel)
		}
		want[rel] = true
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read embedded source %q: %v", rel, err)
		}
		if got, wantSrc := norm(string(m[2])), norm(string(src)); got != wantSrc {
			t.Fatalf("%s drifted from the guide\n--- guide ---\n%s\n--- source ---\n%s",
				rel, got, wantSrc)
		}
	}
}

// TestRunPersistsQueryableEvents executes the Go example and checks the events
// the guide promises: levels, typed nanosecond durations, error fields and
// span/trace association.
func TestRunPersistsQueryableEvents(t *testing.T) {
	dir := t.TempDir()
	s, err := run(dir)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if s.Events < 10 {
		t.Fatalf("persisted %d events, want at least the documented set", s.Events)
	}
	if s.Rejected != 1 {
		t.Fatalf("rejected after close = %d, want 1 (late.event)", s.Rejected)
	}
	if s.TraceID == "" {
		t.Fatal("summary.TraceID is empty")
	}

	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	byName := make(map[string][]tracekit.Event)
	for _, ev := range evs {
		byName[ev.Name] = append(byName[ev.Name], ev)
	}

	required := []string{
		"queue.enqueue", "queue.dequeue", "queue.drop",
		"pipeline.stage.end", "http.request.end", "ext.call.error",
		"cert.renew", "udp.deliver", "tool.call",
	}
	for _, name := range required {
		if len(byName[name]) == 0 {
			t.Fatalf("event %q missing; got %d events", name, len(evs))
		}
	}

	if got := byName["queue.drop"][0].Level; got != tracekit.LevelWarn {
		t.Fatalf("queue.drop level = %v, want warn", got)
	}
	errEvent := byName["ext.call.error"][0]
	if errEvent.Level != tracekit.LevelError {
		t.Fatalf("ext.call.error level = %v, want error", errEvent.Level)
	}
	if got, ok := errEvent.KV["error"].(string); !ok || !strings.Contains(got, "timeout") {
		t.Fatalf("ext.call.error error field = %#v, want clipped timeout text", errEvent.KV["error"])
	}

	for _, name := range []string{"pipeline.stage.end", "http.request.end", "cert.renew"} {
		raw, ok := byName[name][0].KV["dur"]
		if !ok {
			t.Fatalf("%s has no dur field: %v", name, byName[name][0].KV)
		}
		num, ok := raw.(json.Number)
		if !ok {
			t.Fatalf("%s dur = %T(%v), want numeric nanoseconds", name, raw, raw)
		}
		if ns, err := num.Int64(); err != nil || ns < 0 {
			t.Fatalf("%s dur = %v, want non-negative nanoseconds", name, raw)
		}
	}

	// The request events must share the job.handle trace, and the worker events
	// must share the worker span's trace. A zero trace would mean the emit lost
	// its span association.
	jobTrace := spanTrace(t, evs, "job.handle")
	workerTrace := spanTrace(t, evs, "worker")
	if jobTrace == 0 || workerTrace == 0 {
		t.Fatalf("job trace=%#x worker trace=%#x, want non-zero", jobTrace, workerTrace)
	}
	for _, name := range []string{"queue.enqueue", "queue.drop", "pipeline.stage.end", "http.request.end", "ext.call.error"} {
		for _, ev := range byName[name] {
			if ev.TraceID != jobTrace {
				t.Fatalf("%s trace=%#x, want job trace %#x", name, ev.TraceID, jobTrace)
			}
		}
	}
	for _, name := range []string{"cert.renew", "udp.deliver", "tool.call"} {
		for _, ev := range byName[name] {
			if ev.TraceID != workerTrace {
				t.Fatalf("%s trace=%#x, want worker trace %#x", name, ev.TraceID, workerTrace)
			}
		}
	}
}

func spanTrace(t *testing.T, evs []tracekit.Event, spanName string) uint64 {
	t.Helper()
	for _, ev := range evs {
		if ev.Name != "span.start" {
			continue
		}
		if name, _ := ev.KV["name"].(string); name == spanName {
			return ev.TraceID
		}
	}
	t.Fatalf("no span.start with name %q", spanName)
	return 0
}

// TestPythonExample runs the Python companion with the Python SDK and reads its
// NDJSON through the same Go query path. CI images without python3 skip it.
func TestPythonExample(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	cmd := exec.Command(python, filepath.Join(root, "sdk", "python", "examples", "quickstart.py"), "--dir", dir)
	cmd.Dir = root
	cmd.Env = pythonEnv(root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python quickstart: %v\n%s", err, out)
	}

	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	names := make(map[string]int, len(evs))
	for _, ev := range evs {
		names[ev.Name]++
	}
	for _, want := range []string{
		"queue.enqueue", "queue.drop", "pipeline.stage.end", "http.request.end",
		"ext.call.error", "cert.renew", "udp.deliver", "tool.call",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}
	for _, ev := range evs {
		if ev.Name != "pipeline.stage.end" {
			continue
		}
		raw, ok := ev.KV["dur"]
		if !ok {
			t.Fatalf("pipeline.stage.end has no dur: %v", ev.KV)
		}
		if _, ok := raw.(json.Number); !ok {
			t.Fatalf("pipeline.stage.end dur = %T(%v), want numeric nanoseconds", raw, raw)
		}
	}
}

func pythonEnv(root string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TRACEKIT_") || strings.HasPrefix(kv, "PYTHONPATH=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PYTHONPATH="+filepath.Join(root, "sdk", "python"))
}
