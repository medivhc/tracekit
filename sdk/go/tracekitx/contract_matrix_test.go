package tracekitx

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"medivhc/tracekit"
)

type sdkContractMatrix struct {
	Version        int                    `json:"version"`
	Events         []sdkContractEvent     `json:"events"`
	FieldOperators []sdkContractFieldCase `json:"field_operators"`
}

type sdkContractEvent struct {
	ID     string         `json:"id"`
	Event  string         `json:"event"`
	Level  string         `json:"level"`
	Trace  string         `json:"trace"`
	Span   string         `json:"span"`
	Parent string         `json:"parent"`
	TSNS   int64          `json:"ts_ns"`
	KV     map[string]any `json:"kv"`
}

type sdkContractFieldCase struct {
	ID string `json:"id"`
	KV []struct {
		Key   string `json:"key"`
		Op    string `json:"op"`
		Value string `json:"value"`
	} `json:"kv"`
	Want []string `json:"want"`
}

func loadSDKContractMatrix(t *testing.T) sdkContractMatrix {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "contract-matrix.json"))
	if err != nil {
		t.Fatalf("read contract matrix: %v", err)
	}
	var m sdkContractMatrix
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode contract matrix: %v", err)
	}
	if m.Version != 1 || len(m.Events) == 0 {
		t.Fatalf("unexpected contract matrix: version=%d events=%d", m.Version, len(m.Events))
	}
	return m
}

func writeSDKContractMatrix(t *testing.T, m sdkContractMatrix) string {
	t.Helper()
	dir := t.TempDir()
	var lines []string
	for _, ev := range m.Events {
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
			t.Fatalf("marshal %s: %v", ev.ID, err)
		}
		lines = append(lines, string(line))
	}
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "contract.ndjson"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func sdkIDs(evs []Event, byTS map[int64]string) []string {
	ids := make([]string, 0, len(evs))
	for _, ev := range evs {
		if id, ok := byTS[ev.TimeNS]; ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func sdkSameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSDKContractFieldOperators(t *testing.T) {
	m := loadSDKContractMatrix(t)
	dir := writeSDKContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}

	rt, err := Init(Config{Service: "contract", Capacity: 64})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	for _, tc := range m.FieldOperators {
		t.Run(tc.ID, func(t *testing.T) {
			f := QueryFilter{Dir: dir}
			for _, kv := range tc.KV {
				f.KV = append(f.KV, KVFilter{Key: kv.Key, Op: kv.Op, Value: kv.Value})
			}
			evs, err := rt.Query(f)
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			got := sdkIDs(evs, byTS)
			want := append([]string(nil), tc.Want...)
			sort.Strings(want)
			if !sdkSameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.ID, got, want)
			}
		})
	}
}

func TestSDKContractTimeWindowIsInclusive(t *testing.T) {
	m := loadSDKContractMatrix(t)
	dir := writeSDKContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}
	rt, err := Init(Config{Service: "contract", Capacity: 16})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	since := time.Unix(0, m.Events[1].TSNS)
	until := time.Unix(0, m.Events[2].TSNS)
	evs, err := rt.Query(QueryFilter{Dir: dir, Since: since, Until: until})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	got := sdkIDs(evs, byTS)
	want := []string{m.Events[1].ID, m.Events[2].ID}
	sort.Strings(want)
	if !sdkSameStrings(got, want) {
		t.Fatalf("time window = %v, want %v (inclusive bounds)", got, want)
	}
}

func TestSDKContractDefaultsToRuntimeDir(t *testing.T) {
	dir := t.TempDir()
	line, err := json.Marshal(map[string]any{
		"v":      1,
		"ts":     time.Unix(0, 1700000000000000000).UTC().Format(time.RFC3339Nano),
		"ts_ns":  int64(1700000000000000000),
		"level":  "info",
		"trace":  "0x1",
		"span":   "0x1",
		"parent": "0",
		"event":  "contract.default",
		"kv":     map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "contract.ndjson"), append(line, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	rt, err := Init(Config{Service: "contract", Dir: dir, Capacity: 16})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	evs, err := rt.Query(QueryFilter{Event: "contract.default"})
	if err != nil {
		t.Fatalf("Query default dir: %v", err)
	}
	if len(evs) != 1 || evs[0].Name != "contract.default" {
		t.Fatalf("default-dir events = %+v, want one contract.default", evs)
	}
}

func TestSDKContractQueryErrorSemantics(t *testing.T) {
	rt, err := Init(Config{Service: "contract", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	missing := filepath.Join(t.TempDir(), "missing.ndjson")
	_, err = rt.Query(QueryFilter{Files: []string{missing}})
	if err == nil {
		t.Fatal("Query on missing file returned nil error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Query error = %v, want fs.ErrNotExist", err)
	}
	if len(err.Error()) < len("tracekitx: query:") || err.Error()[:len("tracekitx: query:")] != "tracekitx: query:" {
		t.Fatalf("Query error = %q, want tracekitx: query: prefix", err)
	}
}

func TestSDKContractCloseSemantics(t *testing.T) {
	rt, err := Init(Config{Service: "contract", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !rt.Closed() || rt.Enabled() {
		t.Fatalf("after Close: Closed=%v Enabled=%v", rt.Closed(), rt.Enabled())
	}
	if err := rt.Flush(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Flush after Close = %v, want ErrClosed", err)
	}
	before := rt.Rejected()
	rt.EmitRoot(LevelError, "after.close")
	if got := rt.Rejected(); got != before+1 {
		t.Fatalf("Rejected after Close = %d, want %d", got, before+1)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestSDKContractPythonFieldOperators(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	m := loadSDKContractMatrix(t)
	matrixPath, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "contract-matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	pythonRoot, err := filepath.Abs(filepath.Join("..", "..", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pythonRoot, "examples", "emit_contract_fixture.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("python contract fixture: %v", err)
	}
	dir := t.TempDir()
	cmd := exec.Command(python, script, matrixPath, dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python contract fixture: %v\n%s", err, out)
	}

	bySpan := make(map[uint64]string, len(m.Events))
	for _, ev := range m.Events {
		id, err := tracekit.ParseID(ev.Span)
		if err != nil {
			t.Fatalf("parse span %q: %v", ev.Span, err)
		}
		bySpan[id] = ev.ID
	}

	rt, err := Init(Config{Service: "contract-python", Capacity: 64})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	for _, tc := range m.FieldOperators {
		t.Run(tc.ID, func(t *testing.T) {
			f := QueryFilter{Dir: dir}
			for _, kv := range tc.KV {
				f.KV = append(f.KV, KVFilter{Key: kv.Key, Op: kv.Op, Value: kv.Value})
			}
			evs, err := rt.Query(f)
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			var got []string
			for _, ev := range evs {
				if id, ok := bySpan[ev.SpanID]; ok {
					got = append(got, id)
				}
			}
			sort.Strings(got)
			want := append([]string(nil), tc.Want...)
			sort.Strings(want)
			if !sdkSameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.ID, got, want)
			}
		})
	}
}
