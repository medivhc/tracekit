package tracekitx_test

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func findSDKEvent(t *testing.T, evs []tracekitx.Event, name string) tracekitx.Event {
	t.Helper()
	for _, ev := range evs {
		if ev.Name == name {
			return ev
		}
	}
	t.Fatalf("event %q not found in %v", name, evs)
	return tracekitx.Event{}
}

// TestEmitErrorTruncationMarker pins the adoption-review request: a clipped
// diagnostic is visible in the wire payload instead of being silently cut.
func TestEmitErrorTruncationMarker(t *testing.T) {
	rt, err := tracekitx.Init(tracekitx.Config{Service: "trunc", Capacity: 64})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	rt.EmitError(context.Background(), "short.error", errors.New("boom"))
	rt.EmitError(context.Background(), "long.error", errors.New(strings.Repeat("é", 200)))
	rt.EmitError(context.Background(), "kept.error", errors.New(strings.Repeat("x", 200)),
		tracekitx.Bool("trunc_error", false))

	evs := rt.Snapshot()
	short := findSDKEvent(t, evs, "short.error")
	if _, ok := short.KV["trunc_error"]; ok {
		t.Fatalf("short.error got trunc_error = %v", short.KV["trunc_error"])
	}
	long := findSDKEvent(t, evs, "long.error")
	if got, ok := long.KV["trunc_error"].(bool); !ok || !got {
		t.Fatalf("long.error trunc_error = %v (%T), want true", long.KV["trunc_error"], long.KV["trunc_error"])
	}
	kept := findSDKEvent(t, evs, "kept.error")
	if got, ok := kept.KV["trunc_error"].(bool); !ok || got {
		t.Fatalf("caller trunc_error = %v (%T), want false", kept.KV["trunc_error"], kept.KV["trunc_error"])
	}
}

// TestQueryRequireDirThroughSDK keeps the core option reachable from the
// recommended SDK entry point and preserves the tracekitx query prefix.
func TestQueryRequireDirThroughSDK(t *testing.T) {
	rt, err := tracekitx.Init(tracekitx.Config{Service: "require-dir", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	missing := filepath.Join(t.TempDir(), "missing")
	if evs, err := rt.Query(tracekitx.QueryFilter{Dir: missing}); err != nil || len(evs) != 0 {
		t.Fatalf("Query(missing dir) = %v, %v; want empty, nil", evs, err)
	}
	_, err = rt.Query(tracekitx.QueryFilter{Dir: missing, RequireDir: true})
	if err == nil {
		t.Fatal("Query(RequireDir, missing dir) returned nil error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Query error = %v, want fs.ErrNotExist", err)
	}
	if !strings.HasPrefix(err.Error(), "tracekitx: query:") ||
		!strings.Contains(err.Error(), missing) {
		t.Fatalf("Query error = %q, want tracekitx: query prefix and path", err)
	}
}
