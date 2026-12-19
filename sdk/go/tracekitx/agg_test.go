package tracekitx

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

func aggFixture(t *testing.T) (*Runtime, string) {
	t.Helper()
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 1024, Service: "agg"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	rt.EmitRoot(LevelInfo, "agg.one", Dur("dur", 10*time.Millisecond), Int("n", 1), Str("phase", "open"))
	rt.EmitRoot(LevelWarn, "agg.two", Dur("dur", 20*time.Millisecond), Int("n", 2), Str("phase", "open"))
	rt.EmitRoot(LevelError, "agg.three", Str("dur", "30ms"), Int("n", 3), Str("phase", "closed"))
	rt.EmitRoot(LevelInfo, "agg.four", Str("dur", "not-a-number"), Str("phase", "open"))
	rt.EmitRoot(LevelInfo, "agg.five")
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	return rt, dir
}

func sortedAggJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return string(b)
}

func TestAggregateScalarModes(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	// The empty filter defaults to the runtime directory, just like Query.
	cases := []struct {
		mode    string
		events  int64
		samples int64
		skipped int64
		value   float64
		field   string
	}{
		{AggCount, 5, 5, 0, 5, ""},
		{AggSum, 5, 3, 2, 60e6, "dur"},
		{AggAvg, 5, 3, 2, 20e6, "dur"},
		{AggP50, 5, 3, 2, 20e6, "dur"},
		{AggP90, 5, 3, 2, 30e6, "dur"},
		{AggP95, 5, 3, 2, 30e6, "dur"},
		{AggP99, 5, 3, 2, 30e6, "dur"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			got, err := rt.Aggregate(tracekit.QueryFilter{Event: "agg.*"}, tc.mode, "dur")
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if got.Agg != tc.mode || got.Field != tc.field {
				t.Fatalf("Agg/Field = %q/%q, want %q/%q", got.Agg, got.Field, tc.mode, tc.field)
			}
			if got.Events != tc.events || got.Samples != tc.samples || got.Skipped != tc.skipped {
				t.Fatalf("counters = events=%d samples=%d skipped=%d, want %d/%d/%d",
					got.Events, got.Samples, got.Skipped, tc.events, tc.samples, tc.skipped)
			}
			if got.Value != tc.value {
				t.Fatalf("value = %v, want %v", got.Value, tc.value)
			}
			if got.GroupBy != "" || got.Group != "" {
				t.Fatalf("scalar row has group fields: %+v", got)
			}
		})
	}
}

func TestAggregateGroupsSortAndTop(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	byLevel, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "agg.*"}, AggCount, "dur", "level", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(level): %v", err)
	}
	wantLevels := []AggResult{
		{Agg: AggCount, GroupBy: "level", Group: "info", Events: 3, Samples: 3, Value: 3},
		{Agg: AggCount, GroupBy: "level", Group: "error", Events: 1, Samples: 1, Value: 1},
		{Agg: AggCount, GroupBy: "level", Group: "warn", Events: 1, Samples: 1, Value: 1},
	}
	if !reflect.DeepEqual(byLevel, wantLevels) {
		t.Fatalf("level rows = %s, want %s", sortedAggJSON(t, byLevel), sortedAggJSON(t, wantLevels))
	}

	top, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "agg.*"}, AggCount, "dur", "level", 2)
	if err != nil {
		t.Fatalf("AggregateGroups(top): %v", err)
	}
	if !reflect.DeepEqual(top, wantLevels[:2]) {
		t.Fatalf("top rows = %s", sortedAggJSON(t, top))
	}

	byPhase, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "agg.*"}, AggAvg, "dur", "kv:phase", 0)
	if err != nil {
		t.Fatalf("AggregateGroups(kv): %v", err)
	}
	wantPhase := []AggResult{
		// closed has the largest average, then open, then the missing group.
		{Agg: AggAvg, Field: "dur", GroupBy: "kv:phase", Group: "closed",
			Events: 1, Samples: 1, Value: 30e6},
		{Agg: AggAvg, Field: "dur", GroupBy: "kv:phase", Group: "open",
			Events: 3, Samples: 2, Skipped: 1, Value: 15e6},
		{Agg: AggAvg, Field: "dur", GroupBy: "kv:phase", Group: "(missing)",
			Events: 1, Samples: 0, Skipped: 1, Value: 0},
	}
	if !reflect.DeepEqual(byPhase, wantPhase) {
		t.Fatalf("phase rows = %s, want %s", sortedAggJSON(t, byPhase), sortedAggJSON(t, wantPhase))
	}
}

