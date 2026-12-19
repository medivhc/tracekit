package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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

	cases := []struct {
		name   string
		args   []string
		stdout string
		want   map[string]int64
	}{
		{
			name:   "glob json",
			args:   []string{"--event", "http.*"},
			stdout: "glob-json",
			want: map[string]int64{
				"files": 0, "index_skipped": 0, "lines": 3,
				"bad_lines": 0, "skipped": 0, "matched": 2,
			},
		},
		{
			name:   "raw output",
			args:   []string{"--event", "queue.*", "--raw"},
			stdout: "raw",
			want: map[string]int64{
				"files": 0, "index_skipped": 0, "lines": 3,
				"bad_lines": 0, "skipped": 0, "matched": 1,
			},
		},
		{
			name:   "limit stops scan",
			args:   []string{"--event", "http.*", "--limit", "1"},
			stdout: "limit",
			want: map[string]int64{
				"files": 0, "index_skipped": 0, "lines": 1,
				"bad_lines": 0, "skipped": 0, "matched": 1,
			},
		},
		{
			name:   "exact pushdown",
			args:   []string{"--event", "http.request", "--level", "warn"},
			stdout: "pushdown",
			want: map[string]int64{
				"files": 0, "index_skipped": 0, "lines": 1,
				"bad_lines": 0, "skipped": 0, "matched": 1,
			},
		},
		{
			name:   "empty result",
			args:   []string{"--event", "nope.*"},
			stdout: "empty",
			want: map[string]int64{
				"files": 0, "index_skipped": 0, "lines": 3,
				"bad_lines": 0, "skipped": 0, "matched": 0,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := append([]string{"query", "--db", db}, tc.args...)
			plainOut, plainErr := new(bytes.Buffer), new(bytes.Buffer)
			if err := runBridge(base, plainOut, plainErr); err != nil {
				t.Fatalf("plain bridge query: %v (%s)", err, plainErr.String())
			}
			if plainErr.Len() != 0 {
				t.Fatalf("plain bridge query stderr = %q", plainErr.String())
			}
			if tc.stdout == "empty" && plainOut.Len() != 0 {
				t.Fatalf("empty bridge query stdout = %q", plainOut.String())
			}
			if tc.stdout == "raw" && !strings.Contains(plainOut.String(), `"event":"queue.drop"`) {
				t.Fatalf("raw bridge query stdout = %q", plainOut.String())
			}

			statsOut, statsErr := new(bytes.Buffer), new(bytes.Buffer)
			if err := runBridge(append(append([]string{}, base...), "--stats"), statsOut, statsErr); err != nil {
				t.Fatalf("bridge query --stats: %v (%s)", err, statsErr.String())
			}
			if statsOut.String() != plainOut.String() {
				t.Fatalf("--stats changed stdout:\nplain:\n%s\nwith stats:\n%s", plainOut.String(), statsOut.String())
			}
			got := decodeQueryStats(t, statsErr.String())
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("bridge --stats = %v, want %v", got, tc.want)
			}
		})
	}

	// Pre-scan filter validation fails before a scan exists, so --stats must
	// not write anything to either stream.
	statsOut, statsErr := new(bytes.Buffer), new(bytes.Buffer)
	if err := runBridge([]string{"query", "--db", db, "--level", "loud", "--stats"}, statsOut, statsErr); err == nil {
		t.Fatal("invalid --level succeeded, want error")
	}
	if statsOut.Len() != 0 || statsErr.Len() != 0 {
		t.Fatalf("invalid filter wrote out=%q err=%q, want both empty", statsOut.String(), statsErr.String())
	}

	// A corrupt stored raw row fails the query after counting that candidate
	// row, and --stats still reports the partial counters to stderr.
	dbConn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbConn.Exec(`UPDATE events SET raw = '{bad' WHERE event = 'http.request' AND ts_ns = 1000`); err != nil {
		dbConn.Close()
		t.Fatal(err)
	}
	if err := dbConn.Close(); err != nil {
		t.Fatal(err)
	}
	statsOut, statsErr = new(bytes.Buffer), new(bytes.Buffer)
	if err := runBridge([]string{"query", "--db", db, "--event", "http.request", "--stats"}, statsOut, statsErr); err == nil {
		t.Fatal("corrupt raw query succeeded, want decode error")
	}
	if statsOut.Len() != 0 {
		t.Fatalf("corrupt raw query stdout = %q, want empty", statsOut.String())
	}
	broken := decodeQueryStats(t, statsErr.String())
	wantBroken := map[string]int64{
		"files": 0, "index_skipped": 0, "lines": 1,
		"bad_lines": 1, "skipped": 0, "matched": 0,
	}
	if !reflect.DeepEqual(broken, wantBroken) {
		t.Fatalf("corrupt raw --stats = %v, want %v", broken, wantBroken)
	}
}

