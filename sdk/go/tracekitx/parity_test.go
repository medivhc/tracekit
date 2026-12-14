package tracekitx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

// The Go/Python parity contract is fixture-driven: both SDKs read the same
// testdata/contract-matrix.json events and the same testdata/sdk-parity.json
// case list, then the test compares their actual outputs. Unlike the
// per-surface matrix tests (which each assert against the fixture's "want"),
// this catches a Go/Python drift even when both sides still match their own
// local expectations.
type paritySpec struct {
	Version     int                   `json:"version"`
	Fixture     string                `json:"fixture"`
	Query       []parityQueryCase     `json:"query"`
	Aggregate   []parityAggregateCase `json:"aggregate"`
	Export      []parityExportCase    `json:"export"`
	Emit        parityEmitSpec        `json:"emit"`
	Differences parityDifferences     `json:"differences"`
}

type parityQueryCase struct {
	ID       string   `json:"id"`
	Event    string   `json:"event"`
	MinLevel string   `json:"min_level"`
	Levels   []string `json:"levels"`
	KV       []string `json:"kv"`
	Trace    string   `json:"trace"`
	Span     string   `json:"span"`
	Parent   string   `json:"parent"`
	SinceNS  int64    `json:"since_ns"`
	UntilNS  int64    `json:"until_ns"`
	Limit    int      `json:"limit"`
	Want     []string `json:"want"`
}

type parityAggregateCase struct {
	ID       string         `json:"id"`
	Event    string         `json:"event"`
	MinLevel string         `json:"min_level"`
	Mode     string         `json:"mode"`
	Field    string         `json:"field"`
	GroupBy  string         `json:"group_by"`
	Top      int            `json:"top"`
	Want     []parityAggRow `json:"want"`
}

type parityAggRow struct {
	Group   string  `json:"group"`
	Events  int64   `json:"events"`
	Samples int64   `json:"samples"`
	Skipped int64   `json:"skipped"`
	Value   float64 `json:"value"`
}

type parityExportCase struct {
	ID       string `json:"id"`
	Event    string `json:"event"`
	MinLevel string `json:"min_level"`
	Format   string `json:"format"`
	Limit    int    `json:"limit"`
}

type parityEmitSpec struct {
	Event string         `json:"event"`
	Level string         `json:"level"`
	KV    map[string]any `json:"kv"`
}

// parityDifferences pins the intentional Go/Python behavior differences. Each
// section records the input and the result each SDK is expected to produce, so
// a change that accidentally makes the other side converge fails here.
type parityDifferences struct {
	LevelCase     parityLevelDifference      `json:"level_case"`
	RelativeTime  parityLevelDifference      `json:"relative_time"`
	LoadEvents    parityLoadDifference       `json:"load_events"`
	QueryError    parityQueryErrorDifference `json:"query_error"`
	ExportElapsed parityElapsedDifference    `json:"export_elapsed"`
}

type parityLevelDifference struct {
	Input    string `json:"input"`
	GoOK     bool   `json:"go_ok"`
	PythonOK bool   `json:"python_ok"`
}

type parityLoadDifference struct {
	GoError            bool `json:"go_error"`
	PythonLoadEventsOK bool `json:"python_load_events_ok"`
	PythonScanError    bool `json:"python_scan_error"`
}

type parityQueryErrorDifference struct {
	GoPrefix       string `json:"go_prefix"`
	GoLocation     bool   `json:"go_location"`
	PythonLocation bool   `json:"python_location"`
}

type parityElapsedDifference struct {
	GoUnit     string `json:"go_unit"`
	PythonUnit string `json:"python_unit"`
}

type parityProbe struct {
	Query       map[string][]string       `json:"query"`
	Aggregate   map[string][]parityAggRow `json:"aggregate"`
	Export      map[string]string         `json:"export"`
	Emit        parityEmit                `json:"emit"`
	Differences parityDifferenceProbe     `json:"differences"`
}

