package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// bridgeStatsByFixture ingests the shared stats fixture into a fresh SQLite
// database and returns the database path plus the segment directory, so the
// NDJSON and bridge summaries can be compared over the exact same events.
func bridgeStatsByFixture(t *testing.T) (db, dir string) {
	t.Helper()
	dir = statsByFixture(t)
	db = filepath.Join(t.TempDir(), "trace.db")
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}
	return db, dir
}

// TestBridgeStatsByMatchesNDJSONStats proves `bridge stats --by DIM` and
// `tracekit stats --by DIM` agree on the group keys and counts for every
// dimension, including the parent and kv:KEY dimensions added in T-61. The
// bridge reads ids and kv back out of SQLite, so this guards against the two
// code paths rendering keys differently.
//
// level and event keep their historical dedicated rows in both commands, so
// those two dimensions are compared through Levels/EventsByName while the id
// and kv dimensions are compared through the Groups map.
func TestBridgeStatsByMatchesNDJSONStats(t *testing.T) {
	db, dir := bridgeStatsByFixture(t)

	for _, dim := range []string{"level", "event", "trace", "span", "parent", "kv:queue", "kv:reason", "kv:missing"} {
		dim := dim
		t.Run(dim, func(t *testing.T) {
			var bridgeOut, bridgeErr bytes.Buffer
			if err := runBridge([]string{"stats", "--db", db, "--by", dim, "--top", "0", "--json"},
				&bridgeOut, &bridgeErr); err != nil {
				t.Fatalf("bridge stats --by %s: %v (%s)", dim, err, bridgeErr.String())
			}
			var payload struct {
				By           string           `json:"by"`
				Levels       map[string]int64 `json:"Levels"`
				EventsByName map[string]int64 `json:"EventsByName"`
				Groups       map[string]int64 `json:"groups"`
			}
			if err := json.Unmarshal(bridgeOut.Bytes(), &payload); err != nil {
				t.Fatalf("decode bridge stats json: %v\n%s", err, bridgeOut.String())
			}
			if payload.By != dim {
				t.Fatalf("bridge by = %q, want %q", payload.By, dim)
			}

			var ndjsonOut, ndjsonErr bytes.Buffer
			if err := runStats([]string{"--dir", dir, "--by", dim, "--top", "0", "--json"},
				&ndjsonOut, &ndjsonErr); err != nil {
				t.Fatalf("stats --by %s: %v (%s)", dim, err, ndjsonErr.String())
			}
			var ndjsonPayload struct {
				By           string           `json:"by"`
				Levels       map[string]int64 `json:"levels"`
				EventsByName map[string]int64 `json:"events_by_name"`
				Groups       map[string]int64 `json:"groups"`
			}
			if err := json.Unmarshal(ndjsonOut.Bytes(), &ndjsonPayload); err != nil {
				t.Fatalf("decode stats json: %v\n%s", err, ndjsonOut.String())
			}

			bridgeCounts, ndjsonCounts := payload.Groups, ndjsonPayload.Groups
			switch dim {
			case "level":
				bridgeCounts, ndjsonCounts = payload.Levels, ndjsonPayload.Levels
			case "event":
				bridgeCounts, ndjsonCounts = payload.EventsByName, ndjsonPayload.EventsByName
			}
			if len(bridgeCounts) != len(ndjsonCounts) {
				t.Fatalf("%s groups: bridge %v vs ndjson %v", dim, bridgeCounts, ndjsonCounts)
			}
			for key, want := range ndjsonCounts {
				if got, ok := bridgeCounts[key]; !ok || got != want {
					t.Fatalf("%s group %q: bridge %d (present=%v), ndjson %d",
						dim, key, got, ok, want)
				}
			}
		})
	}
}

// TestBridgeStatsByTextRows pins the human-readable shape: the id/kv dimensions
// emit one row labelled with the canonical dimension, while level and event keep
// their dedicated rows. The default `--by event` output must be unchanged.
func TestBridgeStatsByTextRows(t *testing.T) {
	db, _ := bridgeStatsByFixture(t)

	cases := []struct {
		name string
		args []string
		want []string
		deny []string
	}{
		{
			name: "default-event",
			args: []string{"stats", "--db", db},
			want: []string{"event\tqueue.enqueue=2", "event\tqueue.drop=1", "event\tdb.query=1"},
			deny: []string{"\nparent\t", "\nkv:"},
		},
		{
			name: "level",
			args: []string{"stats", "--db", db, "--by", "level"},
			want: []string{"level\t"},
			deny: []string{"\nkv:", "\nparent\t"},
		},
		{
			name: "parent",
			args: []string{"stats", "--db", db, "--by", "parent"},
			want: []string{"parent\t"},
			deny: []string{"\nlevel\t", "\nevent\t"},
		},
		{
			name: "kv",
			args: []string{"stats", "--db", db, "--by", "kv:queue", "--top", "0"},
			want: []string{"kv:queue\t", "inbound=2", "(missing)=1", "retry=1"},
			deny: []string{"\nlevel\t", "\nevent\t"},
		},
		{
			name: "none",
			args: []string{"stats", "--db", db, "--by", "none"},
			deny: []string{"\nlevel\t", "\nevent\t", "\nparent\t", "\nkv:"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if err := runBridge(tc.args, &out, &errOut); err != nil {
				t.Fatalf("runBridge %v: %v (%s)", tc.args, err, errOut.String())
			}
			got := out.String()
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Fatalf("output missing %q:\n%s", want, got)
				}
			}
			for _, deny := range tc.deny {
				if strings.Contains(got, deny) {
					t.Fatalf("output unexpectedly contains %q:\n%s", deny, got)
				}
			}
		})
	}
}

// TestBridgeStatsRejectsUnknownBy keeps the invalid-dimension contract: the
// error names the accepted set, nothing is written to stdout, and it fails
// before any rows are scanned.
func TestBridgeStatsRejectsUnknownBy(t *testing.T) {
	db, _ := bridgeStatsByFixture(t)
	for _, by := range []string{"nope", "kv:", "group"} {
		by := by
		t.Run(by, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runBridge([]string{"stats", "--db", db, "--by", by}, &out, &errOut)
			if err == nil {
				t.Fatalf("--by %q was accepted", by)
			}
			if out.Len() != 0 {
				t.Fatalf("--by %q wrote stdout %q, want empty", by, out.String())
			}
			if !strings.Contains(err.Error(), "unknown group dimension") {
				t.Fatalf("--by %q error = %v", by, err)
			}
			if !strings.Contains(err.Error(), "kv:KEY") {
				t.Fatalf("--by %q error does not list the accepted dimensions: %v", by, err)
			}
		})
	}
}
