package tracekit_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

// wireEvent is the stable NDJSON shape shared by the Go tracer, Python SDK and
// CLI output.
type wireEvent struct {
	Version int            `json:"v"`
	TS      string         `json:"ts"`
	TSNS    int64          `json:"ts_ns"`
	Level   string         `json:"level"`
	Trace   string         `json:"trace"`
	Span    string         `json:"span"`
	Parent  string         `json:"parent"`
	Event   string         `json:"event"`
	KV      map[string]any `json:"kv"`
}

type aggResult struct {
	Agg     string  `json:"agg"`
	Field   string  `json:"field"`
	Events  int64   `json:"events"`
	Samples int64   `json:"samples"`
	Skipped int64   `json:"skipped"`
	Value   float64 `json:"value"`
}

type statsResult struct {
	Events       int64            `json:"events"`
	Levels       map[string]int64 `json:"levels"`
	EventsByName map[string]int64 `json:"events_by_name"`
}

func buildCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/tracekit")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build tracekit: %v\n%s", err, out)
	}
	return bin
}

func runCLI(t *testing.T, bin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("tracekit %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

func decodeWireLines(t *testing.T, out string) []wireEvent {
	t.Helper()
	var events []wireEvent
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev wireEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		events = append(events, ev)
	}
	return events
}

func decodeAgg(t *testing.T, out string) aggResult {
	t.Helper()
	var res aggResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("decode aggregate %q: %v", out, err)
	}
	return res
}

// TestCLIVersionMatchesSDKs pins the three user-visible version sources: the Go
// module, the Python package and the CLI banner.
func TestCLIVersionMatchesSDKs(t *testing.T) {
	bin := buildCLI(t)
	got := strings.TrimSpace(runCLI(t, bin, "version"))
	if want := "tracekit " + tracekit.Version; got != want {
		t.Fatalf("version = %q, want %q", got, want)
	}

	python := readFile(t, filepath.Join("sdk", "python", "tracekit_embed", "_tracer.py"))
	m := regexp.MustCompile(`(?m)^VERSION = "([^"]+)"$`).FindStringSubmatch(python)
	if m == nil {
		t.Fatal("python SDK VERSION not found")
	}
	if m[1] != tracekit.Version {
		t.Fatalf("python VERSION = %q, Go = %q", m[1], tracekit.Version)
	}
	pyproject := readFile(t, filepath.Join("sdk", "python", "pyproject.toml"))
	m = regexp.MustCompile(`(?m)^version = "([^"]+)"$`).FindStringSubmatch(pyproject)
	if m == nil || m[1] != tracekit.Version {
		t.Fatalf("pyproject version = %v, want %q", m, tracekit.Version)
	}
}

// TestWireSchemaSharedBySDKs writes one segment with each SDK and checks that
// all lines use the exact same top-level keys, schema version and id/time
// encodings. The CLI then reads both directories through the same code path.
func TestWireSchemaSharedBySDKs(t *testing.T) {
	pythonDir := runPythonFixture(t)

	goDir := t.TempDir()
	rt, err := tracekitx.New("contract", goDir)
	if err != nil {
		t.Fatalf("tracekitx.New: %v", err)
	}
	rt.Info("contract.go", tracekitx.Str("lang", "go"))
	if err := rt.Close(); err != nil {
		t.Fatalf("close Go runtime: %v", err)
	}

	wantKeys := []string{"v", "ts", "ts_ns", "level", "trace", "span", "parent", "event", "kv"}
	idRE := regexp.MustCompile(`^(0|0x[0-9a-f]+)$`)
	for name, dir := range map[string]string{"python": pythonDir, "go": goDir} {
		lines := readWireLines(t, dir)
		if len(lines) == 0 {
			t.Fatalf("%s wrote no lines", name)
		}
		for _, line := range lines {
			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				t.Fatalf("%s line: %v", name, err)
			}
			if len(raw) != len(wantKeys) {
				t.Fatalf("%s keys = %v, want %v", name, keysOf(raw), wantKeys)
			}
			for _, key := range wantKeys {
				if _, ok := raw[key]; !ok {
					t.Fatalf("%s line missing %q: %s", name, key, line)
				}
			}
			var ev wireEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("%s decode: %v", name, err)
			}
			if ev.Version != 1 {
				t.Fatalf("%s schema v = %d, want 1", name, ev.Version)
			}
			if _, err := time.Parse(time.RFC3339Nano, ev.TS); err != nil {
				t.Fatalf("%s ts = %q: %v", name, ev.TS, err)
			}
			for _, id := range []string{ev.Trace, ev.Span, ev.Parent} {
				if !idRE.MatchString(id) {
					t.Fatalf("%s id = %q, want 0 or 0x...", name, id)
				}
			}
		}
	}
}

