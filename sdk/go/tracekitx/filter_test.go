package tracekitx

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// firstSegment returns one persisted segment from dir, failing the test when
// the fixture wrote none.
func firstSegment(t *testing.T, dir string) string {
	t.Helper()
	files, err := tracekit.Files(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no segments in %s", dir)
	}
	return files[0]
}

// TestFilterDefaultsToRuntimeDir pins the shared "empty filter means this
// runtime's segments" rule for every read path that used to carry its own copy
// of it (Query, Aggregate, AggregateGroups, BuildIndex, Export).
func TestFilterDefaultsToRuntimeDir(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	events, err := rt.Query(tracekit.QueryFilter{Event: "agg.*"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("Query returned %d events, want 5", len(events))
	}

	agg, err := rt.Aggregate(tracekit.QueryFilter{Event: "agg.*"}, AggCount, "")
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if agg.Events != 5 {
		t.Fatalf("Aggregate counted %d events, want 5", agg.Events)
	}

	groups, err := rt.AggregateGroups(
		tracekit.QueryFilter{Event: "agg.*"}, AggCount, "", "event", 0)
	if err != nil {
		t.Fatalf("AggregateGroups: %v", err)
	}
	var grouped int64
	for _, row := range groups {
		grouped += row.Events
	}
	if grouped != 5 {
		t.Fatalf("AggregateGroups counted %d events, want 5", grouped)
	}

	idx, err := rt.BuildIndex(tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	if len(idx.Segments) == 0 {
		t.Fatalf("BuildIndex on empty filter found no segments in %s", dir)
	}

	var buf bytes.Buffer
	stats, err := rt.Export(&buf, tracekit.QueryFilter{Event: "agg.*"}, ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if stats.Matched != 5 || stats.Written != 5 {
		t.Fatalf("Export stats = %+v, want 5 matched and written", stats)
	}
}

// TestFilterKeepsExplicitFiles pins that the default only applies when the
// filter names neither a directory nor files.
func TestFilterKeepsExplicitFiles(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	segment := firstSegment(t, dir)
	resolved := rt.defaultFilter(tracekit.QueryFilter{Files: []string{segment}})
	if resolved.Dir != "" {
		t.Fatalf("defaultFilter set Dir=%q for an explicit Files filter", resolved.Dir)
	}
	if len(resolved.Files) != 1 || resolved.Files[0] != segment {
		t.Fatalf("defaultFilter changed Files: %v", resolved.Files)
	}
}

// TestResolveFilterRejectsFileDir covers the shared file-vs-directory guard:
// each operation keeps its own stable prefix while sharing one implementation,
// and the returned filter is left untouched.
func TestResolveFilterRejectsFileDir(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	segment := firstSegment(t, dir)
	for _, op := range []string{"query", "export", "check index"} {
		t.Run(op, func(t *testing.T) {
			resolved, err := rt.resolveFilter(tracekit.QueryFilter{Dir: segment}, op)
			if err == nil {
				t.Fatal("resolveFilter accepted a file as Dir")
			}
			wantPrefix := "tracekitx: " + op + ": "
			if !strings.HasPrefix(err.Error(), wantPrefix) {
				t.Fatalf("error = %q, want prefix %q", err, wantPrefix)
			}
			if !strings.Contains(err.Error(), "is a file") ||
				!strings.Contains(err.Error(), "use Files for a single segment") {
				t.Fatalf("error = %q, want file-vs-directory hint", err)
			}
			if resolved.Dir != segment {
				t.Fatalf("error path changed Dir to %q, want %q", resolved.Dir, segment)
			}
		})
	}
}

// TestReadPathsShareFileDirGuard drives the exported methods so a future change
// cannot drop the guard from one of them.
func TestReadPathsShareFileDirGuard(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	f := tracekit.QueryFilter{Dir: firstSegment(t, dir)}
	if _, err := rt.Query(f); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: query: ") {
		t.Fatalf("Query error = %v, want tracekitx: query prefix", err)
	}
	if _, err := rt.Export(&bytes.Buffer{}, f, ExportOptions{}); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: export: ") {
		t.Fatalf("Export error = %v, want tracekitx: export prefix", err)
	}
	target := filepath.Join(t.TempDir(), "out.jsonl")
	if _, err := rt.ExportFile(target, f, ExportOptions{}); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: export: ") {
		t.Fatalf("ExportFile error = %v, want tracekitx: export prefix", err)
	}
	// The guard runs before idx is used, so a nil index still reports the hint
	// instead of panicking.
	if _, err := rt.CheckIndex(nil, f); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: check index: ") {
		t.Fatalf("CheckIndex error = %v, want tracekitx: check index prefix", err)
	}
}

// TestStreamingPathsUseCoreFileDirError documents the behavior Aggregate and
// BuildIndex have always had: they do not run the SDK guard, so a file-as-dir
// filter surfaces the core tracekit hint wrapped in the operation prefix. The
// refactor moved them onto defaultFilter (no guard) on purpose so the message
// chain stays identical.
func TestStreamingPathsUseCoreFileDirError(t *testing.T) {
	rt, dir := aggFixture(t)
	defer rt.Close()

	segment := firstSegment(t, dir)
	_, err := rt.Aggregate(tracekit.QueryFilter{Dir: segment}, AggCount, "")
	if err == nil || !strings.HasPrefix(err.Error(), "tracekitx: aggregate: ") {
		t.Fatalf("Aggregate(file dir) error = %v, want tracekitx: aggregate prefix", err)
	}
	if !strings.Contains(err.Error(), "tracekit: query:") {
		t.Fatalf("Aggregate(file dir) error = %v, want the core query hint", err)
	}

	_, err = rt.BuildIndex(tracekit.QueryFilter{Dir: segment})
	if err == nil || !strings.HasPrefix(err.Error(), "tracekitx: build index: ") {
		t.Fatalf("BuildIndex(file dir) error = %v, want tracekitx: build index prefix", err)
	}
}