type parityDifferenceProbe struct {
	LevelCase     parityPythonLevel   `json:"level_case"`
	RelativeTime  parityPythonLevel   `json:"relative_time"`
	LoadEvents    parityPythonLoad    `json:"load_events"`
	QueryError    parityPythonError   `json:"query_error"`
	ExportElapsed parityPythonElapsed `json:"export_elapsed"`
}

type parityPythonLevel struct {
	PythonOK bool `json:"python_ok"`
}

type parityPythonLoad struct {
	PythonLoadEventsOK bool `json:"python_load_events_ok"`
	PythonScanError    bool `json:"python_scan_error"`
}

type parityPythonError struct {
	PythonLocation bool `json:"python_location"`
}

type parityPythonElapsed struct {
	PythonUnit string `json:"python_unit"`
}

type parityEmit struct {
	Version int            `json:"v"`
	Event   string         `json:"event"`
	Level   string         `json:"level"`
	KV      map[string]any `json:"kv"`
}

func loadParitySpec(t *testing.T) paritySpec {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "sdk-parity.json"))
	if err != nil {
		t.Fatalf("read parity spec: %v", err)
	}
	var spec paritySpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("decode parity spec: %v", err)
	}
	if spec.Version != 1 || spec.Fixture != "contract-matrix.json" ||
		len(spec.Query) < 4 || len(spec.Aggregate) == 0 ||
		len(spec.Export) == 0 || spec.Emit.Event == "" ||
		spec.Differences.LevelCase.Input == "" ||
		spec.Differences.RelativeTime.Input == "" ||
		spec.Differences.QueryError.GoPrefix == "" ||
		spec.Differences.ExportElapsed.GoUnit == "" {
		t.Fatalf("unexpected parity spec: %+v", spec)
	}
	return spec
}

func runParityProbe(t *testing.T, python, fixtureDir string) parityProbe {
	t.Helper()
	pythonRoot, err := filepath.Abs(filepath.Join("..", "..", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pythonRoot, "tests", "parity_probe.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("python parity probe: %v", err)
	}
	cmd := exec.Command(python, script, fixtureDir)
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+pythonRoot,
		"PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python parity probe: %v\n%s", err, out)
	}
	var probe parityProbe
	if err := json.Unmarshal(out, &probe); err != nil {
		t.Fatalf("decode python parity probe %q: %v", out, err)
	}
	return probe
}

// parityKV reconstructs the small subset of the CLI filter grammar used by
// the parity spec. Keeping the strings in sdk-parity.json readable is worth a
// dozen lines here; the core matcher still does all the semantic work.
func parityKV(raw string) tracekit.KVFilter {
	if strings.HasPrefix(raw, "!") && !strings.ContainsAny(raw[1:], "=~<>") {
		return tracekit.KVFilter{Key: raw[1:], Op: "!exists"}
	}
	for _, op := range []string{"!=", "!~", ">=", "<=", "==", ">", "<", "=", "~"} {
		if i := strings.Index(raw, op); i > 0 {
			key := raw[:i]
			value := raw[i+len(op):]
			if op == "==" || op == "=" {
				op = ""
			}
			return tracekit.KVFilter{Key: key, Op: op, Value: value}
		}
	}
	return tracekit.KVFilter{Key: raw, Op: "exists"}
}

