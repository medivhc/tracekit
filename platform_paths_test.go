package tracekit

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPersistUsesPlatformPaths exercises a nested directory with spaces and a
// trailing separator. The segment sink must build the filename with
// filepath.Join so the same code works for Windows drive/UNC paths, Android
// Termux home directories and Linux paths.
func TestPersistUsesPlatformPaths(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nested dir", "trace out")
	tr := newTracer(t, Config{
		Dir:           dir + string(os.PathSeparator),
		Capacity:      64,
		FlushInterval: time.Millisecond,
	})
	tr.Emit(LevelInfo, "path.event", Str("dir", dir))
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	files, err := filepath.Glob(filepath.Join(filepath.Clean(dir), "*.ndjson"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("segments = %v, want exactly one under %s", files, dir)
	}
	if got, want := filepath.Dir(files[0]), filepath.Clean(dir); got != want {
		t.Fatalf("segment dir = %q, want %q", got, want)
	}
	if _, err := os.Stat(files[0]); err != nil {
		t.Fatalf("Stat segment: %v", err)
	}

	evs, err := Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 1 || evs[0].Name != "path.event" {
		t.Fatalf("events = %v, want path.event", namesOf(evs))
	}
}
