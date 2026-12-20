package main

import (
	"bytes"
	"strings"
	"testing"
)

// bridgeAggFixture ingests the aggregate fixture into a fresh SQLite database so
// the bridge and NDJSON summaries run over the exact same events.
func bridgeAggFixture(t *testing.T) (db, dir string) {
	t.Helper()
	dir = t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1_000, "info", "http.request", `"dur":100,"queue":"inbound"`, 1, 1),
		testLine(2_000, "info", "http.request", `"dur":300,"queue":"inbound"`, 1, 2),
		testLine(3_000, "warn", "db.query", `"dur":50,"queue":"outbound"`, 1, 3),
		testLine(4_000, "error", "db.query", `"dur":150`, 1, 4),
	)
	db = t.TempDir() + "/trace.db"
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}
	return db, dir
}

// TestBridgeQueryAggregateMatchesNDJSONQuery runs the same aggregate over the
// same events through `bridge query --agg` and `query --agg` and requires the
// stdout bytes to match, so the SQLite summary cannot drift from the NDJSON one.
func TestBridgeQueryAggregateMatchesNDJSONQuery(t *testing.T) {
	db, dir := bridgeAggFixture(t)
	cases := [][]string{
		{"--agg", "count"},
		{"--agg", "sum", "--agg-field", "dur"},
		{"--agg", "avg", "--agg-field", "dur"},
		{"--agg", "p50", "--agg-field", "dur"},
		{"--agg", "p95", "--agg-field", "dur"},
		{"--agg", "count", "--group-by", "level", "--top", "0"},
		{"--agg", "count", "--group-by", "event", "--top", "0"},
		{"--agg", "sum", "--agg-field", "dur", "--group-by", "event", "--top", "0"},
		{"--agg", "count", "--group-by", "kv:queue", "--top", "0"},
		{"--agg", "count", "--group-by", "trace", "--top", "0"},
		{"--agg", "sum", "--agg-field", "dur", "--group-by", "event", "--top", "1"},
	}
	for _, args := range cases {
		args := args
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var bridgeOut, bridgeErr bytes.Buffer
			if err := runBridge(append([]string{"query", "--db", db}, args...), &bridgeOut, &bridgeErr); err != nil {
				t.Fatalf("bridge query %v: %v (%s)", args, err, bridgeErr.String())
			}
			var ndjsonOut, ndjsonErr bytes.Buffer
			if err := runQuery(append([]string{"--dir", dir}, args...), strings.NewReader(""), &ndjsonOut, &ndjsonErr); err != nil {
				t.Fatalf("query %v: %v (%s)", args, err, ndjsonErr.String())
			}
			if bridgeOut.String() != ndjsonOut.String() {
				t.Fatalf("bridge %v:\n%s\nwant NDJSON:\n%s", args, bridgeOut.String(), ndjsonOut.String())
			}
		})
	}
}

// TestBridgeQueryAggregateFiltersAndFormats proves the aggregate honours the
// shared filter flags, reuses every output formatter, and writes the same
// ScanStats line as the row path.
func TestBridgeQueryAggregateFiltersAndFormats(t *testing.T) {
	db, _ := bridgeAggFixture(t)

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"query", "--db", db, "--event", "db.query",
		"--agg", "sum", "--agg-field", "dur", "--stats"}, &out, &errOut); err != nil {
		t.Fatalf("bridge query agg filter: %v (%s)", err, errOut.String())
	}
	res := decodeAgg(t, out.String())
	if res.Value != 200 || res.Events != 2 || res.Samples != 2 {
		t.Fatalf("filtered sum = %+v, want 200 over 2 events", res)
	}
	stats := decodeQueryStats(t, errOut.String())
	if stats["lines"] != 2 || stats["matched"] != 2 || stats["files"] != 0 {
		t.Fatalf("stats = %v, want lines/matched 2 and files 0", stats)
	}

	for _, format := range []string{"json-array", "csv", "text", "table", "logfmt"} {
		format := format
		t.Run(format, func(t *testing.T) {
			var bridgeOut, bridgeErr bytes.Buffer
			if err := runBridge([]string{"query", "--db", db, "--agg", "count",
				"--group-by", "event", "--top", "0", "--format", format},
				&bridgeOut, &bridgeErr); err != nil {
				t.Fatalf("bridge query --format %s: %v (%s)", format, err, bridgeErr.String())
			}
			if bridgeOut.Len() == 0 {
				t.Fatalf("bridge query --format %s wrote nothing", format)
			}
		})
	}
}

// TestBridgeQueryAggregateRejectsBadFlags pins the pre-scan validation: the
// dependent flags require --agg, --raw conflicts with --agg, and unknown modes
// or group dimensions fail before the database is opened, leaving stdout empty.
func TestBridgeQueryAggregateRejectsBadFlags(t *testing.T) {
	db, _ := bridgeAggFixture(t)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--agg-field", "dur"}, "--agg-field requires --agg"},
		{[]string{"--group-by", "event"}, "--group-by requires --agg"},
		{[]string{"--top", "3"}, "--top requires --agg"},
		{[]string{"--agg", "count", "--top", "3"}, "--top requires --group-by"},
		{[]string{"--agg", "median"}, "unknown"},
		{[]string{"--agg", "count", "--group-by", "service"}, "unknown"},
		{[]string{"--agg", "sum", "--agg-field", " "}, "must not be empty"},
		{[]string{"--agg", "count", "--raw"}, "cannot be combined"},
		{[]string{"--agg", "count", "--top", "-1"}, "must be >= 0"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runBridge(append([]string{"query", "--db", db}, tc.args...), &out, &errOut)
			if err == nil {
				t.Fatalf("bridge query %v accepted bad flags", tc.args)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", out.String())
			}
		})
	}
}

// TestBridgeQueryAggregateMissingDB checks the aggregate path still validates the
// database before doing any work.
func TestBridgeQueryAggregateMissingDB(t *testing.T) {
	var out, errOut bytes.Buffer
	err := runBridge([]string{"query", "--db", t.TempDir() + "/nope.db", "--agg", "count"}, &out, &errOut)
	if err == nil {
		t.Fatal("bridge query accepted a missing database")
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", out.String())
	}
}