func parityFilter(c parityQueryCase) (tracekit.QueryFilter, error) {
	f := tracekit.QueryFilter{
		Event: c.Event,
		Limit: c.Limit,
	}
	if c.MinLevel != "" {
		level, ok := tracekit.ParseLevel(c.MinLevel)
		if !ok {
			return f, fmt.Errorf("invalid min_level %q", c.MinLevel)
		}
		f.MinLevel = &level
	}
	for _, raw := range c.Levels {
		level, ok := tracekit.ParseLevel(raw)
		if !ok {
			return f, fmt.Errorf("invalid level %q", raw)
		}
		f.Levels = append(f.Levels, level)
	}
	for _, raw := range c.KV {
		f.KV = append(f.KV, parityKV(raw))
	}
	for _, pair := range []struct {
		raw string
		dst **uint64
	}{
		{c.Trace, &f.Trace},
		{c.Span, &f.Span},
		{c.Parent, &f.Parent},
	} {
		if pair.raw == "" {
			continue
		}
		id, err := tracekit.ParseID(pair.raw)
		if err != nil {
			return f, fmt.Errorf("parse id %q: %w", pair.raw, err)
		}
		*pair.dst = &id
	}
	if c.SinceNS != 0 {
		f.Since = time.Unix(0, c.SinceNS).UTC()
	}
	if c.UntilNS != 0 {
		f.Until = time.Unix(0, c.UntilNS).UTC()
	}
	return f, nil
}

func parityAggregateFilter(c parityAggregateCase) (tracekit.QueryFilter, error) {
	q := parityQueryCase{Event: c.Event, MinLevel: c.MinLevel}
	return parityFilter(q)
}

