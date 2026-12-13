package tracekitx

import (
	"os"
	"path/filepath"
	"testing"

	"medivhc/tracekit"
)

func TestRuntimeCheckIndexReportsDrift(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	idx, err := rt.BuildIndex(tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	check, err := rt.CheckIndex(idx, tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("CheckIndex: %v", err)
	}
	if !check.OK() || check.Fresh == 0 {
		t.Fatalf("fresh check = %+v", check)
	}
	for _, entry := range check.Entries {
		if entry.Status != IndexFresh {
			t.Fatalf("fresh check has %s entry %+v", entry.Status, entry)
		}
	}

	// Appending an event grows the segment, so the cache must report stale.
	rt.EmitRoot(LevelInfo, "agg.six", Int("n", 6))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	check, err = rt.CheckIndex(idx, tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("CheckIndex after append: %v", err)
	}
	if check.OK() || check.Stale == 0 {
		t.Fatalf("check after append = %+v", check)
	}

	// An empty runtime directory falls back to the runtime dir.
	if _, err := rt.CheckIndex(idx, tracekit.QueryFilter{}); err != nil {
		t.Fatalf("default-dir CheckIndex: %v", err)
	}
}

func TestRuntimeCheckIndexErrors(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	file := filepath.Join(t.TempDir(), "one.ndjson")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.CheckIndex(nil, tracekit.QueryFilter{Dir: file}); err == nil {
		t.Fatal("CheckIndex with a file as Dir did not fail")
	}

	// A nil index means "nothing cached": every segment is untracked, which is
	// a report, not an error.
	check, err := rt.CheckIndex(nil, tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("CheckIndex(nil): %v", err)
	}
	if check.OK() || check.Untracked == 0 {
		t.Fatalf("nil index check = %+v", check)
	}
}
