package tracekit

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func indexSegLine(ts int64, level, event, kv string) string {
	return `{"v":1,"ts_ns":` + strconv.FormatInt(ts, 10) + `,"level":"` + level +
		`","trace":"0x1","span":"0x2","parent":"0","event":"` + event + `","kv":` + kv + `}`
}

func writeIndexSegment(t *testing.T, dir, name string, lines []string, partial bool) string {
	t.Helper()
	path := filepath.Join(dir, name)
	body := strings.Join(lines, "\n")
	if len(lines) > 0 {
		body += "\n"
	}
	if partial {
		body += `{"v":1,"event":"partial`
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func collectNames(evs []Event) []string {
	names := make([]string, len(evs))
	for i := range evs {
		names[i] = evs[i].Name
	}
	return names
}

func TestSegmentIndexMetadataAndAllows(t *testing.T) {
	dir := t.TempDir()
	a := writeIndexSegment(t, dir, "a.ndjson", []string{
		indexSegLine(100, "info", "http.request", `{"status":200}`),
		indexSegLine(200, "error", "db.query", `{"dur":5}`),
	}, false)
	b := writeIndexSegment(t, dir, "b.ndjson", []string{
		indexSegLine(300, "warn", "queue.drop", `{"len":64}`),
		`{not-json}`,
	}, true)
	c := writeIndexSegment(t, dir, "c.ndjson", []string{
		indexSegLine(400, "info", "cache.get", `{}`),
	}, false)
	empty := writeIndexSegment(t, dir, "empty.ndjson", nil, false)

	idx, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("BuildSegmentIndex: %v", err)
	}
	if idx.Version != SegmentIndexVersion {
		t.Fatalf("version = %d", idx.Version)
	}
	if len(idx.Segments) != 4 {
		t.Fatalf("segments = %d, want 4", len(idx.Segments))
	}
	info := idx.Segments[mustAbs(t, a)]
	if info.Lines != 2 || info.BadLines != 0 || info.MinTS != 100 || info.MaxTS != 200 {
		t.Fatalf("a info = %+v", info)
	}
	if info.Events["http.request"] != 1 || info.Events["db.query"] != 1 {
		t.Fatalf("a events = %v", info.Events)
	}
	if info.Levels["info"] != 1 || info.Levels["error"] != 1 {
		t.Fatalf("a levels = %v", info.Levels)
	}
	if info.Schema != 1 {
		t.Fatalf("a schema = %d", info.Schema)
	}
	binfo := idx.Segments[mustAbs(t, b)]
	if binfo.Lines != 1 || binfo.BadLines != 1 {
		t.Fatalf("b info = %+v", binfo)
	}
	if idx.Segments[mustAbs(t, empty)].Lines != 0 {
		t.Fatalf("empty info = %+v", idx.Segments[mustAbs(t, empty)])
	}

	// The cache must never be discovered as a segment, and Save must refuse
	// to create a path that discovery would treat as trace data.
	if err := idx.Save(filepath.Join(dir, "cache.ndjson")); err == nil {
		t.Fatal("Save accepted a .ndjson path")
	}
	path := DefaultSegmentIndexPath(dir)
	if err := idx.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := LoadSegmentIndex(path)
	if err != nil {
		t.Fatalf("LoadSegmentIndex: %v", err)
	}
	gotJSON, _ := json.Marshal(loaded.Segments)
	wantJSON, _ := json.Marshal(idx.Segments)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("loaded segments differ:\n got %s\nwant %s", gotJSON, wantJSON)
	}
	files, err := Files(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	for _, name := range files {
		if filepath.Base(name) == SegmentIndexFilename {
			t.Fatalf("Files returned the index file: %v", files)
		}
	}

	params := func() *Level { l := LevelWarn; return &l }
	errLevel := LevelError
	cases := []struct {
		name string
		f    QueryFilter
		path string
		want bool
	}{
		{"time-after", QueryFilter{Since: time.Unix(0, 250)}, a, false},
		{"time-before", QueryFilter{Until: time.Unix(0, 50)}, a, false},
		{"time-overlap", QueryFilter{Since: time.Unix(0, 150)}, a, true},
		{"event-exact", QueryFilter{Event: "http.request"}, a, true},
		{"event-miss", QueryFilter{Event: "http.request"}, c, false},
		{"event-glob", QueryFilter{Event: "http.*"}, a, true},
		{"event-glob-miss", QueryFilter{Event: "queue.*"}, a, false},
		{"level-min", QueryFilter{MinLevel: &errLevel}, c, false},
		{"level-min-hit", QueryFilter{MinLevel: &errLevel}, a, true},
		{"level-warn", QueryFilter{MinLevel: params()}, c, false},
		{"bad-lines-force-scan", QueryFilter{Event: "http.request"}, b, true},
		{"bad-lines-skip", QueryFilter{Event: "http.request", SkipBad: true}, b, false},
		{"empty", QueryFilter{Event: "http.request"}, empty, false},
	}
	for _, tc := range cases {
		if got := idx.Allows(tc.f, tc.path); got != tc.want {
			t.Errorf("%s: Allows = %v, want %v", tc.name, got, tc.want)
		}
	}

	// A changed file invalidates its entry and must be scanned.
	fh, err := os.OpenFile(b, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString(indexSegLine(500, "info", "http.request", `{}`) + "\n"); err != nil {
		fh.Close()
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	if !idx.Allows(QueryFilter{Event: "http.request"}, b) {
		t.Fatal("stale entry was not invalidated")
	}
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(abs)
}

func TestQueryWithIndexMatchesWithout(t *testing.T) {
	dir := t.TempDir()
	writeIndexSegment(t, dir, "a.ndjson", []string{
		indexSegLine(100, "info", "http.request", `{"status":200}`),
		indexSegLine(200, "error", "db.query", `{"dur":5}`),
	}, false)
	writeIndexSegment(t, dir, "b.ndjson", []string{
		indexSegLine(300, "warn", "queue.drop", `{"len":64}`),
		indexSegLine(400, "info", "http.request", `{"status":500}`),
	}, false)
	writeIndexSegment(t, dir, "c.ndjson", []string{
		indexSegLine(500, "debug", "cache.get", `{}`),
		`{bad-json}`,
	}, false)

	idx, err := BuildSegmentIndex(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("BuildSegmentIndex: %v", err)
	}
	warn := LevelWarn
	filters := []QueryFilter{
		{Dir: dir},
		{Dir: dir, Event: "http.*"},
		{Dir: dir, Event: "db.query"},
		{Dir: dir, Since: time.Unix(0, 250)},
		{Dir: dir, Until: time.Unix(0, 250)},
		{Dir: dir, MinLevel: &warn},
		{Dir: dir, Event: "queue.*", MinLevel: &warn},
		{Dir: dir, Limit: 2},
	}
	for _, base := range filters {
		plain, plainErr := Query(base)
		indexedFilter := base
		indexedFilter.Index = idx
		indexed, indexedErr := Query(indexedFilter)
		if (plainErr == nil) != (indexedErr == nil) {
			t.Fatalf("filter %+v: errors plain=%v indexed=%v", base, plainErr, indexedErr)
		}
		if plainErr != nil {
			continue
		}
		if !reflect.DeepEqual(plain, indexed) {
			t.Fatalf("filter %+v: indexed and unindexed results differ", base)
		}
	}

	// Bad lines with SkipBad=false must still fail on both paths.
	bad := QueryFilter{Dir: dir}
	idxBad := bad
	idxBad.Index = idx
	if _, err := Query(bad); err == nil {
		t.Fatal("unindexed query did not fail on bad line")
	}
	if _, err := Query(idxBad); err == nil {
		t.Fatal("indexed query did not fail on bad line")
	}
	// ...and SkipBad must yield the same events.
	bad.SkipBad = true
	idxBad = bad
	idxBad.Index = idx
	plain, err := Query(bad)
	if err != nil {
		t.Fatalf("SkipBad query: %v", err)
	}
	indexed, err := Query(idxBad)
	if err != nil {
		t.Fatalf("indexed SkipBad query: %v", err)
	}
	if !reflect.DeepEqual(plain, indexed) {
		t.Fatalf("SkipBad results differ: %v vs %v", collectNames(plain), collectNames(indexed))
	}
}

func TestScanWithStatsCountsSkippedLines(t *testing.T) {
	dir := t.TempDir()
	writeIndexSegment(t, dir, "a.ndjson", []string{
		indexSegLine(100, "info", "good", `{}`),
		`{bad}`,
		indexSegLine(200, "info", "good", `{}`),
	}, false)
	var names []string
	stats, err := ScanWithStats(QueryFilter{Dir: dir, SkipBad: true}, func(ev Event) error {
		names = append(names, ev.Name)
		return nil
	})
	if err != nil {
		t.Fatalf("ScanWithStats: %v", err)
	}
	if stats.Lines != 3 || stats.BadLines != 1 || stats.Skipped != 1 || stats.Matched != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if len(names) != 2 {
		t.Fatalf("names = %v", names)
	}
}

func exportFixture(t *testing.T) (string, []Event) {
	t.Helper()
	dir := t.TempDir()
	events := []Event{
		{Version: 1, TimeNS: 100, Level: LevelInfo, TraceID: 1, SpanID: 2,
			Name: "http.request", KV: map[string]any{"status": json.Number("200"), "path": "/x"}},
		{Version: 1, TimeNS: 200, Level: LevelError, TraceID: 1, SpanID: 3,
			Name: "db.query", KV: map[string]any{"dur": json.Number("5")}},
	}
	for i, ev := range events {
		payload, err := json.Marshal(&ev)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(dir, string(rune('a'+i))+".ndjson")
		if err := os.WriteFile(name, append(payload, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, events
}

func TestExportFormats(t *testing.T) {
	dir, events := exportFixture(t)
	f := QueryFilter{Dir: dir}

	var jsonl bytes.Buffer
	stats, err := Export(&jsonl, f, ExportOptions{Format: ExportJSONL})
	if err != nil {
		t.Fatalf("Export jsonl: %v", err)
	}
	if stats.Matched != 2 || stats.Written != 2 || stats.Bytes != int64(jsonl.Len()) {
		t.Fatalf("jsonl stats = %+v", stats)
	}
	var wantJSONL strings.Builder
	for i := range events {
		payload, _ := json.Marshal(&events[i])
		wantJSONL.Write(payload)
		wantJSONL.WriteByte('\n')
	}
	if jsonl.String() != wantJSONL.String() {
		t.Fatalf("jsonl:\n got %q\nwant %q", jsonl.String(), wantJSONL.String())
	}

	var array bytes.Buffer
	if _, err := Export(&array, f, ExportOptions{Format: ExportJSONArray}); err != nil {
		t.Fatalf("Export json-array: %v", err)
	}
	var parts []string
	for i := range events {
		payload, _ := json.Marshal(&events[i])
		parts = append(parts, string(payload))
	}
	wantArray := "[" + strings.Join(parts, ",") + "]\n"
	if array.String() != wantArray {
		t.Fatalf("json-array:\n got %q\nwant %q", array.String(), wantArray)
	}

	var csvOut bytes.Buffer
	if _, err := Export(&csvOut, f, ExportOptions{Format: ExportCSV}); err != nil {
		t.Fatalf("Export csv: %v", err)
	}
	records, err := csv.NewReader(bytes.NewReader(csvOut.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("csv rows = %d", len(records))
	}
	if !reflect.DeepEqual(records[0], EventCSVHeader) {
		t.Fatalf("csv header = %v", records[0])
	}
	if records[1][3] != "http.request" || records[2][2] != "error" {
		t.Fatalf("csv rows = %v", records)
	}

	var custom bytes.Buffer
	if _, err := Export(&custom, f, ExportOptions{Format: ExportCSV, Columns: []string{"event", "kv"}}); err != nil {
		t.Fatalf("Export custom csv: %v", err)
	}
	records, err = csv.NewReader(bytes.NewReader(custom.Bytes())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(records[0], []string{"event", "kv"}) {
		t.Fatalf("custom header = %v", records[0])
	}
	if records[1][0] != "http.request" {
		t.Fatalf("custom row = %v", records[1])
	}

	if _, err := Export(io.Discard, f, ExportOptions{Format: "yaml"}); err == nil {
		t.Fatal("unknown format did not fail")
	}
	if _, err := Export(io.Discard, f, ExportOptions{Format: ExportCSV, Columns: []string{"nope"}}); err == nil {
		t.Fatal("unknown column did not fail")
	}
}

func TestExportGzipAndFile(t *testing.T) {
	dir, _ := exportFixture(t)
	f := QueryFilter{Dir: dir}
	var plain bytes.Buffer
	if _, err := Export(&plain, f, ExportOptions{Format: ExportJSONL}); err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	stats, err := Export(&compressed, f, ExportOptions{Format: ExportJSONL, Gzip: true})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Bytes != int64(compressed.Len()) {
		t.Fatalf("gzip stats bytes = %d, want %d", stats.Bytes, compressed.Len())
	}
	zr, err := gzip.NewReader(bytes.NewReader(compressed.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain.Bytes()) {
		t.Fatalf("gzip round-trip differs")
	}

	target := filepath.Join(t.TempDir(), "out.jsonl")
	stats, err = ExportFile(target, f, ExportOptions{Format: ExportJSONL})
	if err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	if stats.Written != 2 {
		t.Fatalf("ExportFile stats = %+v", stats)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, plain.Bytes()) {
		t.Fatalf("ExportFile content differs")
	}
	if _, err := ExportFile(target, f, ExportOptions{}); err == nil {
		t.Fatal("ExportFile overwrote without Overwrite")
	}
	if _, err := ExportFile(target, f, ExportOptions{Overwrite: true}); err != nil {
		t.Fatalf("ExportFile overwrite: %v", err)
	}

	// A failed export must not leave a target or temp file behind.
	bad := filepath.Join(t.TempDir(), "bad.csv")
	if _, err := ExportFile(bad, f, ExportOptions{Format: "yaml"}); err == nil {
		t.Fatal("bad format did not fail")
	}
	if _, err := os.Stat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed export left target: %v", err)
	}
	temps, _ := filepath.Glob(filepath.Join(filepath.Dir(bad), ".bad.csv.tmp-*"))
	if len(temps) != 0 {
		t.Fatalf("failed export left temps: %v", temps)
	}
}

func TestExportContextCancel(t *testing.T) {
	dir, _ := exportFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stats, err := Export(io.Discard, QueryFilter{Dir: dir}, ExportOptions{Context: ctx})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if stats.Written != 0 {
		t.Fatalf("written = %d", stats.Written)
	}
}
