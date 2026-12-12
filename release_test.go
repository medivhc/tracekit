package tracekit_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

// TestReleaseMetadata guards the files a release has to keep in sync. It is
// intentionally dependency-free and runs as part of `go test ./...`, so a
// version bump that forgets the Python SDK, changelog or release notes fails
// before a tag is pushed.
func TestReleaseMetadata(t *testing.T) {
	if tracekit.Version != tracekitx.Version {
		t.Fatalf("tracekit.Version = %q, tracekitx.Version = %q; want equal",
			tracekit.Version, tracekitx.Version)
	}

	t.Run("python", func(t *testing.T) {
		tracer := readRepoFile(t, "sdk/python/tracekit_embed/_tracer.py")
		assertVersionMatch(t, tracer, regexp.MustCompile(`(?m)^VERSION = "([^"]+)"$`),
			"VERSION")

		pyproject := readRepoFile(t, "sdk/python/pyproject.toml")
		assertVersionMatch(t, pyproject, regexp.MustCompile(`(?m)^version = "([^"]+)"$`),
			"[project].version")
	})

	t.Run("changelog", func(t *testing.T) {
		body := readRepoFile(t, "CHANGELOG.md")
		heading := regexp.MustCompile(`(?m)^## \[([0-9]+\.[0-9]+\.[0-9]+)\] - (\d{4}-\d{2}-\d{2})\s*$`)
		match := heading.FindStringSubmatch(body)
		if match == nil {
			t.Fatal("CHANGELOG.md has no dated release heading")
		}
		if match[1] != tracekit.Version {
			t.Fatalf("latest changelog release = %q, want %q", match[1], tracekit.Version)
		}
		if _, err := time.Parse("2006-01-02", match[2]); err != nil {
			t.Fatalf("changelog date %q: %v", match[2], err)
		}
	})

	t.Run("readme", func(t *testing.T) {
		body := readRepoFile(t, "README.md")
		assertVersionMatch(t, body,
			regexp.MustCompile(`当前版本：\*\*v([0-9]+\.[0-9]+\.[0-9]+)\*\*`),
			"current version banner")
	})

	t.Run("sdk api contract", func(t *testing.T) {
		body := readRepoFile(t, "docs/sdk-api-v0.2.md")
		assertVersionMatch(t, body,
			regexp.MustCompile("当前 `Version = \"([^\"]+)\"`"),
			"contract version")
	})

	t.Run("release notes", func(t *testing.T) {
		name := filepath.Join("docs", "releases", "v"+tracekit.Version+".md")
		body := readRepoFile(t, name)
		if !strings.Contains(body, "v"+tracekit.Version) {
			t.Fatalf("%s does not mention v%s", name, tracekit.Version)
		}
		readRepoFile(t, filepath.Join("docs", "releasing.md"))
	})
}

func assertVersionMatch(t *testing.T, body string, re *regexp.Regexp, what string) {
	t.Helper()
	match := re.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("%s: no version found", what)
	}
	if match[1] != tracekit.Version {
		t.Fatalf("%s = %q, want %q", what, match[1], tracekit.Version)
	}
}

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(file), name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
