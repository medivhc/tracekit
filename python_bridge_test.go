package tracekit_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
)

func t47Line(tsNS int64, level, event, kv string) string {
	return fmt.Sprintf(
		`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x10","span":"0x11","parent":"0","event":%q,"kv":{%s}}`,
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level, event, kv)
}

func t47Write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func t47Python(t *testing.T, work, body string, args ...string) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(work, fmt.Sprintf("t47_%d.py", time.Now().UnixNano()))
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(python, append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+pythonRoot,
		"PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python bridge script: %v\n%s", err, out)
	}
	return string(out)
}

// TestPythonBridgeInterop proves the SQLite bridge contract is truly shared:
// Python creates and ingests a database that Go queries and extends, and Go
// creates a database that Python queries and extends. The schema, source
// offsets, query matching and stats must agree across both implementations.
func TestPythonBridgeInterop(t *testing.T) {
	work := t.TempDir()

	// Direction 1: Python creates the database, Go reads and writes it.
	traces := filepath.Join(work, "py-traces")
	dbPath := filepath.Join(traces, "trace.db")
	t47Write(t, filepath.Join(traces, "seg-0001.ndjson"),
		t47Line(1000, "info", "http.request", `"path":"/a","status":200`),
		t47Line(2000, "warn", "queue.drop", `"len":64,"queue":"inbound"`),
	)
	out := t47Python(t, work, `
import json, sys
from tracekit_embed.bridge import Store

db, traces = sys.argv[1], sys.argv[2]
store = Store(db)
try:
    results = store.sync_dir(traces)
    rows = list(store.rows())
    print(json.dumps({
        "inserted": sum(r.inserted for r in results),
        "names": [r.event.name for r in rows],
        "raw": rows[0].raw,
        "source": rows[0].source,
        "line_no": rows[0].line_no,
        "events": store.stats().events,
        "sources": len(store.sources()),
    }, separators=(",", ":")))
finally:
    store.close()
`, dbPath, traces)
	var pyCreated struct {
		Inserted int      `json:"inserted"`
		Names    []string `json:"names"`
		Raw      string   `json:"raw"`
		Source   string   `json:"source"`
		LineNo   int      `json:"line_no"`
		Events   int      `json:"events"`
		Sources  int      `json:"sources"`
	}
	if err := json.Unmarshal([]byte(out), &pyCreated); err != nil {
		t.Fatalf("decode Python bridge output %q: %v", out, err)
	}
	if pyCreated.Inserted != 2 || pyCreated.Events != 2 || pyCreated.Sources != 1 {
		t.Fatalf("Python bridge init = %+v", pyCreated)
	}
	if pyCreated.Names[0] != "http.request" || pyCreated.Names[1] != "queue.drop" {
		t.Fatalf("Python bridge rows = %+v", pyCreated.Names)
	}
	if pyCreated.LineNo != 1 || pyCreated.Source != filepath.Join(traces, "seg-0001.ndjson") {
		t.Fatalf("Python bridge row metadata = %+v", pyCreated)
	}
	var rawLine map[string]any
	if err := json.Unmarshal([]byte(pyCreated.Raw), &rawLine); err != nil {
		t.Fatalf("raw line from Python bridge is not JSON: %v", err)
	}

	store, err := bridge.Open(dbPath)
	if err != nil {
		t.Fatalf("Go bridge.Open(Python db): %v", err)
	}
	var goNames []string
	warn := tracekit.LevelWarn
	if _, err := store.Query(tracekit.QueryFilter{MinLevel: &warn},
		func(row bridge.Row) error {
			goNames = append(goNames, row.Event.Name)
			if row.LineNo == 0 || row.Source == "" || row.Raw == "" {
				t.Errorf("Go bridge row metadata incomplete: %+v", row)
			}
			return nil
		}); err != nil {
		t.Fatalf("Go bridge query Python db: %v", err)
	}
	if len(goNames) != 1 || goNames[0] != "queue.drop" {
		t.Fatalf("Go query on Python db = %v", goNames)
	}
	var exactNames []string
	if _, err := store.Query(tracekit.QueryFilter{
		Event:  "queue.drop",
		Levels: []tracekit.Level{tracekit.LevelWarn},
	}, func(row bridge.Row) error {
		exactNames = append(exactNames, row.Event.Name)
		return nil
	}); err != nil {
		t.Fatalf("Go exact query on Python db: %v", err)
	}
	if len(exactNames) != 1 || exactNames[0] != "queue.drop" {
		t.Fatalf("Go exact event/levels query = %v", exactNames)
	}
	st, err := store.Stats()
	if err != nil {
		t.Fatalf("Go bridge stats on Python db: %v", err)
	}
	if st.Events != 2 || st.Sources != 1 || st.Levels["warn"] != 1 {
		t.Fatalf("Go bridge stats on Python db = %+v", st)
	}
	sources, err := store.Sources()
	if err != nil {
		t.Fatalf("Go bridge sources on Python db: %v", err)
	}
	if len(sources) != 1 || sources[0].Offset != st.Bytes || sources[0].LineNo != 2 {
		t.Fatalf("Go bridge sources on Python db = %+v", sources)
	}

	// Go extends the Python-created database with a new source segment.
	seg3 := filepath.Join(traces, "seg-0002.ndjson")
	t47Write(t, seg3, t47Line(3000, "error", "queue.drop", `"len":96,"queue":"outbound"`))
	if _, err := store.Sync(seg3, bridge.SyncOptions{}); err != nil {
		t.Fatalf("Go sync into Python db: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	out = t47Python(t, work, `
import json, sys
from tracekit_embed.bridge import Store

store = Store(sys.argv[1])
try:
    print(json.dumps({
        "names": [r.event.name for r in store.rows(event="queue.*")],
        "exact": [r.event.name for r in store.rows(
            event="queue.drop", levels=["error"])],
        "levels": [r.event.name for r in store.rows(
            levels=["warn", "error"])],
        "events": store.stats().events,
        "sources": len(store.sources()),
    }, separators=(",", ":")))
finally:
    store.close()
`, dbPath)
	var pyRead struct {
		Names   []string `json:"names"`
		Exact   []string `json:"exact"`
		Levels  []string `json:"levels"`
		Events  int      `json:"events"`
		Sources int      `json:"sources"`
	}
	if err := json.Unmarshal([]byte(out), &pyRead); err != nil {
		t.Fatalf("decode Python bridge reread %q: %v", out, err)
	}
	if pyRead.Events != 3 || pyRead.Sources != 2 || len(pyRead.Names) != 2 {
		t.Fatalf("Python reread after Go sync = %+v", pyRead)
	}
	if len(pyRead.Exact) != 1 || pyRead.Exact[0] != "queue.drop" {
		t.Fatalf("Python exact event/levels query = %+v", pyRead.Exact)
	}
	if len(pyRead.Levels) != 2 {
		t.Fatalf("Python levels query = %+v", pyRead.Levels)
	}

	// Direction 2: Go creates the database, Python queries and extends it.
	goTraces := filepath.Join(work, "go-traces")
	goDB := filepath.Join(goTraces, "trace.db")
	t47Write(t, filepath.Join(goTraces, "seg-0001.ndjson"),
		t47Line(1000, "info", "http.request", `"status":200`),
	)
	goStore, err := bridge.Open(goDB)
	if err != nil {
		t.Fatalf("Go bridge.Open: %v", err)
	}
	if _, err := goStore.SyncDir(goTraces, bridge.SyncOptions{}); err != nil {
		t.Fatalf("Go sync: %v", err)
	}
	if err := goStore.Close(); err != nil {
		t.Fatal(err)
	}

	t47Write(t, filepath.Join(goTraces, "seg-0002.ndjson"),
		t47Line(2000, "warn", "queue.enqueue", `"len":32`),
	)
	out = t47Python(t, work, `
import json, sys
from tracekit_embed.bridge import Store

db, traces = sys.argv[1], sys.argv[2]
store = Store(db)
try:
    first = [r.event.name for r in store.rows()]
    results = store.sync_dir(traces)
    after = [r.event.name for r in store.rows()]
    print(json.dumps({
        "first": first,
        "inserted": [r.inserted for r in results],
        "after": after,
        "events": store.stats().events,
    }, separators=(",", ":")))
finally:
    store.close()
`, goDB, goTraces)
	var pyExtended struct {
		First    []string `json:"first"`
		Inserted []int    `json:"inserted"`
		After    []string `json:"after"`
		Events   int      `json:"events"`
	}
	if err := json.Unmarshal([]byte(out), &pyExtended); err != nil {
		t.Fatalf("decode Python extension %q: %v", out, err)
	}
	if len(pyExtended.First) != 1 || pyExtended.First[0] != "http.request" {
		t.Fatalf("Python read of Go-created db = %+v", pyExtended)
	}
	if len(pyExtended.Inserted) != 2 || pyExtended.Inserted[0] != 0 || pyExtended.Inserted[1] != 1 {
		t.Fatalf("Python sync_dir into Go-created db = %+v", pyExtended)
	}
	if pyExtended.Events != 2 || len(pyExtended.After) != 2 {
		t.Fatalf("Python extension result = %+v", pyExtended)
	}

	goStore, err = bridge.Open(goDB)
	if err != nil {
		t.Fatalf("Go reopen Python-extended db: %v", err)
	}
	defer goStore.Close()
	var names []string
	if _, err := goStore.Query(tracekit.QueryFilter{}, func(row bridge.Row) error {
		names = append(names, row.Event.Name)
		return nil
	}); err != nil {
		t.Fatalf("Go query Python-extended db: %v", err)
	}
	sort.Strings(names)
	if len(names) != 2 || names[0] != "http.request" || names[1] != "queue.enqueue" {
		t.Fatalf("Go events after Python extension = %v", names)
	}
}
