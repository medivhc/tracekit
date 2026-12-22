package tracekit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/bridge"
)

// t71FormatCases maps each canonical export format to variants that differ
// only in case or surrounding whitespace. The CLI and Python SDK already
// normalize these spellings; T-71 makes the Go core/SDK follow the same rule.
var t71FormatCases = []struct {
	canonical string
	variant   string
}{
	{tracekit.ExportJSONL, "  JSON  "},
	{tracekit.ExportJSONArray, " Json-Arr "},
	{tracekit.ExportCSV, " CSV "},
	{tracekit.ExportText, "\tText\n"},
	{tracekit.ExportTable, " TABLE "},
	{tracekit.ExportLogfmt, "logFMT"},
}

func t71FixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	line := `{"v":1,"ts":"2026-12-12T00:00:00.5Z","ts_ns":1797033600500000000,` +
		`"level":"info","trace":"0x1","span":"0x2","parent":"0",` +
		`"event":"http.request","kv":{"status":200,"a":"first"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "tracekit-000.ndjson"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestT71ExportFormatNormalizationSharedByCoreAndCLI pins byte-identical
// output for canonical, mixed-case and whitespace-padded format names and
// verifies the error still echoes the caller's original spelling.
func TestT71ExportFormatNormalizationSharedByCoreAndCLI(t *testing.T) {
	dir := t71FixtureDir(t)
	bin := buildCLI(t)

	canonical := make(map[string]string)
	for _, tc := range t71FormatCases {
		var buf bytes.Buffer
		stats, err := tracekit.Export(&buf, tracekit.QueryFilter{Dir: dir},
			tracekit.ExportOptions{Format: tc.canonical})
		if err != nil {
			t.Fatalf("core Export %s: %v", tc.canonical, err)
		}
		if stats.Written != 1 || stats.Matched != 1 {
			t.Fatalf("core Export %s stats = %+v", tc.canonical, stats)
		}
		if buf.Len() == 0 {
			t.Fatalf("core Export %s wrote no bytes", tc.canonical)
		}
		canonical[tc.canonical] = buf.String()
	}

	variants := append([]struct {
		canonical string
		variant   string
	}{}, t71FormatCases...)
	// Also check an alias with mixed case and padding on a canonical constant.
	variants = append(variants, struct {
		canonical string
		variant   string
	}{tracekit.ExportJSONL, " NDJSON "})

	for _, tc := range variants {
		var buf bytes.Buffer
		if _, err := tracekit.Export(&buf, tracekit.QueryFilter{Dir: dir},
			tracekit.ExportOptions{Format: tc.variant}); err != nil {
			t.Fatalf("core Export variant %q: %v", tc.variant, err)
		}
		if buf.String() != canonical[tc.canonical] {
			t.Fatalf("core Export %q bytes differ from %s:\n%s\nwant:\n%s",
				tc.variant, tc.canonical, buf.String(), canonical[tc.canonical])
		}

		cliOut := runCLI(t, bin, "query", "--dir", dir, "--format", tc.variant)
		if cliOut != canonical[tc.canonical] {
			t.Fatalf("CLI --format %q differs from core %s:\n%s\nwant:\n%s",
				tc.variant, tc.canonical, cliOut, canonical[tc.canonical])
		}
	}

	var buf bytes.Buffer
	if _, err := tracekit.Export(&buf, tracekit.QueryFilter{Dir: dir},
		tracekit.ExportOptions{Format: "  yaml  "}); err == nil ||
		!strings.Contains(err.Error(), `unknown format "  yaml  "`) {
		t.Fatalf("core unknown padded format error = %v", err)
	}

	cmd := exec.CommandContext(context.Background(), bin, "query",
		"--dir", dir, "--format", "  yaml  ")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatal("CLI accepted unknown padded format")
	}
	if !strings.Contains(stderr.String(), "unknown") || !strings.Contains(stderr.String(), "yaml") {
		t.Fatalf("CLI unknown padded format stderr = %q", stderr.String())
	}
}

// TestT71TopLevelUsageListsFullKVAndFormats keeps the top-level help honest
// against query --help and the shared encoder contract.
func TestT71TopLevelUsageListsFullKVAndFormats(t *testing.T) {
	bin := buildCLI(t)
	out := runCLI(t, bin, "--help")
	for _, want := range []string{
		"k<=n", "k>n", "k<n", "!k",
		"json-array", "csv", "text", "table", "logfmt",
		"json/ndjson", "array/json-arr", "case-insensitive",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("top-level usage is missing %q", want)
		}
	}
}

// TestT71KVGroupKeysMatchPythonAndCLI pins kv:KEY group keys across the CLI,
// Python NDJSON Reader, Python bridge and Go bridge. Raw JSON number tokens
// (1e6, 1e-7, 1000000.0) and composite values must render identically and the
// bridge must store kv with Go json.Marshal semantics in both directions.
func TestT71KVGroupKeysMatchPythonAndCLI(t *testing.T) {
	dir := t.TempDir()
	tokens := []string{"1e6", "1e-7", "0.000001", "1000000.0",
		"0.5", "123456.789", "1e21"}
	lines := make([]string, 0, len(tokens)+1)
	for i, token := range tokens {
		lines = append(lines, fmt.Sprintf(
			`{"v":1,"ts_ns":%d,"level":"info","trace":"0x1","span":"0x2",`+
				`"parent":"0","event":"nums","kv":{"ratio":%s}}`,
			i+1, token))
	}
	lines = append(lines,
		`{"v":1,"ts_ns":99,"level":"info","trace":"0x1","span":"0x2",`+
			`"parent":"0","event":"composite","kv":{"obj":{"b":2,"a":"<x>"},`+
			`"arr":[1,"x"],"text":"a b","empty":""}}`)
	seg := filepath.Join(dir, "seg.ndjson")
	if err := os.WriteFile(seg, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dims := []string{"kv:ratio", "kv:obj", "kv:arr", "kv:text", "kv:empty"}
	bin := buildCLI(t)
	want := make(map[string]map[string]int64, len(dims))
	for _, dim := range dims {
		out := runCLI(t, bin, "query", "--dir", dir, "--agg", "count",
			"--group-by", dim, "--format", "jsonl")
		counts := make(map[string]int64)
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var row struct {
				Group  string `json:"group"`
				Events int64  `json:"events"`
			}
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				t.Fatalf("decode CLI %s row %q: %v", dim, line, err)
			}
			counts[row.Group] = row.Events
		}
		want[dim] = counts
	}
	wantRatio := map[string]int64{"(missing)": 1}
	for _, token := range tokens {
		wantRatio[token] = 1
	}
	if got := want["kv:ratio"]; !reflect.DeepEqual(got, wantRatio) {
		t.Fatalf("CLI kv:ratio groups = %v, want %v", got, wantRatio)
	}
	if got := want["kv:obj"]; got[`{"a":"\u003cx\u003e","b":2}`] != 1 || got["(missing)"] != 7 {
		t.Fatalf("CLI kv:obj groups = %v", got)
	}
	if got := want["kv:arr"]; got[`[1,"x"]`] != 1 || got["(missing)"] != 7 {
		t.Fatalf("CLI kv:arr groups = %v", got)
	}

	work := t.TempDir()
	pyDB := filepath.Join(work, "python.db")
	goDB := filepath.Join(work, "go.db")
	runCLI(t, bin, "bridge", "sync", "--db", goDB, "--file", seg)
	const script = `