func TestAggregateGroupKeysCoverAllDimensions(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 64, Service: "keys"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "keys.one", Int("n", 1))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	for _, groupBy := range []string{"trace", "span", "parent"} {
		rows, err := rt.AggregateGroups(
			tracekit.QueryFilter{Event: "keys.*"}, AggCount, "dur", groupBy, 0)
		if err != nil {
			t.Fatalf("%s: %v", groupBy, err)
		}
		if len(rows) != 1 {
			t.Fatalf("%s rows = %+v, want one group", groupBy, rows)
		}
		if groupBy != "parent" && !strings.HasPrefix(rows[0].Group, "0x") {
			t.Fatalf("%s key = %q, want 0x wire id", groupBy, rows[0].Group)
		}
		if groupBy == "parent" && rows[0].Group != "0" {
			t.Fatalf("parent key = %q, want 0", rows[0].Group)
		}
	}
}

func TestAggregateValidation(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	cases := []struct {
		name string
		err  error
		want string
	}{
		{"mode", func() error {
			_, err := rt.Aggregate(tracekit.QueryFilter{}, "median", "dur")
			return err
		}(), `unknown agg "median"`},
		{"field", func() error {
			_, err := rt.Aggregate(tracekit.QueryFilter{}, AggAvg, "")
			return err
		}(), "field must not be empty"},
		{"group empty", func() error {
			_, err := rt.AggregateGroups(tracekit.QueryFilter{}, AggCount, "dur", "", 0)
			return err
		}(), "group_by must not be empty"},
		{"group unknown", func() error {
			_, err := rt.AggregateGroups(tracekit.QueryFilter{}, AggCount, "dur", "service", 0)
			return err
		}(), `unknown group_by "service"`},
		{"group kv empty", func() error {
			_, err := rt.AggregateGroups(tracekit.QueryFilter{}, AggCount, "dur", "kv:  ", 0)
			return err
		}(), "missing kv field name"},
		{"top", func() error {
			_, err := rt.AggregateGroups(tracekit.QueryFilter{}, AggCount, "dur", "level", -1)
			return err
		}(), "top must be >= 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil {
				t.Fatal("got nil error")
			}
			if !strings.Contains(tc.err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", tc.err, tc.want)
			}
			if !strings.Contains(tc.err.Error(), "tracekitx: aggregate") {
				t.Fatalf("error = %v, want tracekitx: aggregate prefix", tc.err)
			}
		})
	}
}

func TestAggregateNilDisabledAndClosed(t *testing.T) {
	var nilRT *Runtime
	got, err := nilRT.Aggregate(tracekit.QueryFilter{}, AggAvg, "dur")
	if err != nil {
		t.Fatalf("nil Aggregate: %v", err)
	}
	if got.Agg != AggAvg || got.Field != "dur" || got.Events != 0 || got.Value != 0 {
		t.Fatalf("nil result = %+v", got)
	}
	groups, err := nilRT.AggregateGroups(tracekit.QueryFilter{}, AggCount, "dur", "level", 0)
	if err != nil {
		t.Fatalf("nil AggregateGroups: %v", err)
	}
	if groups == nil || len(groups) != 0 {
		t.Fatalf("nil groups = %#v, want empty non-nil slice", groups)
	}

	t.Setenv("T19AGG_TRACE", "off")
	disabled, err := InitFromEnv("T19AGG", "agg")
	if err != nil {
		t.Fatalf("InitFromEnv: %v", err)
	}
	got, err = disabled.Aggregate(tracekit.QueryFilter{}, AggCount, "dur")
	if err != nil {
		t.Fatalf("disabled Aggregate: %v", err)
	}
	if got.Agg != AggCount || got.Field != "" || got.Events != 0 {
		t.Fatalf("disabled result = %+v", got)
	}

	rt, _ := aggFixture(t)
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	got, err = rt.Aggregate(tracekit.QueryFilter{Event: "agg.*"}, AggCount, "dur")
	if err != nil {
		t.Fatalf("closed Aggregate: %v", err)
	}
	if got.Events != 5 {
		t.Fatalf("closed events = %d, want 5", got.Events)
	}
}

