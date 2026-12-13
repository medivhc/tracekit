package tracekit_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// TestQueryRequireDir pins the opt-in fail-fast behavior requested by the
// five-project adoption review. The zero value stays compatible (a missing
// dir means "no segments yet"), while RequireDir turns a typo into an error.
func TestQueryRequireDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if evs, err := tracekit.Query(tracekit.QueryFilter{Dir: missing}); err != nil || len(evs) != 0 {
		t.Fatalf("Query(missing dir) = %v, %v; want empty, nil", evs, err)
	}
	files, err := tracekit.Files(tracekit.QueryFilter{Dir: missing})
	if err != nil || len(files) != 0 {
		t.Fatalf("Files(missing dir) = %v, %v; want empty, nil", files, err)
	}

	_, err = tracekit.Query(tracekit.QueryFilter{Dir: missing, RequireDir: true})
	if err == nil {
		t.Fatal("Query(RequireDir, missing dir) returned nil error")
	}
	for _, want := range []string{"tracekit: query: dir", missing, "no such file"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Query error = %q, want substring %q", err, want)
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Query error = %v, want fs.ErrNotExist", err)
	}

	empty := t.TempDir()
	if evs, err := tracekit.Query(tracekit.QueryFilter{Dir: empty, RequireDir: true}); err != nil || len(evs) != 0 {
		t.Fatalf("Query(RequireDir, empty dir) = %v, %v; want empty, nil", evs, err)
	}
}

// TestQueryDirIsFile pins the core error for the most common path mistake:
// passing a segment file where a directory is expected. This matches the Go
// SDK and Python Reader instead of silently globbing "<file>/*.ndjson".
func TestQueryDirIsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tracekit-1.ndjson")
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := tracekit.Query(tracekit.QueryFilter{Dir: path})
	if err == nil {
		t.Fatal("Query(Dir=file) returned nil error")
	}
	for _, want := range []string{"tracekit: query: dir", path, "is a file", "Files"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Query error = %q, want substring %q", err, want)
		}
	}
}

// TestDecodeLineAtAddsSource pins the low-level decoder context added for
// callers that stream lines themselves (Reader/CLI already include it).
func TestDecodeLineAtAddsSource(t *testing.T) {
	raw := []byte(`{"v":1,"event":"ok"}`)
	if ev, err := tracekit.DecodeLineAt(raw, "tracekit-1.ndjson", 7); err != nil || ev.Name != "ok" {
		t.Fatalf("DecodeLineAt(valid) = %+v, %v", ev, err)
	}
	_, err := tracekit.DecodeLineAt([]byte("{not json"), "tracekit-1.ndjson", 7)
	if err == nil {
		t.Fatal("DecodeLineAt(invalid) returned nil error")
	}
	for _, want := range []string{"tracekit-1.ndjson:7", "invalid character"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("DecodeLineAt error = %q, want substring %q", err, want)
		}
	}
	if _, err := tracekit.DecodeLineAt([]byte("{not json"), "", 0); err == nil ||
		strings.Contains(err.Error(), ":0:") {
		t.Fatalf("DecodeLineAt(empty source) error = %v, want unprefixed error", err)
	}
}
