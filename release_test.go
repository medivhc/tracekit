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
	canonical := strings.TrimSpace(readRepoFile(t, filepath.Join("sdk", "VERSION")))
	if canonical == "" {
		t.Fatal("sdk/VERSION is empty")
	}
	if tracekit.Version != canonical {
		t.Fatalf("tracekit.Version = %q, sdk/VERSION = %q; want equal",
			tracekit.Version, canonical)
	}
	if tracekitx.Version != canonical {
		t.Fatalf("tracekitx.Version = %q, sdk/VERSION = %q; want equal",
			tracekitx.Version, canonical)
	}

	t.Run("python", func(t *testing.T) {
		tracer := readRepoFile(t, "sdk/python/tracekit_embed/_tracer.py")
		assertVersionMatch(t, tracer, regexp.MustCompile(`(?m)^VERSION = "([^"]+)"$`),
			"VERSION")

		pyproject := readRepoFile(t, "sdk/python/pyproject.toml")
		assertVersionMatch(t, pyproject, regexp.MustCompile(`(?m)^version = "([^"]+)"$`),
			"[project].version")

		init := readRepoFile(t, "sdk/python/tracekit_embed/__init__.py")
		if !strings.Contains(init, "__version__ = VERSION") {
			t.Fatal("sdk/python/tracekit_embed/__init__.py must export __version__ = VERSION")
		}
	})

	t.Run("sdk docs", func(t *testing.T) {
		for _, name := range []string{
			"sdk/README.md",
			"sdk/python/README.md",
			"docs/t06-python-sdk.md",
		} {
			body := readRepoFile(t, name)
			if !strings.Contains(body, canonical) {
				t.Fatalf("%s does not mention canonical SDK version %q", name, canonical)
			}
		}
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
		body := readRepoFile(t, "docs/sdk-api-v0.3.md")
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

	t.Run("readme install", func(t *testing.T) {
		body := readRepoFile(t, "README.md")
		version := tracekit.Version
		for _, want := range []string{
			"releases/tag/v" + version,
			"SHA256SUMS",
			"replace medivhc/tracekit => github.com/medivhc/tracekit v" + version,
			`pip install "git+https://github.com/medivhc/tracekit@v` + version + `#subdirectory=sdk/python"`,
			"go install github.com/medivhc/tracekit/cmd/tracekit@v" + version,
			"Linux/macOS/Windows（amd64/arm64）",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("README install section missing %q", want)
			}
		}
	})

	t.Run("workflows", func(t *testing.T) {
		release := readRepoFile(t, filepath.Join(".github", "workflows", "release.yml"))
		for _, want := range []string{
			"tags:",
			"'v*'",
			"go run ./cmd/tracekit version",
			"go test -run '^TestReleaseMetadata$'",
			"go test -race -count=1 ./...",
			"unittest discover -s sdk/python/tests",
			"linux/amd64 linux/arm64",
			"darwin/amd64 darwin/arm64",
			"windows/amd64 windows/arm64",
			"SHA256SUMS",
			"--verify-tag",
			"--notes-file",
		} {
			if !strings.Contains(release, want) {
				t.Fatalf("release workflow missing %q", want)
			}
		}
		ci := readRepoFile(t, filepath.Join(".github", "workflows", "ci.yml"))
		for _, want := range []string{
			"unittest discover -s sdk/python/tests",
			"TRACEKIT_BIN",
			"go build -o /tmp/tracekit ./cmd/tracekit",
		} {
			if !strings.Contains(ci, want) {
				t.Fatalf("CI workflow missing %q", want)
			}
		}
	})

	t.Run("releasing assets", func(t *testing.T) {
		body := readRepoFile(t, filepath.Join("docs", "releasing.md"))
		if !strings.Contains(body, "6 个平台资产") {
			t.Fatal("docs/releasing.md must expect six release assets")
		}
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
