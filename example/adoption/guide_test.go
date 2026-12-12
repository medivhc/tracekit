package adoption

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

// guides ties each 10-minute guide to the runnable file embedded in it.
var guides = []struct {
	doc string
	src string
}{
	{"docs/adoption/platoon.md", "example/adoption/platoon/main.py"},
	{"docs/adoption/tun-cake.md", "example/adoption/tun-cake/main.go"},
	{"docs/adoption/agent-runtime.md", "example/adoption/agent-runtime/main.go"},
	{"docs/adoption/fwdstack.md", "example/adoption/fwdstack/main.go"},
	{"docs/adoption/certwarden.md", "example/adoption/certwarden/main.go"},
}

// snippetRE matches the marker followed by the first fenced block.
var snippetRE = regexp.MustCompile("(?s)<!-- e2e: ([^\\s]+) -->\\s*\\n```[a-zA-Z0-9]*\\n(.*?)\\n```")

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func norm(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \t\n")
}

// TestGuidesEmbedRunnableCode is the anti-drift check: the code a reader copies
// from a guide must be exactly the file exercised by the example tests.
func TestGuidesEmbedRunnableCode(t *testing.T) {
	root := repoRoot(t)
	for _, g := range guides {
		t.Run(filepath.Base(g.doc), func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join(root, g.doc))
			if err != nil {
				t.Fatalf("read guide: %v", err)
			}
			m := snippetRE.FindSubmatch(body)
			if m == nil {
				t.Fatalf("%s has no <!-- e2e: ... --> fenced snippet", g.doc)
			}
			if got, want := string(m[1]), g.src; got != want {
				t.Fatalf("marker points at %q, want %q", got, want)
			}
			src, err := os.ReadFile(filepath.Join(root, g.src))
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			if got, want := norm(string(m[2])), norm(string(src)); got != want {
				t.Fatalf("guide snippet drifted from %s\n--- guide ---\n%s\n--- source ---\n%s", g.src, got, want)
			}
		})
	}
}

// TestDocumentedCommands runs the exact go run commands printed in the guides.
func TestDocumentedCommands(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping nested go run in -short mode")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go binary not on PATH")
	}
	root := repoRoot(t)
	cases := []struct {
		name   string
		subdir string
		args   []string
		env    []string
		event  string
	}{
		{"tun-cake", "tun-cake", nil, nil, "queue.drop"},
		{"agent-runtime", "agent-runtime", nil, []string{"AGENT_TRACE="}, "tool.result"},
		{"fwdstack", "fwdstack", nil, nil, "udp.deliver"},
		{"certwarden", "certwarden", nil, []string{"CERTWARDEN_TRACE="}, "http.request.end"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			args := []string{"run", "./" + c.subdir}
			env := append(os.Environ(), c.env...)
			switch c.name {
			case "tun-cake":
				args = append(args, "-dir", dir)
			case "agent-runtime":
				env = append(env, "AGENT_TRACE_DIR="+dir)
			case "fwdstack":
				args = append(args, "-path", filepath.Join(dir, "trace.ndjson"))
			case "certwarden":
				args = append(args, "-dir", dir)
			}
			cmd := exec.Command(goBin, args...)
			cmd.Dir = filepath.Join(root, "example", "adoption")
			cmd.Env = env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go run: %v\n%s", err, out)
			}
			evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			for _, ev := range evs {
				if ev.Name == c.event {
					return
				}
			}
			t.Fatalf("documented command produced no %q event (%d events)", c.event, len(evs))
		})
	}
}

// TestPlatoonGuidePython runs the Python snippet with the Python SDK and reads
// its NDJSON with the same Go query path used everywhere else.
func TestPlatoonGuidePython(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	root := repoRoot(t)
	dir := t.TempDir()
	cmd := exec.Command(python, filepath.Join("example", "adoption", "platoon", "main.py"), "--dir", dir)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+filepath.Join(root, "sdk", "python"),
		"PLATOON_TRACE=",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python snippet: %v\n%s", err, out)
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
		"lifecycle.start", "pipeline.stage.start", "pipeline.stage.end",
		"task.dispatch", "acceptance.result", "lifecycle.stop",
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
		num, ok := raw.(json.Number)
		if !ok {
			t.Fatalf("pipeline.stage.end dur = %T(%v), want numeric nanoseconds", raw, raw)
		}
		if ns, err := num.Int64(); err != nil || ns < 0 {
			t.Fatalf("pipeline.stage.end dur = %v, want non-negative nanoseconds", raw)
		}
	}
	var traceID uint64
	for _, ev := range evs {
		if ev.Name == "task.dispatch" {
			traceID = ev.TraceID
		}
		if ev.Name == "acceptance.result" && ev.Level != tracekit.LevelInfo && ev.Level != tracekit.LevelWarn {
			t.Fatalf("acceptance.result level = %v", ev.Level)
		}
	}
	if traceID == 0 {
		t.Fatal("task.dispatch has zero trace id")
	}
	for _, ev := range evs {
		if ev.TraceID != traceID {
			t.Fatalf("%s trace=%#x, want %#x", ev.Name, ev.TraceID, traceID)
		}
	}
}
