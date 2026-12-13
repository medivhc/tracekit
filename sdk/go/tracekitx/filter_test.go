package tracekitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestCheckFilterDirRejectsSegmentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.ndjson")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := checkFilterDir("export", tracekit.QueryFilter{Dir: path})
	if err == nil {
		t.Fatal("checkFilterDir accepted a file as Dir")
	}
	for _, want := range []string{"tracekitx: export:", "is a file", "use Files"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q, want substring %q", err, want)
		}
	}
	if err := checkFilterDir("export", tracekit.QueryFilter{Dir: t.TempDir()}); err != nil {
		t.Fatalf("checkFilterDir rejected a directory: %v", err)
	}
	if err := checkFilterDir("export", tracekit.QueryFilter{}); err != nil {
		t.Fatalf("checkFilterDir rejected an empty filter: %v", err)
	}
}

func TestWithDefaultDir(t *testing.T) {
	dir := t.TempDir()
	rt := &Runtime{dir: dir}
	if got := rt.withDefaultDir(tracekit.QueryFilter{}); got.Dir != dir {
		t.Fatalf("empty filter Dir = %q, want %q", got.Dir, dir)
	}
	if got := rt.withDefaultDir(tracekit.QueryFilter{Dir: "explicit"}); got.Dir != "explicit" {
		t.Fatalf("explicit Dir = %q, want explicit", got.Dir)
	}
	files := tracekit.QueryFilter{Files: []string{"a.ndjson"}}
	if got := rt.withDefaultDir(files); got.Dir != "" || len(got.Files) != 1 {
		t.Fatalf("file filter = %+v, want Files only", got)
	}
	var nilRT *Runtime
	if got := nilRT.withDefaultDir(tracekit.QueryFilter{}); got.Dir != "" {
		t.Fatalf("nil runtime Dir = %q, want empty", got.Dir)
	}
}
