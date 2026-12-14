package tracekit_test

import (
	"os"
	"os/exec"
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
			// SDK guides and the mkdocs site entry must not lag a version bump.
			"docs/sdk/README.md",
			"docs/sdk/go.md",
			"docs/sdk/python.md",
			"docs/python-sdk/index.md",
			"docs/wt-adoption-kit-v2.md",
		} {
			body := readRepoFile(t, name)
			if !strings.Contains(body, canonical) {
				t.Fatalf("%s does not mention canonical SDK version %q", name, canonical)
			}
		}
	})

	t.Run("docsite homepage", func(t *testing.T) {
		body := readRepoFile(t, "docs/index.md")
		assertVersionMatch(t, body,
			regexp.MustCompile(`当前版本：\*\*v([0-9]+\.[0-9]+\.[0-9]+)\*\*`),
			"docsite version banner")
		releaseNote := "releases/v" + tracekit.Version + ".md"
		if !strings.Contains(body, "]("+releaseNote+")") {
			t.Fatalf("docs/index.md does not link the current release note %s", releaseNote)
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
		body := readRepoFile(t, sdkContractDoc(t, canonical))
		assertVersionMatch(t, body,
			regexp.MustCompile("当前 `Version = \"([^\"]+)\"`"),
			"contract version")
	})

	t.Run("api reference docs", func(t *testing.T) {
		minor := "v" + strings.Join(strings.Split(canonical, ".")[:2], ".")
		contract := filepath.ToSlash(sdkContractDoc(t, canonical))
		pages := []string{
			"docs/api-reference.md",
			"docs/api-reference/core.md",
			"docs/api-reference/go-sdk.md",
			"docs/api-reference/python.md",
			"docs/api-reference/cli.md",
		}
		minorRE := regexp.MustCompile(`v([0-9]+\.[0-9]+)\.x`)
		versionRE := regexp.MustCompile(`\b([0-9]+\.[0-9]+\.[0-9]+)\b`)
		for _, name := range pages {
			body := readRepoFile(t, name)
			if !strings.Contains(body, canonical) {
				t.Errorf("%s does not mention canonical version %q", name, canonical)
			}
			if !strings.Contains(body, minor+".x") {
				t.Errorf("%s does not state the current minor %s.x", name, minor)
			}
			for _, match := range minorRE.FindAllStringSubmatch(body, -1) {
				if "v"+match[1] != minor {
					t.Errorf("%s mentions stale minor v%s.x, want %s.x", name, match[1], minor)
				}
			}
			for _, match := range versionRE.FindAllStringSubmatch(body, -1) {
				if match[1] != canonical {
					t.Errorf("%s mentions stale version %q, want %q", name, match[1], canonical)
				}
			}
		}
		for _, name := range []string{"docs/api-reference.md", "docs/api-reference/go-sdk.md"} {
			if body := readRepoFile(t, name); !strings.Contains(body, "sdk-api-"+minor+".md") {
				t.Errorf("%s does not link the current contract %s", name, contract)
			}
		}
		if body := readRepoFile(t, "docs/index.md"); !strings.Contains(body, "](sdk-api-"+minor+".md)") {
			t.Errorf("docs/index.md does not link the current contract %s", contract)
		}
		releasing := readRepoFile(t, "docs/releasing.md")
		if !strings.Contains(releasing, "docs/sdk-api-vX.Y.md") {
			t.Error("docs/releasing.md must describe the per-minor contract path as docs/sdk-api-vX.Y.md")
		}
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
		if !strings.Contains(body, "verify-release.sh") {
			t.Fatal("docs/releasing.md must run scripts/verify-release.sh before a tag")
		}
	})
}

// TestReleasePackagingScript keeps scripts/verify-release.sh in sync with the
// tag workflow and runs its host-only path, so a broken packaging command is
// caught before the tag is pushed.
func TestReleasePackagingScript(t *testing.T) {
	root := repoRoot(t)
	script := filepath.Join(root, "scripts", "verify-release.sh")
	body := readRepoFile(t, "scripts/verify-release.sh")
	for _, want := range []string{
		"linux/amd64 linux/arm64",
		"darwin/amd64 darwin/arm64",
		"windows/amd64 windows/arm64",
		"CGO_ENABLED=0",
		"-trimpath",
		`-ldflags="-s -w"`,
		"SHA256SUMS",
		"sdk/VERSION",
		"./cmd/tracekit",
		"--tag-check",
		"scripts/verify-tag.sh",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scripts/verify-release.sh is missing %q", want)
		}
	}

	if runtime.GOOS == "windows" {
		t.Skip("verify-release.sh requires a Unix shell and sha256sum/shasum")
	}
	if testing.Short() {
		t.Skip("skipping packaging build in -short mode")
	}
	out := t.TempDir()
	cmd := exec.Command("bash", script, "--quick", "--out", out)
	cmd.Dir = root
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("verify-release.sh --quick: %v\n%s", err, combined)
	}
	version := strings.TrimSpace(readRepoFile(t, "sdk/VERSION"))
	host := filepath.Join(out, "tracekit_"+version+"_"+runtime.GOOS+"_"+runtime.GOARCH)
	if runtime.GOOS == "windows" {
		host += ".exe"
	}
	if info, err := os.Stat(host); err != nil || info.Size() == 0 {
		t.Fatalf("host artifact %s: %v", host, err)
	}
	if info, err := os.Stat(filepath.Join(out, "SHA256SUMS")); err != nil || info.Size() == 0 {
		t.Fatalf("SHA256SUMS: %v", err)
	}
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

// sdkContractDoc returns the per-minor Go SDK contract path for version, for
// example 0.4.0 -> docs/sdk-api-v0.4.md. Keeping the path derived from
// sdk/VERSION makes the metadata test survive the next minor bump.
func sdkContractDoc(t *testing.T, version string) string {
	t.Helper()
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		t.Fatalf("version %q does not have at least major.minor", version)
	}
	return filepath.Join("docs", "sdk-api-v"+parts[0]+"."+parts[1]+".md")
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
