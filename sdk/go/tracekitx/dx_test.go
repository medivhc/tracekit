package tracekitx_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// TestInitDirFileErrorNamesPath pins the SDK-side wrapping: the core error
// already names the directory, and Init adds the SDK frame without hiding it.
func TestInitDirFileErrorNamesPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.ndjson")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := tracekitx.Init(tracekitx.Config{Dir: path})
	if err == nil {
		t.Fatal("Init accepted a file as Config.Dir")
	}
	for _, want := range []string{"tracekitx: init:", "create segment dir", path} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Init error = %q, want substring %q", err, want)
		}
	}
}

// TestAggregateGroupsTopErrorIncludesValue keeps the argument error actionable
// and works even on a nil runtime, because validation happens before any scan.
func TestAggregateGroupsTopErrorIncludesValue(t *testing.T) {
	var rt *tracekitx.Runtime
	_, err := rt.AggregateGroups(tracekitx.QueryFilter{}, tracekitx.AggCount, "", "level", -2)
	if err == nil {
		t.Fatal("AggregateGroups accepted a negative top")
	}
	for _, want := range []string{"top must be >= 0, got -2", "0 means all groups"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("AggregateGroups error = %q, want substring %q", err, want)
		}
	}
}