// TestCLIConsumesPythonSDKEvents runs the Python fixture and exercises the CLI
// paths that downstream operators use: logfmt, kv filters, stats and --agg.
func TestCLIConsumesPythonSDKEvents(t *testing.T) {
	pythonDir := runPythonFixture(t)
	bin := buildCLI(t)

	out := runCLI(t, bin, "query", "--dir", pythonDir,
		"--event", "fixture.job.done", "--format", "logfmt")
	if !strings.Contains(out, `event=fixture.job.done`) ||
		!strings.Contains(out, `level=info`) ||
		!strings.Contains(out, `domain=edge.example`) ||
		!strings.Contains(out, `ok=true`) ||
		!strings.Contains(out, `dur=1500000`) ||
		!strings.Contains(out, `len=42`) {
		t.Fatalf("python logfmt = %q", out)
	}

	out = runCLI(t, bin, "query", "--dir", pythonDir,
		"--kv", "dur>=1ms", "--format", "logfmt")
	lines := nonEmptyLines(out)
	if len(lines) != 1 || !strings.Contains(lines[0], "fixture.job.done") {
		t.Fatalf("dur>=1ms = %q", out)
	}

	out = runCLI(t, bin, "query", "--dir", pythonDir,
		"--event", "fixture.job.done", "--agg", "avg", "--agg-field", "dur")
	res := decodeAgg(t, out)
	if res.Value != 1500000 || res.Events != 1 || res.Samples != 1 || res.Skipped != 0 {
		t.Fatalf("python avg = %+v", res)
	}

	out = runCLI(t, bin, "stats", "--dir", pythonDir, "--json")
	var st statsResult
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("stats: %v\n%s", err, out)
	}
	if st.Events == 0 || st.EventsByName["fixture.job.done"] != 1 || st.Levels["error"] != 1 {
		t.Fatalf("python stats = %+v", st)
	}

	out = runCLI(t, bin, "query", "--dir", pythonDir, "--format", "jsonl")
	events := decodeWireLines(t, out)
	if len(events) == 0 {
		t.Fatal("python jsonl query returned no events")
	}
	seen := make(map[string]bool)
	for _, ev := range events {
		seen[ev.Event] = true
	}
	for _, want := range []string{"trace.start", "fixture.root", "fixture.job.done", "trace.stop"} {
		if !seen[want] {
			t.Fatalf("python jsonl missing %q: %v", want, seen)
		}
	}
}

// TestCLIConsumesGoSDKEvents compares the CLI against the in-process Query and
// aggregate semantics for the same Go SDK segment.
func TestCLIConsumesGoSDKEvents(t *testing.T) {
	dir := t.TempDir()
	rt, err := tracekitx.New("contract", dir)
	if err != nil {
		t.Fatalf("tracekitx.New: %v", err)
	}
	rt.Info("contract.start", tracekitx.Str("kind", "start"))
	for i, dur := range []int64{10, 20, 30} {
		rt.Warn("contract.work",
			tracekitx.Int("dur", dur),
			tracekitx.Int("status", int64(500+i)),
			tracekitx.Int("i", int64(i)))
	}
	rt.Info("contract.done")
	if err := rt.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	direct, err := tracekit.Query(tracekit.QueryFilter{Dir: dir, Event: "contract.work"})
	if err != nil {
		t.Fatalf("direct query: %v", err)
	}
	if len(direct) != 3 {
		t.Fatalf("direct matches = %d, want 3", len(direct))
	}

	bin := buildCLI(t)
	out := runCLI(t, bin, "query", "--dir", dir, "--event", "contract.work", "--format", "jsonl")
	cliEvents := decodeWireLines(t, out)
	if len(cliEvents) != len(direct) {
		t.Fatalf("cli matches = %d, want %d", len(cliEvents), len(direct))
	}
	for i := range direct {
		if cliEvents[i].Event != direct[i].Name || cliEvents[i].TSNS != direct[i].TimeNS {
			t.Fatalf("event %d = %+v, direct = %+v", i, cliEvents[i], direct[i])
		}
	}

	for _, tc := range []struct {
		mode  string
		value float64
	}{
		{"sum", 60},
		{"avg", 20},
		{"p50", 20},
		{"p90", 30},
		{"p95", 30},
		{"p99", 30},
	} {
		out := runCLI(t, bin, "query", "--dir", dir, "--event", "contract.work",
			"--agg", tc.mode, "--agg-field", "dur")
		res := decodeAgg(t, out)
		if res.Value != tc.value || res.Events != 3 || res.Samples != 3 {
			t.Fatalf("%s = %+v, want value %v", tc.mode, res, tc.value)
		}
	}

	out = runCLI(t, bin, "query", "--dir", dir, "--event", "contract.work",
		"--kv", "status>=502", "--format", "logfmt")
	if lines := nonEmptyLines(out); len(lines) != 1 || !strings.Contains(lines[0], "status=502") {
		t.Fatalf("status>=502 = %q", out)
	}

	out = runCLI(t, bin, "stats", "--dir", dir, "--by", "event", "--json")
	var st statsResult
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("stats: %v\n%s", err, out)
	}
	if st.EventsByName["contract.work"] != 3 {
		t.Fatalf("stats contract.work = %d, want 3", st.EventsByName["contract.work"])
	}
}

func runPythonFixture(t *testing.T) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	root, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cmd := exec.Command(python, filepath.Join(root, "examples", "emit_fixture.py"), dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python fixture: %v\n%s", err, out)
	}
	return dir
}

func readWireLines(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, path := range paths {
		data := readFile(t, path)
		for _, line := range strings.Split(data, "\n") {
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func keysOf(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
