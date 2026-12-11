package tracekit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchKVOperators(t *testing.T) {
	kv := map[string]any{
		"status": json.Number("500"),
		"path":   "/api/x",
		"ok":     false,
		"dur":    json.Number("1500000"),
	}
	tests := []struct {
		f    KVFilter
		want bool
	}{
		{KVFilter{Key: "status", Value: "500"}, true},
		{KVFilter{Key: "status", Value: "500", Op: "="}, true},
		{KVFilter{Key: "status", Value: "500", Op: "!="}, false},
		{KVFilter{Key: "missing", Value: "x", Op: "!="}, true},
		{KVFilter{Key: "path", Value: "api", Op: "~"}, true},
		{KVFilter{Key: "path", Value: "health", Op: "!~"}, true},
		{KVFilter{Key: "status", Value: "500", Op: ">="}, true},
		{KVFilter{Key: "status", Value: "501", Op: "<"}, true},
		{KVFilter{Key: "dur", Value: "1ms", Op: ">="}, true},
		{KVFilter{Key: "dur", Value: "2ms", Op: "<"}, true},
		{KVFilter{Key: "path", Value: "a", Op: ">"}, false},
		{KVFilter{Key: "ok", Value: "false"}, true},
		{KVFilter{Key: "status", Op: "exists"}, true},
		{KVFilter{Key: "missing", Op: "exists"}, false},
		{KVFilter{Key: "missing", Op: "!exists"}, true},
	}
	for i, tc := range tests {
		if got := matchKV(kv, tc.f); got != tc.want {
			t.Fatalf("case %d %+v = %v, want %v", i, tc.f, got, tc.want)
		}
	}
}

func TestQueryLimitAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"a.ndjson", "b.ndjson"} {
		var lines []string
		for j := 0; j < 3; j++ {
			lines = append(lines, testEventLine(int64(i*10+j), fmt.Sprintf("e%d", j)))
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := Query(QueryFilter{Dir: dir, Limit: 4})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 4 {
		t.Fatalf("events = %d, want 4", len(evs))
	}
}

func TestQueryPartialTrailingLine(t *testing.T) {
	dir := t.TempDir()
	content := testEventLine(1, "good") + "\n" + `{"v":1,"event":"partial`
	if err := os.WriteFile(filepath.Join(dir, "a.ndjson"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	evs, err := Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 1 || evs[0].Name != "good" {
		t.Fatalf("events = %+v, want only good", evs)
	}
}

func TestQueryOversizedAndSkipBad(t *testing.T) {
	dir := t.TempDir()
	huge := `{"v":1,"event":"huge","kv":{"blob":"` + strings.Repeat("x", 9<<20) + `"}}`
	if err := os.WriteFile(filepath.Join(dir, "a.ndjson"), []byte(huge+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Query(QueryFilter{Dir: dir}); err == nil {
		t.Fatal("oversized line should fail")
	}
	if evs, err := Query(QueryFilter{Dir: dir, SkipBad: true}); err != nil || len(evs) != 0 {
		t.Fatalf("SkipBad oversized = %d events, %v; want 0, nil", len(evs), err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.ndjson"), []byte("not json\n"+testEventLine(1, "ok")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Query(QueryFilter{Dir: dir}); err == nil {
		t.Fatal("bad line should fail without SkipBad")
	}
	evs, err := Query(QueryFilter{Dir: dir, SkipBad: true})
	if err != nil {
		t.Fatalf("SkipBad: %v", err)
	}
	if len(evs) != 1 || evs[0].Name != "ok" {
		t.Fatalf("SkipBad events = %+v, want ok", evs)
	}
}

func testEventLine(ts int64, name string) string {
	return fmt.Sprintf(`{"v":1,"ts_ns":%d,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":%q,"kv":{}}`, ts, name)
}
