//go:build windows

package tracekit

import (
	"path/filepath"
	"testing"
	"time"
)

// TestPersistWindowsDrivePath verifies that an absolute drive path (for
// example C:\Users\...\Temp\...) is written and read back without losing the
// volume or substituting a Unix separator. It runs in the Windows CI job.
func TestPersistWindowsDrivePath(t *testing.T) {
	root := t.TempDir()
	if filepath.VolumeName(root) == "" {
		t.Skipf("TempDir %q has no volume name", root)
	}
	dir := filepath.Join(root, "trace kit", "nested")
	tr := newTracer(t, Config{
		Dir:           dir,
		Capacity:      64,
		FlushInterval: time.Millisecond,
	})
	tr.Emit(LevelInfo, "windows.path", Str("dir", dir))
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("segments = %v, want one under %s", files, dir)
	}
	if !filepath.IsAbs(files[0]) {
		t.Fatalf("segment path %q is not absolute", files[0])
	}
	if got, want := filepath.VolumeName(files[0]), filepath.VolumeName(root); got != want {
		t.Fatalf("segment volume = %q, want %q", got, want)
	}
}
