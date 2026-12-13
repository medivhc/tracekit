package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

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

// expectedRows is the dataset shared with sdk/python/examples/aggregate_report.py.
// Keeping the numbers here makes a change in either emitter or in the
// aggregation semantics fail loudly instead of drifting between languages.
var (
	expectedCount = []tracekitx.AggResult{
		{Agg: "count", GroupBy: "event", Group: "demo.db.query", Events: 3, Samples: 3, Value: 3},
		{Agg: "count", GroupBy: "event", Group: "demo.http.request", Events: 3, Samples: 3, Value: 3},
		{Agg: "count", GroupBy: "event", Group: "demo.queue.enqueue", Events: 2, Samples: 2, Value: 2},
	}
	expectedSumBytes = []tracekitx.AggResult{
		{Agg: "sum", Field: "bytes", GroupBy: "event", Group: "demo.http.request", Events: 3, Samples: 3, Value: 600},
		{Agg: "sum", Field: "bytes", GroupBy: "event", Group: "demo.db.query", Events: 3, Samples: 3, Value: 180},
		{Agg: "sum", Field: "bytes", GroupBy: "event", Group: "demo.queue.enqueue", Events: 2, Samples: 2, Value: 30},
	}
	expectedP95Dur = []tracekitx.AggResult{
		{Agg: "p95", Field: "dur", GroupBy: "event", Group: "demo.db.query", Events: 3, Samples: 2, Skipped: 1, Value: 20e6},
		{Agg: "p95", Field: "dur", GroupBy: "event", Group: "demo.http.request", Events: 3, Samples: 3, Value: 6e6},
		{Agg: "p95", Field: "dur", GroupBy: "event", Group: "demo.queue.enqueue", Events: 2, Samples: 2, Value: 3e6},
	}
)

func TestRunWritesDeterministicDataset(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	for _, dir := range []string{dirA, dirB} {
		var out bytes.Buffer
		if err := run(dir, false, true, &out); err != nil {
			t.Fatalf("run(%s): %v", dir, err)
		}
		var rep report
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("decode report: %v\n%s", err, out.String())
		}
		if rep.DatasetEvents != 8 {
			t.Fatalf("dataset events = %d, want 8", rep.DatasetEvents)
		}
		if !reflect.DeepEqual(rep.Groups["count"], expectedCount) {
			t.Fatalf("count groups = %+v, want %+v", rep.Groups["count"], expectedCount)
		}
		if !reflect.DeepEqual(rep.Groups["sum_bytes"], expectedSumBytes) {
			t.Fatalf("sum bytes = %+v, want %+v", rep.Groups["sum_bytes"], expectedSumBytes)
		}
		if !reflect.DeepEqual(rep.Groups["p95_dur"], expectedP95Dur) {
			t.Fatalf("p95 dur = %+v, want %+v", rep.Groups["p95_dur"], expectedP95Dur)
		}
		if len(rep.Top2) != 2 || rep.Top2[0].Group != "demo.db.query" ||
			rep.Top2[1].Group != "demo.http.request" {
			t.Fatalf("top2 = %+v, want db.query,http.request", rep.Top2)
		}
		files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no segments under %s", dir)
		}
	}

	// Both runs persisted the same business events, even though timestamps and
	// segment names may differ.
	events := func(dir string) map[string]int {
		all, err := tracekit.Query(tracekit.QueryFilter{Dir: dir, Event: "demo.*"})
		if err != nil {
			t.Fatalf("query %s: %v", dir, err)
		}
		out := map[string]int{}
		for _, ev := range all {
			out[ev.Name]++
		}
		return out
	}
	want := map[string]int{"demo.http.request": 3, "demo.db.query": 3, "demo.queue.enqueue": 2}
	if got := events(dirA); !reflect.DeepEqual(got, want) {
		t.Fatalf("run A events = %v, want %v", got, want)
	}
	if got := events(dirB); !reflect.DeepEqual(got, want) {
		t.Fatalf("run B events = %v, want %v", got, want)
	}
}

func TestCommandRunsEndToEnd(t *testing.T) {
	root := repoRoot(t)
	bin := filepath.Join(t.TempDir(), "sdk-aggregate")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./example/sdk-aggregate")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./example/sdk-aggregate: %v\n%s", err, out)
	}

	dir := t.TempDir()
	runCmd := func(args ...string) (string, string) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = root
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s %s: %v\n%s", bin, strings.Join(args, " "), err, stderr.String())
		}
		return stdout.String(), stderr.String()
	}

	jsonOut, stderr := runCmd("-dir", dir, "-json")
	if stderr != "" {
		t.Fatalf("-json wrote to stderr: %q", stderr)
	}
	var rep report
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("-json is not one JSON document: %v\n%s", err, jsonOut)
	}
	if rep.Scalar["p95"].Value != 20e6 || rep.Scalar["p95"].Samples != 7 {
		t.Fatalf("scalar p95 = %+v, want value 20ms over 7 samples", rep.Scalar["p95"])
	}

	textOut, stderr := runCmd("-dir", dir, "-read-only")
	if stderr != "" {
		t.Fatalf("-read-only wrote to stderr: %q", stderr)
	}
	for _, want := range []string{
		"dataset events=8",
		"count by event:",
		"  demo.db.query: 3 (events=3 samples=3 skipped=0)",
		"p95 dur by event:",
		"  demo.db.query: 20000000 (events=3 samples=2 skipped=1)",
	} {
		if !strings.Contains(textOut, want) {
			t.Fatalf("text output missing %q:\n%s", want, textOut)
		}
	}

	readOnlyJSON, stderr := runCmd("-dir", dir, "-read-only", "-json")
	if stderr != "" {
		t.Fatalf("-read-only -json wrote to stderr: %q", stderr)
	}
	if readOnlyJSON != jsonOut {
		t.Fatalf("read-only report drifted:\nwrite: %s\nread : %s", jsonOut, readOnlyJSON)
	}
}

