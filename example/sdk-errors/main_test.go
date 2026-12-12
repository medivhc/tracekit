package main

import (
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func TestRunDemonstratesErrorContract(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := run(&out, dir); err != nil {
		t.Fatalf("run: %v", err)
	}
	text := out.String()
	for _, want := range []string{
		"config:",
		"closed:",
		"query:",
		"read-back:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output %q missing %q", text, want)
		}
	}

	rt, err := tracekitx.New("sdk-errors-test", dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	evs, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	counts := map[string]int{}
	for _, ev := range evs {
		counts[ev.Name]++
	}
	if counts["errors.demo.start"] != 1 {
		t.Fatalf("errors.demo.start count = %d, want 1 (all=%v)", counts["errors.demo.start"], counts)
	}
}

func TestRunMissingFileKeepsSentinel(t *testing.T) {
	// Guardrail for the doc claim: the example's own check must stay honest if
	// the SDK changes. A missing query source is both fs.ErrNotExist and has
	// the tracekitx prefix.
	rt, err := tracekitx.New("sdk-errors-test", t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	_, err = rt.Query(tracekitx.QueryFilter{Files: []string{filepath.Join(t.TempDir(), "missing.ndjson")}})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Query error = %v, want fs.ErrNotExist", err)
	}
	if !strings.HasPrefix(err.Error(), "tracekitx: query:") {
		t.Fatalf("Query error = %q, want tracekitx: query prefix", err)
	}
}
