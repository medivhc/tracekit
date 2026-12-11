package tracekit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPythonSDKInterop proves the Python embed SDK writes the same NDJSON
// wire format as the Go tracer: it generates events with python3 and reads
// them back through the normal Query path, including a duration field filter.
func TestPythonSDKInterop(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pythonRoot, "examples", "emit_fixture.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("fixture script: %v", err)
	}
	dir := t.TempDir()
	cmd := exec.Command(python, script, dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python fixture: %v\n%s", err, out)
	}

	evs, err := Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	byName := make(map[string]Event, len(evs))
	for _, ev := range evs {
		byName[ev.Name] = ev
	}
	for _, name := range []string{"trace.start", "trace.stop", "fixture.root",
		"span.start", "span.end", "fixture.job.done", "fixture.job.error"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("event %q missing; got %v", name, namesOf(evs))
		}
	}
	root := byName["fixture.root"]
	if root.KV["lang"] != "python" {
		t.Fatalf("root kv = %v", root.KV)
	}
	done := byName["fixture.job.done"]
	if done.Level != LevelInfo || done.TraceID == 0 || done.SpanID == 0 {
		t.Fatalf("done event = %+v", done)
	}
	if done.KV["domain"] != "edge.example" || done.KV["ok"] != true {
		t.Fatalf("done kv = %v", done.KV)
	}
	if num, ok := done.KV["len"].(json.Number); !ok || num.String() != "42" {
		t.Fatalf("len = %v", done.KV["len"])
	}
	if num, ok := done.KV["dur"].(json.Number); !ok || num.String() != "1500000" {
		t.Fatalf("dur = %v", done.KV["dur"])
	}
	start := byName["span.start"]
	if start.TraceID != done.TraceID || start.SpanID != done.SpanID {
		t.Fatalf("span correlation mismatch: start=%+v done=%+v", start, done)
	}
	end := byName["span.end"]
	if end.TraceID != done.TraceID || end.SpanID != done.SpanID {
		t.Fatalf("span end correlation mismatch: end=%+v done=%+v", end, done)
	}
	if _, ok := end.KV["dur"]; !ok {
		t.Fatalf("span.end missing dur: %v", end.KV)
	}
	// Go tracekit.End writes only dur; Python must not add a name field.
	if _, ok := end.KV["name"]; ok {
		t.Fatalf("span.end should not contain name: %v", end.KV)
	}
	// Go SDK Init starts the process root span before trace.start. Make sure
	// the Python SDK emits the same lifecycle event for the root.
	traceStart := byName["trace.start"]
	var rootStart *Event
	for i := range evs {
		if evs[i].Name != "span.start" {
			continue
		}
		if name, _ := evs[i].KV["name"].(string); name == "python-fixture" {
			rootStart = &evs[i]
			break
		}
	}
	if rootStart == nil {
		t.Fatalf("root span.start missing; events = %v", namesOf(evs))
	}
	if rootStart.TraceID != traceStart.TraceID || rootStart.SpanID != traceStart.SpanID {
		t.Fatalf("root span mismatch: start=%+v trace.start=%+v", *rootStart, traceStart)
	}
	errEv := byName["fixture.job.error"]
	if errEv.Level != LevelError {
		t.Fatalf("error level = %v", errEv.Level)
	}
	if msg, _ := errEv.KV["error"].(string); !strings.Contains(msg, "simulated failure") {
		t.Fatalf("error field = %v", errEv.KV["error"])
	}

	filtered, err := Query(QueryFilter{Dir: dir, KV: []KVFilter{{Key: "dur", Value: "1ms", Op: ">="}}})
	if err != nil {
		t.Fatalf("duration query: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Name != "fixture.job.done" {
		t.Fatalf("dur>=1ms = %v, want fixture.job.done", namesOf(filtered))
	}
}

func namesOf(evs []Event) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.Name)
	}
	return out
}