// TestAggregateMatchesPythonSDK reads the Go example's segments with the Python
// SDK and compares every scalar, group and top-N row. This is the end-to-end
// check that the two SDKs agree on real files, not only on hand-built events.
func TestAggregateMatchesPythonSDK(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	root := repoRoot(t)
	pythonRoot := filepath.Join(root, "sdk", "python")
	if _, err := os.Stat(filepath.Join(pythonRoot, "tracekit_embed", "__init__.py")); err != nil {
		t.Fatalf("python SDK: %v", err)
	}

	dir := t.TempDir()
	var out bytes.Buffer
	if err := run(dir, false, true, &out); err != nil {
		t.Fatalf("run: %v", err)
	}
	var goRep report
	if err := json.Unmarshal(out.Bytes(), &goRep); err != nil {
		t.Fatal(err)
	}

	script := `
import json, sys
from tracekit_embed import Reader

reader = Reader(sys.argv[1])
event = "demo.*"
print(json.dumps({
    "dataset_events": reader.aggregate(mode="count", event=event).events,
    "scalar": {
        "count": reader.aggregate(mode="count", event=event).to_dict(),
        "sum": reader.aggregate(mode="sum", field="dur", event=event).to_dict(),
        "avg": reader.aggregate(mode="avg", field="dur", event=event).to_dict(),
        "p95": reader.aggregate(mode="p95", field="dur", event=event).to_dict(),
    },
    "groups": {
        "count": [r.to_dict() for r in reader.aggregate_groups(
            mode="count", group_by="event", event=event)],
        "sum_bytes": [r.to_dict() for r in reader.aggregate_groups(
            mode="sum", field="bytes", group_by="event", event=event)],
        "p95_dur": [r.to_dict() for r in reader.aggregate_groups(
            mode="p95", field="dur", group_by="event", event=event)],
    },
    "top2": [r.to_dict() for r in reader.aggregate_groups(
        mode="count", group_by="event", top=2, event=event)],
}, sort_keys=True))
`
	cmd := exec.Command(python, "-c", script, dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	pyOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python aggregate: %v\n%s", err, pyOut)
	}
	var py report
	if err := json.Unmarshal(pyOut, &py); err != nil {
		t.Fatalf("decode python report: %v\n%s", err, pyOut)
	}

	if py.DatasetEvents != goRep.DatasetEvents {
		t.Fatalf("dataset events go=%d python=%d", goRep.DatasetEvents, py.DatasetEvents)
	}
	if !reflect.DeepEqual(py.Scalar, goRep.Scalar) {
		t.Fatalf("scalar go=%+v python=%+v", goRep.Scalar, py.Scalar)
	}
	if !reflect.DeepEqual(py.Groups, goRep.Groups) {
		t.Fatalf("groups go=%+v python=%+v", goRep.Groups, py.Groups)
	}
	if !reflect.DeepEqual(py.Top2, goRep.Top2) {
		t.Fatalf("top2 go=%+v python=%+v", goRep.Top2, py.Top2)
	}
}

// TestPythonExampleReadByGoSDK is the reverse direction of
// TestAggregateMatchesPythonSDK: the Python example writes the segments and the
// Go SDK aggregates them. Both examples intentionally emit the same event mix,
// so the pinned expectations apply unchanged.
func TestPythonExampleReadByGoSDK(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	root := repoRoot(t)
	pythonRoot := filepath.Join(root, "sdk", "python")
	script := filepath.Join(pythonRoot, "examples", "aggregate_report.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("python example: %v", err)
	}

	dir := t.TempDir()
	cmd := exec.Command(python, script, "--dir", dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	pyOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python example: %v\n%s", err, pyOut)
	}
	if !strings.Contains(string(pyOut), "dataset events=8") {
		t.Fatalf("python example output:\n%s", pyOut)
	}

	var out bytes.Buffer
	if err := run(dir, true, true, &out); err != nil {
		t.Fatalf("go run(read-only): %v", err)
	}
	var rep report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode go report: %v\n%s", err, out.String())
	}
	if rep.DatasetEvents != 8 {
		t.Fatalf("dataset events = %d, want 8", rep.DatasetEvents)
	}
	if !reflect.DeepEqual(rep.Groups["count"], expectedCount) {
		t.Fatalf("count groups = %+v, want %+v", rep.Groups["count"], expectedCount)
	}
	if !reflect.DeepEqual(rep.Groups["sum_bytes"], expectedSumBytes) {
		t.Fatalf("sum bytes = %+v, want %+v", rep.Groups["sum_bytes"], expectedSumBytes)
	}
	if !reflect.DeepEqual(rep.Groups["p95_dur"], expectedP95Dur) {
		t.Fatalf("p95 dur = %+v, want %+v", rep.Groups["p95_dur"], expectedP95Dur)
	}
}
