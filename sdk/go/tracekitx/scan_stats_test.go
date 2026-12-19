package tracekitx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func scanStatsLine(ts int64, level, event, kv string) string {
	if kv == "" {
		kv = "{}"
	}
	return fmt.Sprintf(
		`{"v":1,"ts":"2023-11-14T22:13:20Z","ts_ns":%d,"level":%q,"trace":"0x1","span":"0x2","parent":"0","event":%q,"kv":%s}`,
		ts, level, event, kv)
}

func writeScanStatsSegment(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRuntimeQueryWithStatsCountsDefaultDirAndClosed(t *testing.T) {
	dir := t.TempDir()
	writeScanStatsSegment(t, dir, "a.ndjson",
		scanStatsLine(1, "info", "queue.enqueue", `{"len":1}`),
		"",
		scanStatsLine(2, "warn", "queue.drop", `{"len":2}`),
	)
	writeScanStatsSegment(t, dir, "b.ndjson",
		scanStatsLine(3, "error", "http.fail", `{"status":500}`),
	)

	rt, err := Init(Config{Dir: dir, Capacity: 16})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// QueryWithStats remains readable after Close and defaults to rt.Dir().
	events, stats, err := rt.QueryWithStats(tracekit.QueryFilter{Event: "queue.*"})
	if err != nil {
		t.Fatalf("QueryWithStats: %v", err)
	}
	plain, err := rt.Query(tracekit.QueryFilter{Event: "queue.*"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !reflect.DeepEqual(events, plain) {
		t.Fatalf("QueryWithStats events differ from Query: %+v vs %+v", events, plain)
	}
	if len(events) != 2 {
		t.Fatalf("events = %+v, want 2", events)
	}
	segmentLines := func() int {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, name := range files {
			body, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(string(body), "\n") {
				if strings.TrimSpace(line) != "" {
					total++
				}
			}
		}
		return total
	}
	segments, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	want := ScanStats{Files: len(segments), Lines: int64(segmentLines()), Matched: 2}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}

	// A limit still counts every examined line up to the stop point.
	limited, limitStats, err := rt.QueryWithStats(tracekit.QueryFilter{
		Event: "queue.*", Limit: 1,
	})
	if err != nil {
		t.Fatalf("QueryWithStats limit: %v", err)
	}
	if len(limited) != 1 || limited[0].Name != "queue.enqueue" {
		t.Fatalf("limited events = %+v", limited)
	}
	if limitStats.Files != len(segments) || limitStats.Lines != 1 || limitStats.Matched != 1 {
		t.Fatalf("limit stats = %+v", limitStats)
	}

	// An unmatched filter still reports scanned work with zero matches.
	empty, emptyStats, err := rt.QueryWithStats(tracekit.QueryFilter{Event: "nope.*"})
	if err != nil {
		t.Fatalf("QueryWithStats empty: %v", err)
	}
	if len(empty) != 0 || emptyStats.Lines != int64(segmentLines()) || emptyStats.Matched != 0 {
		t.Fatalf("empty = %+v stats=%+v", empty, emptyStats)
	}
}

func TestRuntimeScanWithStatsIndexBadLinesAndErrors(t *testing.T) {
	t.Run("index skip counts", func(t *testing.T) {
		dir := t.TempDir()
		writeScanStatsSegment(t, dir, "a.ndjson",
			scanStatsLine(1, "info", "queue.enqueue", `{"len":1}`),
			scanStatsLine(2, "warn", "queue.drop", `{"len":2}`),
		)
		writeScanStatsSegment(t, dir, "b.ndjson",
			scanStatsLine(3, "error", "http.fail", `{"status":500}`),
		)
		rt, err := Init(Config{Dir: dir, Capacity: 16})
		if err != nil {
			t.Fatalf("Init: %v", err)
		}
		defer rt.Close()
		idx, err := rt.BuildIndex(tracekit.QueryFilter{})
		if err != nil {
			t.Fatalf("BuildIndex: %v", err)
		}
		_, stats, err := rt.QueryWithStats(tracekit.QueryFilter{
			Event: "queue.*", Index: idx,
		})
		if err != nil {
			t.Fatalf("QueryWithStats indexed: %v", err)
		}
		if stats.Files != 1 || stats.IndexSkipped != 1 || stats.Lines != 2 || stats.Matched != 2 {
			t.Fatalf("indexed stats = %+v", stats)
		}
	})

	t.Run("bad lines and skip_bad", func(t *testing.T) {
		dir := t.TempDir()
		path := writeScanStatsSegment(t, dir, "bad.ndjson",
			scanStatsLine(1, "info", "queue.ok", `{"len":1}`),
			"not json",
			scanStatsLine(2, "info", "queue.ok", `{"len":2}`),
		)
		rt, err := Init(Config{Dir: dir, Capacity: 16})
		if err != nil {
			t.Fatalf("Init: %v", err)
		}
		defer rt.Close()

		events, stats, err := rt.QueryWithStats(tracekit.QueryFilter{SkipBad: true})
		if err != nil {
			t.Fatalf("QueryWithStats skip_bad: %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("skip_bad events = %+v", events)
		}
		want := ScanStats{Files: 1, Lines: 3, BadLines: 1, Skipped: 1, Matched: 2}
		if stats != want {
			t.Fatalf("skip_bad stats = %+v, want %+v", stats, want)
		}

		events, stats, err = rt.QueryWithStats(tracekit.QueryFilter{})
		if err == nil || !strings.HasPrefix(err.Error(), "tracekitx: query:") {
			t.Fatalf("strict QueryWithStats err = %v", err)
		}
		if events != nil {
			t.Fatalf("strict QueryWithStats events = %+v, want nil", events)
		}
		if stats.Files != 1 || stats.Lines != 2 || stats.BadLines != 1 ||
			stats.Skipped != 0 || stats.Matched != 1 {
			t.Fatalf("strict partial stats = %+v", stats)
		}

		var streamed []string
		streamStats, err := rt.ScanWithStats(tracekit.QueryFilter{}, func(ev Event) error {
			streamed = append(streamed, ev.Name)
			return nil
		})
		if err == nil || !strings.HasPrefix(err.Error(), "tracekitx: scan:") {
			t.Fatalf("strict ScanWithStats err = %v", err)
		}
		if !reflect.DeepEqual(streamed, []string{"queue.ok"}) {
			t.Fatalf("streamed = %v", streamed)
		}
		if streamStats.Lines != 2 || streamStats.BadLines != 1 ||
			streamStats.Skipped != 0 || streamStats.Matched != 1 {
			t.Fatalf("stream stats = %+v", streamStats)
		}

		// A callback error stops the scan, is wrapped, and keeps prior counts.
		stop := errors.New("stop here")
		calls := 0
		stopStats, err := rt.ScanWithStats(tracekit.QueryFilter{SkipBad: true}, func(Event) error {
			calls++
			return stop
		})
		if !errors.Is(err, stop) || !strings.HasPrefix(err.Error(), "tracekitx: scan:") {
			t.Fatalf("callback err = %v", err)
		}
		if calls != 1 || stopStats.Matched != 0 || stopStats.Lines != 1 {
			t.Fatalf("callback calls=%d stats=%+v", calls, stopStats)
		}

		// QueryWithStats keeps the fs error chain on missing files.
		missing := filepath.Join(t.TempDir(), "missing.ndjson")
		events, stats, err = rt.QueryWithStats(tracekit.QueryFilter{Files: []string{missing}})
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("missing error = %v, want fs.ErrNotExist", err)
		}
		if events != nil || stats != (ScanStats{}) {
			t.Fatalf("missing events=%+v stats=%+v", events, stats)
		}

		// Passing a segment file as Dir explains the Files alternative.
		_, _, err = rt.QueryWithStats(tracekit.QueryFilter{Dir: path})
		if err == nil || !strings.Contains(err.Error(), "use Files for a single segment") {
			t.Fatalf("file-as-dir QueryWithStats err = %v", err)
		}
		_, err = rt.ScanWithStats(tracekit.QueryFilter{Dir: path}, func(Event) error { return nil })
		if err == nil || !strings.HasPrefix(err.Error(), "tracekitx: scan: dir") ||
			!strings.Contains(err.Error(), "use Files for a single segment") {
			t.Fatalf("file-as-dir ScanWithStats err = %v", err)
		}
	})
}

func TestRuntimeScanWithStatsNilDisabledAndNoop(t *testing.T) {
	dir := t.TempDir()
	writeScanStatsSegment(t, dir, "a.ndjson",
		scanStatsLine(1, "info", "queue.enqueue", `{}`),
	)
	rt, err := Init(Config{Dir: dir, Capacity: 16})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	stats, err := rt.ScanWithStats(tracekit.QueryFilter{}, nil)
	if err != nil || stats != (ScanStats{}) {
		t.Fatalf("nil callback = stats %+v err %v", stats, err)
	}

	var nilRT *Runtime
	events, stats, err := nilRT.QueryWithStats(tracekit.QueryFilter{Dir: dir})
	if err != nil || events != nil || stats != (ScanStats{}) {
		t.Fatalf("nil runtime QueryWithStats = %+v %+v %v", events, stats, err)
	}
	calls := 0
	stats, err = nilRT.ScanWithStats(tracekit.QueryFilter{Dir: dir}, func(Event) error {
		calls++
		return nil
	})
	if err != nil || calls != 0 || stats != (ScanStats{}) {
		t.Fatalf("nil runtime ScanWithStats = calls %d stats %+v err %v", calls, stats, err)
	}

	off := &Runtime{disabled: true}
	events, stats, err = off.QueryWithStats(tracekit.QueryFilter{Dir: dir})
	if err != nil || events != nil || stats != (ScanStats{}) {
		t.Fatalf("disabled runtime QueryWithStats = %+v %+v %v", events, stats, err)
	}
	stats, err = off.ScanWithStats(tracekit.QueryFilter{Dir: dir}, func(Event) error {
		calls++
		return nil
	})
	if err != nil || calls != 0 || stats != (ScanStats{}) {
		t.Fatalf("disabled runtime ScanWithStats = calls %d stats %+v err %v", calls, stats, err)
	}
}
