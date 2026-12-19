package tracekit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLazySegment(t *testing.T, lines ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func TestScanLazyKVDecodeFillsMatchesAndKeepsKVFilters(t *testing.T) {
	dir, _ := writeLazySegment(t,
		`{"v":1,"ts":"2026-12-12T00:00:01Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"keep","kv":{"n":1,"ok":true,"s":"a"}}`,
		`{"v":1,"ts":"2026-12-12T00:00:02Z","ts_ns":2000,"level":"warn","trace":"0x1","span":"0x2","parent":"0","event":"drop","kv":{"n":2}}`,
		`{"v":1,"ts":"2026-12-12T00:00:03Z","ts_ns":3000,"level":"error","trace":"0x1","span":"0x2","parent":"0","event":"keep","kv":{"n":3,"ok":false,"s":"b"}}`,
	)

	// Header-only filter: drop's kv must never be decoded, but matched events
	// still arrive with their full kv map and json.Number values.
	evs, stats, err := func() ([]Event, ScanStats, error) {
		var out []Event
		stats, err := ScanWithStats(QueryFilter{Dir: dir, Event: "keep"}, func(ev Event) error {
			out = append(out, ev)
			return nil
		})
		return out, stats, err
	}()
	if err != nil {
		t.Fatalf("ScanWithStats: %v", err)
	}
	if stats.Matched != 2 || stats.Lines != 3 || stats.BadLines != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if len(evs) != 2 {
		t.Fatalf("events = %d, want 2", len(evs))
	}
	if len(evs[0].KV) != 3 || evs[0].KV["s"] != "a" || evs[0].KV["ok"] != true {
		t.Fatalf("first match kv = %#v", evs[0].KV)
	}
	if n, ok := evs[0].KV["n"].(json.Number); !ok || n.String() != "1" {
		t.Fatalf("first match n = %#v (%T), want json.Number(1)", evs[0].KV["n"], evs[0].KV["n"])
	}
	if len(evs[1].KV) != 3 || evs[1].KV["s"] != "b" || evs[1].KV["ok"] != false {
		t.Fatalf("second match kv = %#v", evs[1].KV)
	}

	// KV filter forces attachment before matching; the surviving event still
	// has the complete kv map.
	got, err := Query(QueryFilter{Dir: dir, KV: []KVFilter{{Key: "n", Op: ">=", Value: "2"}}})
	if err != nil {
		t.Fatalf("KV-filtered Query: %v", err)
	}
	if len(got) != 2 || got[0].Name != "drop" || got[1].Name != "keep" {
		t.Fatalf("KV-filtered events = %+v", got)
	}
	if len(got[1].KV) != 3 || got[1].KV["s"] != "b" {
		t.Fatalf("KV-filtered match kv = %#v", got[0].KV)
	}

	// Header and kv filters combine: drop fails the header check and keep#1
	// fails the kv check, leaving only keep#2.
	got, err = Query(QueryFilter{Dir: dir, Event: "keep", KV: []KVFilter{{Key: "n", Op: ">=", Value: "2"}}})
	if err != nil {
		t.Fatalf("combined Query: %v", err)
	}
	if len(got) != 1 || got[0].Name != "keep" || got[0].KV["s"] != "b" {
		t.Fatalf("combined events = %+v", got)
	}
}

func TestScanLazyKVDecodeStillReportsMalformedLines(t *testing.T) {
	dir, _ := writeLazySegment(t,
		`{"v":1,"ts":"2026-12-12T00:00:01Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"drop","kv":{"n":1}}`,
		`{"v":1,"ts":"2026-12-12T00:00:02Z","ts_ns":2000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"drop","kv":{"broken":}}`,
		`{"v":1,"ts":"2026-12-12T00:00:03Z","ts_ns":3000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"keep","kv":{"n":3}}`,
	)

	// A malformed line that would not match the event filter must still fail
	// in strict mode at the same file:line, before any callback runs.
	var called int
	stats, err := ScanWithStats(QueryFilter{Dir: dir, Event: "keep"}, func(Event) error {
		called++
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "seg.ndjson:2:") {
		t.Fatalf("strict ScanWithStats err = %v, want seg.ndjson:2", err)
	}
	if called != 0 || stats.Lines != 2 || stats.BadLines != 1 || stats.Matched != 0 {
		t.Fatalf("strict stats = %+v, called = %d", stats, called)
	}

	// With SkipBad the malformed line is counted and skipped, and the later
	// matching event keeps its decoded kv.
	var out []Event
	stats, err = ScanWithStats(QueryFilter{Dir: dir, Event: "keep", SkipBad: true}, func(ev Event) error {
		out = append(out, ev)
		return nil
	})
	if err != nil {
		t.Fatalf("SkipBad ScanWithStats: %v", err)
	}
	if stats.Lines != 3 || stats.BadLines != 1 || stats.Skipped != 1 || stats.Matched != 1 {
		t.Fatalf("skip-bad stats = %+v", stats)
	}
	if len(out) != 1 || out[0].Name != "keep" || out[0].KV["n"].(json.Number).String() != "3" {
		t.Fatalf("skip-bad events = %+v", out)
	}
}

func TestScanLazyKVDecodeKeepsNonObjectKVBehavior(t *testing.T) {
	dir, _ := writeLazySegment(t,
		`{"v":1,"ts":"2026-12-12T00:00:01Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"keep","kv":[1,2]}`,
		`{"v":1,"ts":"2026-12-12T00:00:02Z","ts_ns":2000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"keep"}`,
	)
	evs, err := Query(QueryFilter{Dir: dir, Event: "keep"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("events = %d, want 2", len(evs))
	}
	for i, ev := range evs {
		if ev.KV != nil {
			t.Fatalf("event %d KV = %#v, want nil for non-object/absent kv", i, ev.KV)
		}
	}
}
