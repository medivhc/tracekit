package tracekitx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestErrInvalidConfig(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"capacity", Config{Capacity: -1}},
		{"segment bytes", Config{SegmentBytes: -1}},
		{"flush interval", Config{FlushInterval: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Init(tc.cfg); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("Init(%+v) error = %v, want ErrInvalidConfig", tc.cfg, err)
			}
		})
	}
}

func TestInitFromEnvInvalidConfigIsSentinel(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
	}{
		{"level", "BAD_TRACE_LEVEL", "loud"},
		{"capacity", "BAD_TRACE_CAPACITY", "many"},
		{"segment bytes", "BAD_TRACE_SEGMENT_BYTES", "-1"},
		{"flush", "BAD_TRACE_FLUSH", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			_, err := InitFromEnv("BAD", "bad")
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("%s=%q error = %v, want ErrInvalidConfig", tc.key, tc.value, err)
			}
			if !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error %q does not name %s", err, tc.key)
			}
		})
	}
}

func TestQueryErrorIsWrapped(t *testing.T) {
	rt, err := Init(Config{Service: "query-error", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	missing := filepath.Join(t.TempDir(), "missing.ndjson")
	_, err = rt.Query(QueryFilter{Files: []string{missing}})
	if err == nil {
		t.Fatal("Query on missing dir returned nil error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Query error = %v, want fs.ErrNotExist", err)
	}
	if !strings.HasPrefix(err.Error(), "tracekitx: query:") {
		t.Fatalf("Query error = %q, want tracekitx: query prefix", err)
	}
}

func TestQueryDirIsFile(t *testing.T) {
	rt, err := Init(Config{Service: "query-dir-file", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	file := filepath.Join(t.TempDir(), "tracekit-1.ndjson")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	_, err = rt.Query(QueryFilter{Dir: file})
	if err == nil {
		t.Fatal("Query with Dir pointing at a file returned nil error")
	}
	if !strings.HasPrefix(err.Error(), "tracekitx: query:") {
		t.Fatalf("Query error = %q, want tracekitx: query prefix", err)
	}
	if !strings.Contains(err.Error(), "is a file") || !strings.Contains(err.Error(), "Files") {
		t.Fatalf("Query error = %q, want file-vs-directory hint", err)
	}
}

func TestNilRuntimeQueryAndFlushErrors(t *testing.T) {
	var rt *Runtime
	if evs, err := rt.Query(QueryFilter{}); err != nil || evs != nil {
		t.Fatalf("nil Query = %v, %v; want nil, nil", evs, err)
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("nil Flush = %v, want nil", err)
	}

	live, err := Init(Config{Service: "close-errors", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := live.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := live.Flush(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Flush after Close = %v, want ErrClosed", err)
	}
}
