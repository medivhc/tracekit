// Package testutil holds the small helpers shared by tracekit's test suites.
//
// Several packages need to locate the module root or build the real CLI, and
// keeping one implementation means a change to the layout (or the build
// environment) is made once instead of drifting across examples.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// RepoRoot walks up from the test's working directory until it finds go.mod
// and returns that absolute path. Tests in subpackages can therefore use the
// same helper regardless of how deep they live.
func RepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("tests must run inside the repository: no go.mod above %s", dir)
		}
		dir = parent
	}
}

// BuildCLI builds ./cmd/tracekit into a temporary directory and returns the
// binary path. Integration tests use it to exercise main, os.Exit and stream
// wiring instead of calling the run* helpers.
func BuildCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/tracekit")
	cmd.Dir = RepoRoot(t)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/tracekit: %v\n%s", err, out)
	}
	return bin
}
