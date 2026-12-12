package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatsMissingSourceVersusEmptyDir(t *testing.T) {
	var out, errOut bytes.Buffer

	missing := filepath.Join(t.TempDir(), "missing")
	err := runStats([]string{"--dir", missing}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--dir") {
		t.Fatalf("stats --dir missing = %v, want a --dir error", err)
	}

	// An existing directory with no segments is a valid "no data yet" result,
	// matching `query`, not a typo.
	empty := t.TempDir()
	out.Reset()
	if err := runStats([]string{"--dir", empty, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("stats on empty dir: %v", err)
	}
	if !strings.Contains(out.String(), `"segments":0`) || !strings.Contains(out.String(), `"events":0`) {
		t.Fatalf("empty-dir stats = %s, want zero segments/events", out.String())
	}

	err = runStats([]string{"--file", filepath.Join(empty, "missing.ndjson")}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--file") {
		t.Fatalf("stats --file missing = %v, want a --file error", err)
	}
}

func TestTailSnapshotMissingSource(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	var out, errOut bytes.Buffer
	err := runTailContext(context.Background(),
		[]string{"--dir", missing, "--follow=false", "-n", "0"}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--dir") {
		t.Fatalf("tail snapshot missing --dir = %v, want a --dir error", err)
	}
}

func TestBridgeReadSubcommandsRequireExistingDB(t *testing.T) {
	db := filepath.Join(t.TempDir(), "missing.db")
	for _, sub := range []string{"query", "stats", "info"} {
		t.Run(sub, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runBridge([]string{sub, "--db", db}, &out, &errOut)
			if err == nil || !strings.Contains(err.Error(), "does not exist") {
				t.Fatalf("bridge %s missing db = %v, want does-not-exist error", sub, err)
			}
		})
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("read-only bridge subcommand created %s (stat err=%v)", db, err)
	}
}
