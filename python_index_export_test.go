package tracekit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPythonIndexAndExportInterop exercises the shared on-disk contracts in
// both directions: Python builds an index Go can load, Go builds an index
// Python can load, and both exporters produce lines the other reader decodes.
func TestPythonIndexAndExportInterop(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	tr, err := Init(Config{Dir: dir, Capacity: 64, FlushInterval: 5 * time.Millisecond})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	tr.Emit(LevelInfo, "queue.enqueue", Str("queue", "inbound"), Int("len", 32))
	tr.Emit(LevelWarn, "queue.drop", Str("queue", "inbound"), Int("len", 64))
	tr.Emit(LevelError, "http.fail", Int("status", 500))
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	work := t.TempDir()
	writePython := func(name, body string) string {
		t.Helper()
		path := filepath.Join(work, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	runPython := func(script string, args ...string) string {
		t.Helper()
		cmd := exec.Command(python, append([]string{script}, args...)...)
		cmd.Env = append(os.Environ(),
			"PYTHONPATH="+pythonRoot,
			"PYTHONDONTWRITEBYTECODE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("python %s %v: %v\n%s", filepath.Base(script), args, err, out)
		}
		return string(out)
	}

	buildPython := writePython("build_index.py", `
import sys
from tracekit_embed import Reader

reader = Reader(sys.argv[1])
idx = reader.build_index()
idx.save(sys.argv[2])
stats = reader.export_file(sys.argv[3], event="queue.*", index=idx)
print(stats.written)
`)
	outPrefix := filepath.Join(work, "python")
	stdout := runPython(buildPython, dir,
		outPrefix+".index.json", outPrefix+".jsonl")
	if strings.TrimSpace(stdout) != "2" {
		t.Fatalf("python export wrote %q events, want 2", stdout)
	}

	pyIndex, err := LoadSegmentIndex(outPrefix + ".index.json")
	if err != nil {
		t.Fatalf("Go LoadSegmentIndex(Python): %v", err)
	}
	if len(pyIndex.Segments) != 1 {
		t.Fatalf("Python index has %d segments, want 1", len(pyIndex.Segments))
	}
	plain, err := Query(QueryFilter{Dir: dir, Event: "queue.*"})
	if err != nil {
		t.Fatal(err)
	}
	indexed, err := Query(QueryFilter{Dir: dir, Event: "queue.*", Index: pyIndex})
	if err != nil {
		t.Fatal(err)
	}
	if len(indexed) != len(plain) || len(indexed) != 2 {
		t.Fatalf("Go query with Python index = %d events, want %d", len(indexed), len(plain))
	}

	raw, err := os.ReadFile(outPrefix + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var goBuf bytes.Buffer
	if _, err := Export(&goBuf, QueryFilter{Dir: dir, Event: "queue.*"},
		ExportOptions{Format: ExportJSONL}); err != nil {
		t.Fatalf("Go Export: %v", err)
	}
	if !bytes.Equal(raw, goBuf.Bytes()) {
		t.Fatalf("Python/Go jsonl bytes differ:\nPython:\n%s\nGo:\n%s", raw, goBuf.Bytes())
	}
	var exported []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		ev, err := DecodeLine([]byte(line))
		if err != nil {
			t.Fatalf("Go decode Python export %q: %v", line, err)
		}
		exported = append(exported, ev.Name)
	}
	if strings.Join(exported, ",") != "queue.enqueue,queue.drop" {
		t.Fatalf("Python export events = %v", exported)
	}

	// The reverse direction: Go writes the index and JSONL export, Python
	// loads the index and reads the export with the same filter.
	goIndex, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	goIndexPath := filepath.Join(work, "go.index.json")
	if err := goIndex.Save(goIndexPath); err != nil {
		t.Fatal(err)
	}
	goExportPath := filepath.Join(work, "go.jsonl")
	if _, err := ExportFile(goExportPath, QueryFilter{Dir: dir, Event: "queue.*"},
		ExportOptions{Format: ExportJSONL}); err != nil {
		t.Fatal(err)
	}

	readPython := writePython("read_index.py", `
import json
import sys
from tracekit_embed import Reader, load_segment_index

idx = load_segment_index(sys.argv[1])
reader = Reader(sys.argv[2])
events = reader.query(event="queue.*", index=idx)
exported = Reader(files=[sys.argv[3]]).query()
check = reader.check_index(idx)
print(json.dumps({
    "indexed": len(idx.segments),
    "events": [e.name for e in events],
    "exported": [e.name for e in exported],
    "check": check.to_dict(),
}, separators=(",", ":")))
`)
	out := runPython(readPython, goIndexPath, dir, goExportPath)
	var got struct {
		Indexed  int      `json:"indexed"`
		Events   []string `json:"events"`
		Exported []string `json:"exported"`
		Check    struct {
			OK        bool `json:"ok"`
			Fresh     int  `json:"fresh"`
			Stale     int  `json:"stale"`
			Missing   int  `json:"missing"`
			Untracked int  `json:"untracked"`
		} `json:"check"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &got); err != nil {
		t.Fatalf("decode Python result %q: %v", out, err)
	}
	if got.Indexed != 1 || strings.Join(got.Events, ",") != "queue.enqueue,queue.drop" {
		t.Fatalf("Python query with Go index = %+v", got)
	}
	if strings.Join(got.Exported, ",") != "queue.enqueue,queue.drop" {
		t.Fatalf("Python read of Go export = %+v", got)
	}
	if !got.Check.OK || got.Check.Fresh != 1 || got.Check.Stale != 0 {
		t.Fatalf("Python check of Go index = %+v", got.Check)
	}

	// Growing the segment invalidates the Go-written cache; the Python check
	// must agree with the Go check on the exact status.
	segments, err := Files(QueryFilter{Dir: dir})
	if err != nil || len(segments) != 1 {
		t.Fatalf("Files(%s) = %v, %v", dir, segments, err)
	}
	fh, err := os.OpenFile(segments[0], os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString(`{"v":1,"ts_ns":5000,"level":"info","event":"queue.enqueue","kv":{}}` + "\n"); err != nil {
		fh.Close()
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	goCheck, err := goIndex.Check(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Go check after append: %v", err)
	}
	if goCheck.OK() || goCheck.Stale != 1 {
		t.Fatalf("Go check after append = %+v", goCheck)
	}

	checkPython := writePython("check_index.py", `
import json
import sys
from tracekit_embed import Reader, load_segment_index

check = Reader(sys.argv[2]).check_index(load_segment_index(sys.argv[1]))
print(json.dumps({"ok": check.ok, "fresh": check.fresh, "stale": check.stale}, separators=(",", ":")))
`)
	out = runPython(checkPython, goIndexPath, dir)
	var stale struct {
		OK    bool `json:"ok"`
		Fresh int  `json:"fresh"`
		Stale int  `json:"stale"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &stale); err != nil {
		t.Fatalf("decode Python stale check %q: %v", out, err)
	}
	if stale.OK || stale.Stale != 1 || stale.Fresh != 0 {
		t.Fatalf("Python stale check = %+v, want stale=1", stale)
	}
}
