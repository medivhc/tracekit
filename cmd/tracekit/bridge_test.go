package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit/bridge"
)

func bridgeEventLines() []string {
	return []string{
		testLine(1000, "info", "http.request", `"path":"/a","status":200`, 1, 10),
		testLine(2000, "warn", "http.request", `"path":"/b","status":404`, 1, 11),
		testLine(3000, "error", "queue.drop", `"len":7,"queue":"inbound"`, 2, 12),
	}
}

func TestBridgeSyncQueryStatsInfo(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}
	var res bridge.SyncResult
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &res); err != nil {
		t.Fatalf("decode sync result: %v\n%s", err, out.String())
	}
	if res.Inserted != 3 || res.Lines != 3 {
		t.Fatalf("sync result = %+v", res)
	}

	// Second run is a no-op.
	out.Reset()
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync again: %v", err)
	}
	if !strings.Contains(out.String(), "inserted=0") {
		t.Fatalf("second sync output = %q", out.String())
	}

	out.Reset()
	if err := runBridge([]string{"query", "--db", db, "--event", "http.*", "--level", "warn"}, &out, &errOut); err != nil {
		t.Fatalf("bridge query: %v (%s)", err, errOut.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("query lines = %d: %q", len(lines), out.String())
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("decode query line: %v", err)
	}
	if ev["event"] != "http.request" || ev["level"] != "warn" {
		t.Fatalf("query event = %v", ev)
	}

	out.Reset()
	if err := runBridge([]string{"query", "--db", db, "--raw", "--kv", "len>=7"}, &out, &errOut); err != nil {
		t.Fatalf("bridge query raw: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"queue.drop"`) {
		t.Fatalf("raw query = %q", out.String())
	}

	out.Reset()
	if err := runBridge([]string{"stats", "--db", db, "--json", "--by", "level"}, &out, &errOut); err != nil {
		t.Fatalf("bridge stats: %v", err)
	}
	var stats struct {
		Events int64            `json:"Events"`
		By     string           `json:"by"`
		Levels map[string]int64 `json:"Levels"`
	}
	if err := json.Unmarshal(out.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v\n%s", err, out.String())
	}
	if stats.Events != 3 || stats.By != "level" || stats.Levels["warn"] != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	out.Reset()
	if err := runBridge([]string{"info", "--db", db, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge info: %v", err)
	}
	var sources []bridge.SourceInfo
	if err := json.Unmarshal(out.Bytes(), &sources); err != nil {
		t.Fatalf("decode info: %v", err)
	}
	if len(sources) != 1 || sources[0].LineNo != 3 {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestBridgeWatchFollowsAppends(t *testing.T) {
	dir := t.TempDir()
	path := writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		var out, errOut bytes.Buffer
		done <- runBridgeContext(ctx, []string{
			"sync", "--db", db, "--file", path, "--watch",
			"--interval", "10ms", "--quiet", "--json",
		}, &out, &errOut)
	}()

	// Wait until the initial snapshot is ingested before appending.
	waitRows(t, db, 3)
	appendFileLine(t, path, testLine(4000, "info", "queue.drop", `"len":9`, 2, 13))
	waitRows(t, db, 4)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("watch returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop after cancel")
	}
}

func TestBridgeRequiresFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{
		{"sync", "--dir", "."},
		{"query"},
		{"stats"},
		{"info"},
		{"nope"},
		{},
	} {
		if err := runBridge(args, &out, &errOut); err == nil {
			t.Fatalf("runBridge(%v) = nil, want error", args)
		}
	}
	if err := runBridge([]string{"sync", "--db", filepath.Join(t.TempDir(), "x.db"), "--dir", filepath.Join(t.TempDir(), "missing")}, &out, &errOut); err == nil {
		t.Fatal("bridge sync with missing --dir = nil, want error")
	}
}

func waitRows(t *testing.T, db string, want int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		store, err := bridge.Open(db)
		if err == nil {
			st, statErr := store.Stats()
			store.Close()
			if statErr == nil && st.Events == want {
				return
			}
			err = statErr
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d rows in %s (last err %v)", want, db, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func appendFileLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeQueryStatsMatchesQueryStdout(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}

	base := []string{"query", "--db", db, "--event", "http.*"}
	plainOut, plainErr := new(bytes.Buffer), new(bytes.Buffer)
	if err := runBridge(base, plainOut, plainErr); err != nil {
		t.Fatalf("plain bridge query: %v (%s)", err, plainErr.String())
	}
	if plainErr.Len() != 0 {
		t.Fatalf("plain bridge query stderr = %q", plainErr.String())
	}

	statsOut, statsErr := new(bytes.Buffer), new(bytes.Buffer)
	if err := runBridge(append(append([]string{}, base...), "--stats"), statsOut, statsErr); err != nil {
		t.Fatalf("bridge query --stats: %v (%s)", err, statsErr.String())
	}
	if statsOut.String() != plainOut.String() {
		t.Fatalf("--stats changed stdout:\nplain:\n%s\nwith stats:\n%s", plainOut.String(), statsOut.String())
	}
	got := decodeQueryStats(t, statsErr.String())
	want := map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 3,
		"bad_lines": 0, "skipped": 0, "matched": 2,
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("bridge --stats = %v, want %v", got, want)
		}
	}
}
