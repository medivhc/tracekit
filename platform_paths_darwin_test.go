//go:build darwin

package tracekit

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPersistDarwinPlatformPaths verifies the native macOS CI path contract.
// macOS temp directories live under /var/folders (symlinked to /private/var),
// and user data commonly lives under ~/Library/Application Support with spaces
// and non-ASCII names. Segment creation, globbing and Query must all agree on
// filepath.Clean/Join without assuming a Linux-style /tmp layout.
func TestPersistDarwinPlatformPaths(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Library", "Application Support", "trace kit 日志")
	tr := newTracer(t, Config{
		Dir:           dir + string(os.PathSeparator),
		Capacity:      64,
		FlushInterval: time.Millisecond,
	})
	tr.Emit(LevelInfo, "darwin.path.event", Str("dir", dir), Int("pid", int64(os.Getpid())))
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
	if len(evs) != 1 || evs[0].Name != "darwin.path.event" {
		t.Fatalf("events = %v, want darwin.path.event", namesOf(evs))
	}
}