func parityImportIDs(events []Event, bySpan map[uint64]string) []string {
	ids := make([]string, 0, len(events))
	for _, event := range events {
		if id, ok := bySpan[event.SpanID]; ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func sameParityRows(got, want []parityAggRow) error {
	if len(got) != len(want) {
		return fmt.Errorf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Group != want[i].Group ||
			got[i].Events != want[i].Events ||
			got[i].Samples != want[i].Samples ||
			got[i].Skipped != want[i].Skipped ||
			math.Abs(got[i].Value-want[i].Value) > 1e-9 {
			return fmt.Errorf("row %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	return nil
}

func canonicalJSON(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %T: %v", value, err)
	}
	return string(body)
}

func TestSDKCrossLanguageParity(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	matrix := loadSDKContractMatrix(t)
	fixtureDir := writeSDKContractMatrix(t, matrix)
	spec := loadParitySpec(t)
	probe := runParityProbe(t, python, fixtureDir)

	bySpan := make(map[uint64]string, len(matrix.Events))
	for _, event := range matrix.Events {
		id, err := tracekit.ParseID(event.Span)
		if err != nil {
			t.Fatalf("parse span %q: %v", event.Span, err)
		}
		bySpan[id] = event.ID
	}

	rt, err := Init(Config{Service: "parity", Capacity: 64})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	t.Run("query", func(t *testing.T) {
		for _, tc := range spec.Query {
			t.Run(tc.ID, func(t *testing.T) {
				f, err := parityFilter(tc)
				if err != nil {
					t.Fatal(err)
				}
				f.Dir = fixtureDir
				events, err := rt.Query(f)
				if err != nil {
					t.Fatalf("Go Query: %v", err)
				}
				got := parityImportIDs(events, bySpan)
				if !sdkSameStrings(got, tc.Want) {
					t.Fatalf("Go query = %v, want %v", got, tc.Want)
				}
				if py := probe.Query[tc.ID]; !sdkSameStrings(got, py) {
					t.Fatalf("Go query = %v, Python query = %v", got, py)
				}
			})
		}
	})

	t.Run("aggregate", func(t *testing.T) {
		for _, tc := range spec.Aggregate {
			t.Run(tc.ID, func(t *testing.T) {
				f, err := parityAggregateFilter(tc)
				if err != nil {
					t.Fatal(err)
				}
				f.Dir = fixtureDir
				var got []parityAggRow
				if tc.GroupBy != "" {
					rows, err := rt.AggregateGroups(f, tc.Mode, tc.Field, tc.GroupBy, tc.Top)
					if err != nil {
						t.Fatalf("Go AggregateGroups: %v", err)
					}
					for _, row := range rows {
						got = append(got, parityAggRow{
							Group: row.Group, Events: row.Events,
							Samples: row.Samples, Skipped: row.Skipped, Value: row.Value,
						})
					}
				} else {
					row, err := rt.Aggregate(f, tc.Mode, tc.Field)
					if err != nil {
						t.Fatalf("Go Aggregate: %v", err)
					}
					got = []parityAggRow{{
						Group: row.Group, Events: row.Events,
						Samples: row.Samples, Skipped: row.Skipped, Value: row.Value,
					}}
				}
				if err := sameParityRows(got, tc.Want); err != nil {
					t.Fatalf("Go aggregate: %v", err)
				}
				if err := sameParityRows(got, probe.Aggregate[tc.ID]); err != nil {
					t.Fatalf("Go/Python aggregate: %v", err)
				}
			})
		}
	})

	t.Run("export", func(t *testing.T) {
		for _, tc := range spec.Export {
			t.Run(tc.ID, func(t *testing.T) {
				f := tracekit.QueryFilter{Event: tc.Event, Limit: tc.Limit}
				if tc.MinLevel != "" {
					level, ok := tracekit.ParseLevel(tc.MinLevel)
					if !ok {
						t.Fatalf("invalid min_level %q", tc.MinLevel)
					}
					f.MinLevel = &level
				}
				f.Dir = fixtureDir
				var buf bytes.Buffer
				if _, err := rt.Export(&buf, f, ExportOptions{Format: tc.Format}); err != nil {
					t.Fatalf("Go Export: %v", err)
				}
				if buf.Len() == 0 {
					t.Fatal("Go export is empty")
				}
				if py := probe.Export[tc.ID]; buf.String() != py {
					t.Fatalf("Go/Python export bytes differ (%d vs %d):\nGo:\n%s\nPython:\n%s",
						buf.Len(), len(py), buf.String(), py)
				}
			})
		}
	})

	t.Run("emit", func(t *testing.T) {
		dir := t.TempDir()
		emitRT, err := Init(Config{Dir: dir, Service: "parity", Capacity: 64})
		if err != nil {
			t.Fatalf("Init emit: %v", err)
		}
		defer emitRT.Close()
		kv := spec.Emit.KV
		level, ok := tracekit.ParseLevel(spec.Emit.Level)
		if !ok {
			t.Fatalf("invalid emit level %q", spec.Emit.Level)
		}
		emitRT.EmitRoot(level, spec.Emit.Event,
			Str("domain", kv["domain"].(string)),
			Int("len", int64(kv["len"].(float64))),
			Dur("wait", time.Duration(kv["wait"].(float64))),
			Bool("ok", kv["ok"].(bool)),
			Float("ratio", kv["ratio"].(float64)),
		)
		if err := emitRT.Close(); err != nil {
			t.Fatalf("Close emit: %v", err)
		}
		events, err := emitRT.Query(QueryFilter{Dir: dir, Event: spec.Emit.Event})
		if err != nil {
			t.Fatalf("query emitted event: %v", err)
		}
		if len(events) != 1 {
			t.Fatalf("emit matched %d events, want 1", len(events))
		}
		event := events[0]
		got := parityEmit{
			Version: event.Version,
			Event:   event.Name,
			Level:   event.Level.String(),
			KV:      event.KV,
		}
		if got.Version != probe.Emit.Version ||
			got.Event != probe.Emit.Event ||
			got.Level != probe.Emit.Level {
			t.Fatalf("Go emit = %+v, Python emit = %+v", got, probe.Emit)
		}
		if goKV, pyKV := canonicalJSON(t, got.KV), canonicalJSON(t, probe.Emit.KV); goKV != pyKV {
			t.Fatalf("emit kv differs:\nGo:     %s\nPython: %s", goKV, pyKV)
		}
	})

	// The differences subtest is the other half of the parity contract: instead
	// of requiring identical output, it pins the few places where the SDKs
	// intentionally disagree. A change that silently makes both sides behave
	// the same way (or swaps which side is lenient) fails here.
	t.Run("differences", func(t *testing.T) {
		d := spec.Differences

		t.Run("level case", func(t *testing.T) {
			_, goOK := tracekit.ParseLevel(d.LevelCase.Input)
			if goOK != d.LevelCase.GoOK {
				t.Fatalf("Go ParseLevel(%q) = %v, want %v", d.LevelCase.Input, goOK, d.LevelCase.GoOK)
			}
			if probe.Differences.LevelCase.PythonOK != d.LevelCase.PythonOK {
				t.Fatalf("Python level parse = %v, want %v", probe.Differences.LevelCase.PythonOK, d.LevelCase.PythonOK)
			}
		})

		t.Run("relative time", func(t *testing.T) {
			_, err := tracekit.ParseTime(d.RelativeTime.Input)
			if goOK := err == nil; goOK != d.RelativeTime.GoOK {
				t.Fatalf("Go ParseTime(%q) ok = %v, want %v", d.RelativeTime.Input, goOK, d.RelativeTime.GoOK)
			}
			if probe.Differences.RelativeTime.PythonOK != d.RelativeTime.PythonOK {
				t.Fatalf("Python relative time ok = %v, want %v", probe.Differences.RelativeTime.PythonOK, d.RelativeTime.PythonOK)
			}
		})

		badDir := t.TempDir()
		badPath := filepath.Join(badDir, "bad.ndjson")
		if err := os.WriteFile(badPath, []byte("{not json}\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		t.Run("load events is lenient", func(t *testing.T) {
			_, err := tracekit.Query(tracekit.QueryFilter{Dir: badDir})
			if goError := err != nil; goError != d.LoadEvents.GoError {
				t.Fatalf("Go strict query error = %v, want %v (err=%v)", goError, d.LoadEvents.GoError, err)
			}
			got := probe.Differences.LoadEvents
			if got.PythonLoadEventsOK != d.LoadEvents.PythonLoadEventsOK ||
				got.PythonScanError != d.LoadEvents.PythonScanError {
				t.Fatalf("Python load/scan = %+v, want %+v", got, d.LoadEvents)
			}
		})

		t.Run("query error shape", func(t *testing.T) {
			_, err := rt.Query(QueryFilter{Dir: badDir})
			if err == nil {
				t.Fatal("Go query on malformed segment returned no error")
			}
			text := err.Error()
			if !strings.HasPrefix(text, d.QueryError.GoPrefix) {
				t.Fatalf("Go query error %q does not start with %q", text, d.QueryError.GoPrefix)
			}
			if got := strings.Contains(text, "bad.ndjson:1"); got != d.QueryError.GoLocation {
				t.Fatalf("Go query error location = %v, want %v (%q)", got, d.QueryError.GoLocation, text)
			}
			if probe.Differences.QueryError.PythonLocation != d.QueryError.PythonLocation {
				t.Fatalf("Python QueryError location = %v, want %v",
					probe.Differences.QueryError.PythonLocation, d.QueryError.PythonLocation)
			}
		})

		t.Run("export elapsed unit", func(t *testing.T) {
			var buf bytes.Buffer
			stats, err := rt.Export(&buf, tracekit.QueryFilter{Dir: fixtureDir}, ExportOptions{Format: ExportJSONL})
			if err != nil {
				t.Fatalf("Go export: %v", err)
			}
			goUnit := "other"
			if reflect.TypeOf(stats.Elapsed).String() == "time.Duration" {
				goUnit = "duration"
			}
			if goUnit != d.ExportElapsed.GoUnit {
				t.Fatalf("Go elapsed unit = %q, want %q", goUnit, d.ExportElapsed.GoUnit)
			}
			if probe.Differences.ExportElapsed.PythonUnit != d.ExportElapsed.PythonUnit {
				t.Fatalf("Python elapsed unit = %q, want %q",
					probe.Differences.ExportElapsed.PythonUnit, d.ExportElapsed.PythonUnit)
			}
		})
	})
}