import json, sys
from tracekit_embed import Reader, aggregate_groups
from tracekit_embed.bridge import Store

directory, seg, py_db, go_db = sys.argv[1:5]
dims = ["kv:ratio", "kv:obj", "kv:arr", "kv:text", "kv:empty"]
def rows_map(rows):
    return {r.group: r.events for r in rows}

out = {"reader": {}, "ndjson": {}}
reader = Reader(directory)
for dim in dims:
    out["reader"][dim] = rows_map(reader.aggregate_groups(
        mode="count", group_by=dim, top=0))
    out["ndjson"][dim] = rows_map(aggregate_groups(
        files=[seg], mode="count", group_by=dim, top=0))

store = Store(py_db)
try:
    store.sync(seg)
    out["store_agg"] = {dim: rows_map(store.aggregate_groups(
        mode="count", group_by=dim, top=0)[0]) for dim in dims}
    out["store_counts"] = {dim: store.group_counts(dim) for dim in dims}
finally:
    store.close()

go_store = Store(go_db)
try:
    out["go_db_agg"] = {dim: rows_map(go_store.aggregate_groups(
        mode="count", group_by=dim, top=0)[0]) for dim in dims}
    out["go_db_counts"] = {dim: go_store.group_counts(dim) for dim in dims}
finally:
    go_store.close()
print(json.dumps(out, separators=(",", ":")))
`
	out := t47Python(t, work, script, dir, seg, pyDB, goDB)
	var got map[string]map[string]map[string]int64
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode Python kv groups %q: %v", out, err)
	}
	for _, surface := range []string{"reader", "ndjson", "store_agg",
		"store_counts", "go_db_agg", "go_db_counts"} {
		for _, dim := range dims {
			if !reflect.DeepEqual(got[surface][dim], want[dim]) {
				t.Fatalf("%s %s = %v, want CLI %v",
					surface, dim, got[surface][dim], want[dim])
			}
		}
	}

	goStore, err := bridge.Open(pyDB)
	if err != nil {
		t.Fatalf("Go bridge.Open(Python db): %v", err)
	}
	defer goStore.Close()
	for _, dim := range dims {
		counts, err := goStore.GroupCounts(dim)
		if err != nil {
			t.Fatalf("Go GroupCounts(%s) on Python db: %v", dim, err)
		}
		if !reflect.DeepEqual(counts, want[dim]) {
			t.Fatalf("Go GroupCounts(%s) on Python db = %v, want CLI %v",
				dim, counts, want[dim])
		}
	}
}
