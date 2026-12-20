package bridge

import (
	"path/filepath"
	"reflect"
	"testing"
)

// groupFixture ingests a small corpus whose ids, levels, events and kv values
// all differ so each dimension produces a distinguishable key set.
func groupFixture(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	writeFile(t, path,
		`{"v":1,"ts":"1970-01-01T00:00:00.000001Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"http.request","kv":{"queue":"inbound","len":8}}`,
		`{"v":1,"ts":"1970-01-01T00:00:00.000002Z","ts_ns":2000,"level":"warn","trace":"0x1","span":"0x3","parent":"0x2","event":"http.request","kv":{"queue":"inbound","len":64}}`,
		`{"v":1,"ts":"1970-01-01T00:00:00.000003Z","ts_ns":3000,"level":"error","trace":"0x9","span":"0xa","parent":"0x2","event":"queue.drop","kv":{"len":64,"reason":"full"}}`,
	)
	store, err := Open(filepath.Join(dir, "trace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if res, err := store.Sync(path, SyncOptions{}); err != nil || res.Inserted != 3 {
		t.Fatalf("seed sync = %+v, %v", res, err)
	}
	return store
}

// TestGroupCountsDimensions checks every documented dimension against counts
// computed from the fixture, including the zero-id and 0x id renderings and the
// missing-key bucket.
func TestGroupCountsDimensions(t *testing.T) {
	store := groupFixture(t)
	cases := []struct {
		dim  string
		want map[string]int64
	}{
		{"level", map[string]int64{"info": 1, "warn": 1, "error": 1}},
		{"event", map[string]int64{"http.request": 2, "queue.drop": 1}},
		{"trace", map[string]int64{"0x1": 2, "0x9": 1}},
		{"span", map[string]int64{"0x2": 1, "0x3": 1, "0xa": 1}},
		{"parent", map[string]int64{"0": 1, "0x2": 2}},
		{"kv:queue", map[string]int64{"inbound": 2, "(missing)": 1}},
		{"kv:len", map[string]int64{"8": 1, "64": 2}},
		{"kv:reason", map[string]int64{"full": 1, "(missing)": 2}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.dim, func(t *testing.T) {
			got, err := store.GroupCounts(tc.dim)
			if err != nil {
				t.Fatalf("GroupCounts(%q): %v", tc.dim, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("GroupCounts(%q) = %v, want %v", tc.dim, got, tc.want)
			}
		})
	}
}

// TestGroupCountsNoneIsNil keeps the "no group rows" dimensions distinct from
// an empty (but present) map so the CLI can omit the row entirely.
func TestGroupCountsNoneIsNil(t *testing.T) {
	store := groupFixture(t)
	for _, dim := range []string{"", "none", "  none  "} {
		got, err := store.GroupCounts(dim)
		if err != nil {
			t.Fatalf("GroupCounts(%q): %v", dim, err)
		}
		if got != nil {
			t.Fatalf("GroupCounts(%q) = %v, want nil", dim, got)
		}
	}
}

// TestNormalizeGroupDimension pins the canonical spelling and the error text so
// the CLI usage string and the store stay in sync.
func TestNormalizeGroupDimension(t *testing.T) {
	ok := map[string]string{
		"":            "",
		"none":        "none",
		" level ":     "level",
		"event":       "event",
		"span":        "span",
		"trace":       "trace",
		"parent":      "parent",
		"kv:queue":    "kv:queue",
		"kv: queue  ": "kv:queue",
	}
	for in, want := range ok {
		got, err := NormalizeGroupDimension(in)
		if err != nil {
			t.Fatalf("NormalizeGroupDimension(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeGroupDimension(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"nope", "kv:", "kv:   "} {
		if _, err := NormalizeGroupDimension(bad); err == nil {
			t.Fatalf("NormalizeGroupDimension(%q) accepted an invalid dimension", bad)
		}
	}
}