func TestAggregateHonorsFiltersAndSkipBad(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 64, Service: "filters"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "filter.keep", Dur("dur", time.Millisecond))
	rt.EmitRoot(LevelInfo, "filter.drop", Dur("dur", 2*time.Millisecond))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	got, err := rt.Aggregate(tracekit.QueryFilter{Event: "filter.keep"}, AggCount, "dur")
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if got.Events != 1 {
		t.Fatalf("filtered events = %d, want 1", got.Events)
	}

	badDir := t.TempDir()
	badFile := filepath.Join(badDir, "bad.ndjson")
	if err := os.WriteFile(badFile, []byte("{not-json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = rt.Aggregate(tracekit.QueryFilter{Files: []string{badFile}}, AggCount, "dur")
	if err == nil || !strings.Contains(err.Error(), "tracekitx: aggregate:") ||
		!strings.Contains(err.Error(), "bad.ndjson") {
		t.Fatalf("bad line error = %v", err)
	}
	got, err = rt.Aggregate(
		tracekit.QueryFilter{Files: []string{badFile}, SkipBad: true}, AggCount, "dur")
	if err != nil {
		t.Fatalf("SkipBad Aggregate: %v", err)
	}
	if got.Events != 0 {
		t.Fatalf("SkipBad events = %d, want 0", got.Events)
	}
}

func TestAggregateMatchesPythonSDK(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	pythonRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "sdk", "python"))
	if _, err := os.Stat(filepath.Join(pythonRoot, "tracekit_embed", "__init__.py")); err != nil {
		t.Fatalf("python SDK: %v", err)
	}

	rt, dir := aggFixture(t)
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	script := `
import json, sys
from tracekit_embed import Reader

reader = Reader(sys.argv[1])
modes = ("count", "sum", "avg", "p50", "p90", "p95", "p99")
print(json.dumps({
    "scalar": {
        mode: reader.aggregate(mode=mode, field="dur", event="agg.*").to_dict()
        for mode in modes
    },
    "groups": [
        row.to_dict()
        for row in reader.aggregate_groups(
            mode="count", group_by="level", event="agg.*", top=2)
    ],
}, sort_keys=True))
`
	cmd := exec.Command(python, "-c", script, dir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python aggregate: %v\n%s", err, out)
	}
	var py struct {
		Scalar map[string]map[string]any `json:"scalar"`
		Groups []map[string]any          `json:"groups"`
	}
	if err := json.Unmarshal(out, &py); err != nil {
		t.Fatalf("decode python output: %v\n%s", err, out)
	}

	for _, mode := range []string{AggCount, AggSum, AggAvg, AggP50, AggP90, AggP95, AggP99} {
		got, err := rt.Aggregate(tracekit.QueryFilter{Event: "agg.*"}, mode, "dur")
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		var goRow map[string]any
		if err := json.Unmarshal([]byte(sortedAggJSON(t, got)), &goRow); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(goRow, py.Scalar[mode]) {
			t.Fatalf("%s go=%v python=%v", mode, goRow, py.Scalar[mode])
		}
	}

	groups, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "agg.*"}, AggCount, "dur", "level", 2)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	var goGroups []map[string]any
	if err := json.Unmarshal([]byte(sortedAggJSON(t, groups)), &goGroups); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(goGroups, py.Groups) {
		t.Fatalf("groups go=%v python=%v", goGroups, py.Groups)
	}
}
