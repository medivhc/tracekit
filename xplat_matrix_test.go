package tracekit_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestThreePlatformCIMatrix guards the Linux/macOS/Windows SDK and CLI matrix.
// A regression that drops macOS from the native job, or runs Python/CLI only on
// Ubuntu, should fail here before it silently narrows platform coverage.
func TestThreePlatformCIMatrix(t *testing.T) {
	ci := readRepoFile(t, filepath.Join(".github", "workflows", "ci.yml"))
	for _, want := range []string{
		"platform: linux",
		"platform: macos",
		"platform: windows",
		"os: ubuntu-latest",
		"os: macos-latest",
		"os: windows-latest",
		"./scripts/windows-smoke.ps1 -SkipBench",
		"if: runner.os == 'macOS'",
		"./scripts/macos-smoke.sh --skip-bench",
	} {
		if !strings.Contains(ci, want) {
			t.Fatalf("ci.yml is missing %q", want)
		}
	}

	start := strings.Index(ci, "\n  python-sdk:")
	if start < 0 {
		t.Fatal("ci.yml has no python-sdk job")
	}
	job := ci[start:]
	if end := strings.Index(job, "\n  wt-audit:"); end >= 0 {
		job = job[:end]
	}
	for _, want := range []string{
		"name: python-sdk (${{ matrix.platform }})",
		"platform: linux",
		"platform: macos",
		"platform: windows",
		"os: ubuntu-latest",
		"os: macos-latest",
		"os: windows-latest",
		`go build -o "$bin" ./cmd/tracekit`,
		"TRACEKIT_BIN",
		"unittest discover -s sdk/python/tests",
		"./scripts/verify-python-sdk.sh",
		"./scripts/verify-quickstart.sh",
	} {
		if !strings.Contains(job, want) {
			t.Fatalf("python-sdk job is missing %q", want)
		}
	}
}

// TestPlatformDocsAndSmokes keeps the platform documentation, smoke scripts
// and macOS path test in sync with the CI matrix above.
func TestPlatformDocsAndSmokes(t *testing.T) {
	platforms := readRepoFile(t, "docs/PLATFORMS.md")
	for _, want := range []string{
		"Linux / macOS / Windows / Android",
		"native (macos)",
		"python-sdk (macos)",
		"TestPersistDarwinPlatformPaths",
		"ru_maxrss",
		"scripts/macos-smoke.sh",
		"scripts/verify-python-sdk.sh",
	} {
		if !strings.Contains(platforms, want) {
			t.Errorf("docs/PLATFORMS.md is missing %q", want)
		}
	}
	readme := readRepoFile(t, "README.md")
	for _, want := range []string{
		"平台支持（Linux / macOS / Windows / Android）",
		"scripts/macos-smoke.sh",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md is missing %q", want)
		}
	}
	readRepoFile(t, "platform_paths_darwin_test.go")

	smoke := readRepoFile(t, filepath.Join("scripts", "macos-smoke.sh"))
	for _, want := range []string{
		"--skip-bench",
		"sdk-minimal",
		"fleet-integration",
		"BenchmarkEmit",
		"query --dir",
		"stats --dir",
	} {
		if !strings.Contains(smoke, want) {
			t.Errorf("scripts/macos-smoke.sh is missing %q", want)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(repoRoot(t), "scripts", "macos-smoke.sh"))
		if err != nil {
			t.Fatalf("stat macos-smoke.sh: %v", err)
		}
		if info.Mode()&0o111 == 0 {
			t.Error("scripts/macos-smoke.sh is not executable")
		}
	}
}

// TestPythonVerifiersHandleWindowsCLI guards the .exe/native-path handling that
// lets the three-platform python-sdk CI matrix invoke the same scripts on
// Windows Git Bash as on Linux and macOS.
func TestPythonVerifiersHandleWindowsCLI(t *testing.T) {
	for _, name := range []string{
		"scripts/verify-python-sdk.sh",
		"scripts/verify-quickstart.sh",
	} {
		body := readRepoFile(t, name)
		for _, want := range []string{
			`EXE=".exe"`,
			"cygpath -m",
			"env GOOS",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s is missing %q", name, want)
			}
		}
	}
}
