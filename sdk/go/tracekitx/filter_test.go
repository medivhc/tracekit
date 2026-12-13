package tracekitx

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// seedRuntime initializes a runtime with one persisted event and returns it
// with its segment directory.
func seedRuntime(t *testing.T, service, event string) (*Runtime, string) {
	t.Helper()
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 16, Service: service})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	rt.EmitRoot(LevelInfo, event)
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	return rt, dir
}

// TestResolveFilterDirIsFileAcrossReadPaths pins the shared file-vs-directory
// guard that Query, CheckIndex, Export and ExportFile used to copy. Each path
// keeps its own stable error prefix.
func TestResolveFilterDirIsFileAcrossReadPaths(t *testing.T) {
	rt, err := Init(Config{Service: "filter-file", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	file := filepath.Join(t.TempDir(), "tracekit-1.ndjson")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	out := filepath.Join(t.TempDir(), "out.jsonl")

	cases := []struct {
		name   string
		prefix string
		call   func() error
	}{
		{"query", "tracekitx: query:", func() error {
			_, err := rt.Query(QueryFilter{Dir: file})
			return err
		}},
		{"check index", "tracekitx: check index:", func() error {
			_, err := rt.CheckIndex(nil, QueryFilter{Dir: file})
			return err
		}},
		{"export", "tracekitx: export:", func() error {
			_, err := rt.Export(io.Discard, QueryFilter{Dir: file}, ExportOptions{})
			return err
		}},
		{"export file", "tracekitx: export:", func() error {
			_, err := rt.ExportFile(out, QueryFilter{Dir: file}, ExportOptions{})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("dir pointing at a file was accepted")
			}
			if !strings.HasPrefix(err.Error(), tc.prefix) {
				t.Fatalf("error = %q, want prefix %q", err, tc.prefix)
			}
			if !strings.Contains(err.Error(), "is a file") || !strings.Contains(err.Error(), "Files") {
				t.Fatalf("error = %q, want file-vs-directory hint", err)
			}
		})
	}
}

// TestResolveFilterDefaultsRuntimeDir keeps the empty-filter fallback shared by
// Query, Export and BuildIndex/CheckIndex.
func TestResolveFilterDefaultsRuntimeDir(t *testing.T) {
	rt, dir := seedRuntime(t, "filter-default", "filter.default")
	defer rt.Close()

	events, err := rt.Query(QueryFilter{Event: "filter.default"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 1 || events[0].Name != "filter.default" {
		t.Fatalf("Query = %+v, want one filter.default event", events)
	}

	var buf bytes.Buffer
	stats, err := rt.Export(&buf, QueryFilter{Event: "filter.default"}, ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if stats.Matched != 1 || !strings.Contains(buf.String(), "filter.default") {
		t.Fatalf("Export matched=%d output=%q, want one event", stats.Matched, buf.String())
	}

	idx, err := rt.BuildIndex(QueryFilter{})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	if len(idx.Segments) == 0 {
		t.Fatal("BuildIndex with an empty filter did not use the runtime directory")
	}
	check, err := rt.CheckIndex(idx, QueryFilter{})
	if err != nil {
		t.Fatalf("CheckIndex: %v", err)
	}
	if !check.OK() || check.Fresh == 0 {
		t.Fatalf("CheckIndex = %+v, want fresh entries in %s", check, dir)
	}
}

// TestResolveFilterKeepsExplicitFiles makes sure the default-directory fill
// never overrides an explicit Files selection.
func TestResolveFilterKeepsExplicitFiles(t *testing.T) {
	rt, _ := seedRuntime(t, "filter-explicit", "filter.default")
	defer rt.Close()
	other, otherDir := seedRuntime(t, "filter-other", "filter.explicit")
	defer other.Close()

	files, err := tracekit.Files(tracekit.QueryFilter{Dir: otherDir})
	if err != nil || len(files) == 0 {
		t.Fatalf("Files(%s) = %v, %v", otherDir, files, err)
	}
	events, err := rt.Query(QueryFilter{Files: files, Event: "filter.explicit"})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(events) != 1 || events[0].Name != "filter.explicit" {
		t.Fatalf("Query = %+v, want only filter.explicit", events)
	}
}
