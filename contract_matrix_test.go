package tracekit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// The shared matrix in testdata/contract-matrix.json is the single source of
// truth for field-operator, event-pattern and level cases. The CLI, Go SDK and
// Python SDK each load the same file so a semantic change has to be made (and
// tested) in every surface at once.
type contractMatrix struct {
	Version        int                   `json:"version"`
	Events         []contractEvent       `json:"events"`
	FieldOperators []contractFieldCase   `json:"field_operators"`
	EventPatterns  []contractPatternCase `json:"event_patterns"`
	Levels         []contractLevelCase   `json:"levels"`
}

type contractEvent struct {
	ID     string         `json:"id"`
	Event  string         `json:"event"`
	Level  string         `json:"level"`
	Trace  string         `json:"trace"`
	Span   string         `json:"span"`
	Parent string         `json:"parent"`
	TSNS   int64          `json:"ts_ns"`
	KV     map[string]any `json:"kv"`
}

type contractFieldCase struct {
	ID      string       `json:"id"`
	Filters []string     `json:"filters"`
	KV      []contractKV `json:"kv"`
	Want    []string     `json:"want"`
}

type contractKV struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type contractPatternCase struct {
	Filter string   `json:"filter"`
	Want   []string `json:"want"`
}

type contractLevelCase struct {
	Input     string `json:"input"`
	Wire      string `json:"wire"`
	CoreValid bool   `json:"core_valid"`
}

func loadContractMatrix(t *testing.T) contractMatrix {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "contract-matrix.json"))
	if err != nil {
		t.Fatalf("read contract matrix: %v", err)
	}
	var m contractMatrix
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode contract matrix: %v", err)
	}
	if m.Version != 1 || len(m.Events) == 0 {
		t.Fatalf("unexpected contract matrix: version=%d events=%d", m.Version, len(m.Events))
	}
	return m
}

func writeContractMatrix(t *testing.T, m contractMatrix) string {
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
	if err := os.WriteFile(filepath.Join(dir, "contract.ndjson"), []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func joinLines(lines []string) string {
	out := ""
	for _, line := range lines {
		out += line + "\n"
	}
	return out
}

func eventIDs(evs []Event, byTS map[int64]string) []string {
	ids := make([]string, 0, len(evs))
	for _, ev := range evs {
		if id, ok := byTS[ev.TimeNS]; ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func sameStrings(a, b []string) bool {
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

func TestContractMatrixFieldOperators(t *testing.T) {
	m := loadContractMatrix(t)
	dir := writeContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}

	for _, tc := range m.FieldOperators {
		t.Run(tc.ID, func(t *testing.T) {
			f := QueryFilter{Dir: dir}
			for _, kv := range tc.KV {
				f.KV = append(f.KV, KVFilter{Key: kv.Key, Op: kv.Op, Value: kv.Value})
			}
			evs, err := Query(f)
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			got := eventIDs(evs, byTS)
			want := append([]string(nil), tc.Want...)
			sort.Strings(want)
			if !sameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.ID, got, want)
			}
		})
	}
}

func TestContractMatrixEventPatterns(t *testing.T) {
	m := loadContractMatrix(t)
	dir := writeContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}

	for _, tc := range m.EventPatterns {
		t.Run(tc.Filter, func(t *testing.T) {
			evs, err := Query(QueryFilter{Dir: dir, Event: tc.Filter})
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			got := eventIDs(evs, byTS)
			want := append([]string(nil), tc.Want...)
			sort.Strings(want)
			if !sameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.Filter, got, want)
			}
		})
	}
}

func TestContractMatrixCoreLevels(t *testing.T) {
	m := loadContractMatrix(t)
	for _, tc := range m.Levels {
		t.Run(tc.Input, func(t *testing.T) {
			got, ok := ParseLevel(tc.Input)
			if ok != tc.CoreValid {
				t.Fatalf("ParseLevel(%q) valid = %v, want %v", tc.Input, ok, tc.CoreValid)
			}
			if ok && got.String() != tc.Wire {
				t.Fatalf("ParseLevel(%q) = %q, want %q", tc.Input, got.String(), tc.Wire)
			}
		})
	}
}
