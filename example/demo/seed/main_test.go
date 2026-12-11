package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

func readSegments(t *testing.T, dir string) (files, lines []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	return files, lines
}

func fixedOptions(dir string) options {
	return options{
		Dir:          dir,
		Events:       1200,
		Window:       15 * time.Minute,
		SegmentBytes: 64 << 10,
		Seed:         7,
		Now:          time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC),
	}
}

func TestGenerateDatasetRealistic(t *testing.T) {
	o := fixedOptions(t.TempDir())
	sum, err := generate(o)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Events < o.Events || sum.Events > o.Events+8 {
		t.Fatalf("events = %d, want about %d", sum.Events, o.Events)
	}
	if sum.Traces < o.Events/9 || sum.Traces > o.Events/7 {
		t.Fatalf("traces = %d for %d events", sum.Traces, sum.Events)
	}
	if sum.Segments < 2 {
		t.Fatalf("segments = %d, want at least 2 with %d-byte limit", sum.Segments, o.SegmentBytes)
	}
	if sum.Bytes <= 0 || sum.First.IsZero() || sum.Last.IsZero() {
		t.Fatalf("incomplete summary: %+v", sum)
	}
	if sum.First.Before(o.Now.Add(-o.Window)) || sum.Last.After(o.Now) {
		t.Fatalf("time range %s..%s outside %s window", sum.First, sum.Last, o.Window)
	}

	files, lines := readSegments(t, o.Dir)
	if len(files) != sum.Segments {
		t.Fatalf("files = %d, summary segments = %d", len(files), sum.Segments)
	}
	if len(lines) != sum.Events {
		t.Fatalf("lines = %d, summary events = %d", len(lines), sum.Events)
	}

	names := map[string]int{}
	levels := map[string]int{}
	statuses := map[string]int{}
	traces := map[uint64][]tracekit.Event{}
	for _, line := range lines {
		ev, err := tracekit.DecodeLine([]byte(line))
		if err != nil {
			t.Fatalf("decode %q: %v", line[:min(len(line), 100)], err)
		}
		names[ev.Name]++
		levels[ev.Level.String()]++
		if ev.Name == "http.request.done" {
			statuses[toString(ev.KV["status"])]++
		}
		traces[ev.TraceID] = append(traces[ev.TraceID], ev)
	}
	for _, want := range []string{
		"http.request.start", "http.request.done", "cache.get", "db.query",
		"ext.call", "queue.enqueue", "queue.drop", "queue.dequeue",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing from %v", want, names)
		}
	}
	for _, want := range []string{"debug", "info", "warn", "error"} {
		if levels[want] == 0 {
			t.Fatalf("level %q missing from %v", want, levels)
		}
	}
	if levels["info"] <= levels["warn"] || levels["info"] <= levels["error"] {
		t.Fatalf("level mix not realistic: %v", levels)
	}
	if statuses["500"] == 0 || statuses["404"] == 0 || statuses["200"] == 0 {
		t.Fatalf("status mix = %v, want 200/404/500", statuses)
	}

	var completeTraces int
	for id, evs := range traces {
		var starts, dones int
		for _, ev := range evs {
			switch ev.Name {
			case "http.request.start":
				starts++
				if ev.ParentID != 0 {
					t.Fatalf("trace %#x start parent = %#x, want root", id, ev.ParentID)
				}
			case "http.request.done":
				dones++
				if ev.ParentID != 0 {
					t.Fatalf("trace %#x done parent = %#x, want root", id, ev.ParentID)
				}
			}
		}
		if starts == 1 && dones == 1 && len(evs) >= 7 {
			completeTraces++
		}
	}
	if completeTraces != sum.Traces {
		t.Fatalf("complete traces = %d, summary traces = %d", completeTraces, sum.Traces)
	}

	minWarn := tracekit.LevelWarn
	warnings, err := tracekit.Query(tracekit.QueryFilter{
		Dir: o.Dir, Event: "queue.*", MinLevel: &minWarn,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 {
		t.Fatal("query for queue.* at warn+ returned no rows")
	}
}

func TestGenerateDatasetDeterministic(t *testing.T) {
	a, b := fixedOptions(t.TempDir()), fixedOptions(t.TempDir())
	if _, err := generate(a); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(b); err != nil {
		t.Fatal(err)
	}
	fa, la := readSegments(t, a.Dir)
	fb, lb := readSegments(t, b.Dir)
	if len(fa) != len(fb) || len(la) != len(lb) {
		t.Fatalf("shape differs: %d/%d files, %d/%d lines", len(fa), len(fb), len(la), len(lb))
	}
	for i := range fa {
		if filepath.Base(fa[i]) != filepath.Base(fb[i]) {
			t.Fatalf("segment %d name differs: %s vs %s", i, fa[i], fb[i])
		}
	}
	for i := range la {
		if la[i] != lb[i] {
			t.Fatalf("line %d differs:\n%s\n%s", i, la[i], lb[i])
		}
	}
}

func TestGenerateDatasetKeepsForeignFiles(t *testing.T) {
	o := fixedOptions(t.TempDir())
	foreign := filepath.Join(o.Dir, "keep.ndjson")
	if err := os.WriteFile(foreign, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("foreign segment was removed: %v", err)
	}
}

func TestGenerateOptionsValidation(t *testing.T) {
	dir := t.TempDir()
	base := fixedOptions(dir)
	cases := []struct {
		name string
		edit func(*options)
	}{
		{"empty dir", func(o *options) { o.Dir = "" }},
		{"zero events", func(o *options) { o.Events = 0 }},
		{"too many events", func(o *options) { o.Events = maxEvents + 1 }},
		{"zero window", func(o *options) { o.Window = 0 }},
		{"zero segment", func(o *options) { o.SegmentBytes = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			tc.edit(&o)
			if _, err := generate(o); err == nil {
				t.Fatalf("generate(%+v) succeeded, want error", o)
			}
		})
	}
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