func TestBridgeQueryFormatsMatchQueryOutput(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-0001.ndjson", bridgeEventLines()...)
	db := filepath.Join(t.TempDir(), "trace.db")
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}

	formats := []string{"jsonl", "json-array", "csv", "text", "table", "logfmt"}
	filters := []struct {
		name string
		args []string
	}{
		{name: "all"},
		{name: "rated", args: []string{"--event", "http.*", "--level", "warn"}},
		{name: "empty", args: []string{"--event", "nope.*"}},
	}
	allOutput := make(map[string]string, len(formats))
	for _, filter := range filters {
		for _, format := range formats {
			qArgs := append([]string{"--dir", dir, "--format", format}, filter.args...)
			var qOut, qErr bytes.Buffer
			if err := runQuery(qArgs, strings.NewReader(""), &qOut, &qErr); err != nil {
				t.Fatalf("query %s/%s: %v (%s)", filter.name, format, err, qErr.String())
			}
			bArgs := append([]string{"query", "--db", db, "--format", format}, filter.args...)
			var bOut, bErr bytes.Buffer
			if err := runBridge(bArgs, &bOut, &bErr); err != nil {
				t.Fatalf("bridge query %s/%s: %v (%s)", filter.name, format, err, bErr.String())
			}
			if bErr.Len() != 0 {
				t.Fatalf("bridge query %s/%s stderr = %q", filter.name, format, bErr.String())
			}
			if bOut.String() != qOut.String() {
				t.Fatalf("bridge query %s/%s differs from query:\nbridge:\n%s\nquery:\n%s",
					filter.name, format, bOut.String(), qOut.String())
			}
			if filter.name == "all" {
				allOutput[format] = bOut.String()
			}
		}
	}

	// Default is jsonl; aliases and case-insensitive names normalize like query.
	var defaultOut, defaultErr bytes.Buffer
	if err := runBridge([]string{"query", "--db", db}, &defaultOut, &defaultErr); err != nil {
		t.Fatalf("bridge query default: %v (%s)", err, defaultErr.String())
	}
	if defaultOut.String() != allOutput["jsonl"] {
		t.Fatalf("default bridge query differs from --format jsonl:\n%s\n%s",
			defaultOut.String(), allOutput["jsonl"])
	}
	for alias, canonical := range map[string]string{
		"json":     "jsonl",
		"ndjson":   "jsonl",
		"array":    "json-array",
		"json-arr": "json-array",
		"CSV":      "csv",
		"TABLE":    "table",
	} {
		var bOut, bErr bytes.Buffer
		if err := runBridge([]string{"query", "--db", db, "--format", alias}, &bOut, &bErr); err != nil {
			t.Fatalf("bridge query --format %s: %v (%s)", alias, err, bErr.String())
		}
		if bOut.String() != allOutput[canonical] {
			t.Fatalf("bridge query --format %s differs from %s:\n%s\n%s",
				alias, canonical, bOut.String(), allOutput[canonical])
		}
	}

	// --raw still replays the stored NDJSON bytes exactly.
	var rawOut, rawErr bytes.Buffer
	if err := runBridge([]string{"query", "--db", db, "--raw"}, &rawOut, &rawErr); err != nil {
		t.Fatalf("bridge query --raw: %v (%s)", err, rawErr.String())
	}
	if rawOut.String() != strings.Join(bridgeEventLines(), "\n")+"\n" {
		t.Fatalf("bridge query --raw output = %q", rawOut.String())
	}

	// Validation happens before any output is written.
	for _, args := range [][]string{
		{"query", "--db", db, "--raw", "--format", "table"},
		{"query", "--db", db, "--raw", "--format", "jsonl"},
		{"query", "--db", db, "--format", "yaml"},
	} {
		var badOut, badErr bytes.Buffer
		if err := runBridge(args, &badOut, &badErr); err == nil {
			t.Fatalf("runBridge(%v) = nil, want error", args)
		}
		if badOut.Len() != 0 {
			t.Fatalf("runBridge(%v) stdout = %q, want empty", args, badOut.String())
		}
	}

	// --stats only adds one stderr JSON line; formatted stdout is unchanged.
	var tableOut, tableErr bytes.Buffer
	if err := runBridge([]string{"query", "--db", db, "--format", "table"}, &tableOut, &tableErr); err != nil {
		t.Fatalf("bridge query table: %v (%s)", err, tableErr.String())
	}
	var statsOut, statsErr bytes.Buffer
	if err := runBridge([]string{"query", "--db", db, "--format", "table", "--stats"}, &statsOut, &statsErr); err != nil {
		t.Fatalf("bridge query table --stats: %v (%s)", err, statsErr.String())
	}
	if statsOut.String() != tableOut.String() {
		t.Fatalf("--stats changed formatted stdout:\n%s\n%s", statsOut.String(), tableOut.String())
	}
	if got := decodeQueryStats(t, statsErr.String()); got["matched"] != int64(3) || got["lines"] != int64(3) {
		t.Fatalf("bridge table --stats = %v", got)
	}
}
