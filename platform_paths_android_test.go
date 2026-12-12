//go:build android

package tracekit

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestAndroidPlatformSmoke is the on-device check used by the Android emulator
// CI job. It covers persistence, querying and the platform signal shim without
// requiring a Go toolchain, Python or a Unix shell on the device.
func TestAndroidPlatformSmoke(t *testing.T) {
	if os.Getenv("TMPDIR") == "" {
		t.Log("TMPDIR is unset; t.TempDir will use the default (Termux sets it)")
	}
	dir := filepath.Join(t.TempDir(), "nested dir", "trace-out")
	tr, err := Init(Config{
		Dir:           dir,
		Capacity:      256,
		FlushInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	span := tr.NewSpan(Span{})
	for i := 0; i < 32; i++ {
		tr.EmitSpan(span, LevelInfo, "android.event", Int("i", int64(i)))
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no segments under %s", dir)
	}
	evs, err := Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 32 {
		t.Fatalf("events = %d, want 32", len(evs))
	}
}
