package tracekit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit/internal/tkwire"
)

// TestPythonReadSDKInterop is the reverse of TestPythonSDKInterop: Go writes
// segments, then the Python read SDK (sdk/python/examples/read_events.py)
// selects them with event/kv/trace filters and aggregates a duration field.
func TestPythonReadSDKInterop(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pythonRoot, "examples", "read_events.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("reader script: %v", err)
	}

	dir := t.TempDir()
	tr, err := Init(Config{Dir: dir, Capacity: 64, FlushInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	tr.Emit(LevelInfo, "queue.enqueue", Str("queue", "inbound"),
		Int("len", 32), Dur("dur", 2*time.Millisecond))
	tr.Emit(LevelWarn, "queue.drop", Str("queue", "inbound"), Int("len", 64))
	span := tr.StartSpan(Span{}, "go.reader")
	tr.EmitSpan(span, LevelError, "queue.error", Str("queue", "outbound"))
	tr.End(span)
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(python, append([]string{script, "--dir", dir}, args...)...)
		cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot, "PYTHONDONTWRITEBYTECODE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("python reader %v: %v\n%s", args, err, out)
		}
		return out
	}

	// Event glob + numeric field filter must match the Go query semantics.
	out := run("--event", "queue.*", "--kv", "len>=64", "--format", "jsonl")
	var filtered []Event
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ev, err := DecodeLine([]byte(line))
		if err != nil {
			t.Fatalf("decode Python reader line %q: %v", line, err)
		}
		filtered = append(filtered, ev)
	}
	if len(filtered) != 1 || filtered[0].Name != "queue.drop" {
		t.Fatalf("queue.* len>=64 = %v, want [queue.drop]", namesOf(filtered))
	}
	if filtered[0].Level != LevelWarn {
		t.Fatalf("queue.drop level = %v", filtered[0].Level)
	}
	if got, _ := filtered[0].KV["len"].(json.Number); got.String() != "64" {
		t.Fatalf("queue.drop len = %v", filtered[0].KV["len"])
	}

	// Trace correlation crosses the language boundary: Python receives a Go
	// span id and returns only events from that trace.
	out = run("--trace", tkwire.FormatID(span.TraceID), "--event", "queue.*", "--format", "jsonl")
	var byTrace []Event
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ev, err := DecodeLine([]byte(line))
		if err != nil {
			t.Fatalf("decode trace line %q: %v", line, err)
		}
		byTrace = append(byTrace, ev)
	}
	if len(byTrace) != 1 || byTrace[0].Name != "queue.error" || byTrace[0].TraceID != span.TraceID {
		t.Fatalf("trace %s = %+v, want queue.error", tkwire.FormatID(span.TraceID), byTrace)
	}

	// Aggregation must match the Go CLI's sum/avg/p95 result shape.
	out = run("--event", "queue.enqueue", "--agg", "avg", "--agg-field", "dur")
	var agg struct {
		Agg     string  `json:"agg"`
		Field   string  `json:"field"`
		Events  int     `json:"events"`
		Samples int     `json:"samples"`
		Skipped int     `json:"skipped"`
		Value   float64 `json:"value"`
	}
	if err := json.Unmarshal(out, &agg); err != nil {
		t.Fatalf("decode aggregate %q: %v", out, err)
	}
	if agg.Agg != "avg" || agg.Field != "dur" || agg.Events != 1 ||
		agg.Samples != 1 || agg.Skipped != 0 || agg.Value != 2_000_000 {
		t.Fatalf("aggregate = %+v", agg)
	}
}
