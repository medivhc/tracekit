package tracekit_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"medivhc/tracekit/bridge"
)

// t62Line builds a wire line with distinct ids/levels/events/kv so every group
// dimension is distinguishable.
func t62Line(tsNS int64, level, event, kv string, trace, span, parent uint64) string {
	return fmt.Sprintf(
		`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x%x","span":"0x%x","parent":"0x%x","event":%q,"kv":{%s}}`,
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level,
		trace, span, parent, event, kv)
}

// t62Fixture writes one segment, ingests it into a fresh database with Go and
// returns the database path. The kv values deliberately include a boolean, a
// float and a string with spaces: the naive `str(value)` rendering differs from
// the shared group-key rules on all three, so a parity test over this corpus
// cannot pass by accident.
func t62Fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	seg := filepath.Join(dir, "seg-0001.ndjson")
	t47Write(t, seg,
		t62Line(1000, "info", "http.request", `"queue":"inbound","len":8`, 1, 2, 0),
		t62Line(2000, "warn", "http.request", `"queue":"inbound","len":64`, 1, 3, 2),
		t62Line(3000, "error", "queue.drop", `"len":64,"reason":"two words"`, 9, 10, 2),
		t62Line(4000, "info", "queue.enqueue", `"queue":"retry","ok":true,"ratio":1.5`, 9, 11, 2),
	)
	db := filepath.Join(dir, "trace.db")
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()
	if res, err := store.Sync(seg, bridge.SyncOptions{}); err != nil || res.Inserted != 4 {
		t.Fatalf("bridge.Sync = %+v, %v", res, err)
	}
	return db
}

// t62Want is the group-count expectation shared by both implementations. It is
// derived from the fixture above, not from either implementation.
var t62Want = map[string]map[string]int64{
	"level":     {"info": 2, "warn": 1, "error": 1},
	"event":     {"http.request": 2, "queue.drop": 1, "queue.enqueue": 1},
	"trace":     {"0x1": 2, "0x9": 2},
	"span":      {"0x2": 1, "0x3": 1, "0xa": 1, "0xb": 1},
	"parent":    {"0": 1, "0x2": 3},
	"kv:queue":  {"inbound": 2, "retry": 1, "(missing)": 1},
	"kv:len":    {"8": 1, "64": 2, "(missing)": 1},
	"kv:reason": {`"two words"`: 1, "(missing)": 3},
	"kv:ok":     {"true": 1, "(missing)": 3},
	"kv:ratio":  {"1.5": 1, "(missing)": 3},
}

// TestBridgeGroupCountsGoMatchesExpected pins the Go store against the fixture
// expectation directly, so a broken expectation cannot hide behind Python
// agreeing with Go.
func TestBridgeGroupCountsGoMatchesExpected(t *testing.T) {
	db := t62Fixture(t)
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	defer store.Close()
	for dim, want := range t62Want {
		got, err := store.GroupCounts(dim)
		if err != nil {
			t.Fatalf("GroupCounts(%q): %v", dim, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("GroupCounts(%q) = %v, want %v", dim, got, want)
		}
	}
}

// TestPythonBridgeGroupCountsParity runs the Python store against a
// Go-ingested database and requires identical keys and counts for every
// dimension. Python must not silently diverge on id formatting or kv value
// rendering.
func TestPythonBridgeGroupCountsParity(t *testing.T) {
	db := t62Fixture(t)
	wantJSON, err := json.Marshal(t62Want)
	if err != nil {
		t.Fatal(err)
	}

	out := t47Python(t, t.TempDir(), `
import json, sys
from tracekit_embed.bridge import Store

db = sys.argv[1]
want = json.loads(sys.argv[2])
store = Store(db)
try:
    got = {}
    for dim in want:
        got[dim] = store.group_counts(dim)
    none_rows = store.group_counts("none")
    print(json.dumps({"groups": got, "none": none_rows}, separators=(",", ":")))
finally:
    store.close()
`, db, string(wantJSON))

	var payload struct {
		Groups map[string]map[string]int64 `json:"groups"`
		None   map[string]int64            `json:"none"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode Python group counts %q: %v", out, err)
	}
	if payload.None != nil {
		t.Fatalf("Python group_counts(\"none\") = %v, want null", payload.None)
	}
	for dim, want := range t62Want {
		got, ok := payload.Groups[dim]
		if !ok {
			t.Fatalf("Python did not report dimension %q", dim)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Python group_counts(%q) = %v, want %v", dim, got, want)
		}
	}
	// Guard against a fixture change that leaves an unused expectation.
	if len(payload.Groups) != len(t62Want) {
		t.Fatalf("Python reported %d dimensions, want %d", len(payload.Groups), len(t62Want))
	}
}
