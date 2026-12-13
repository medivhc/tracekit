package tracekit_test

import (
	"regexp"
	"strings"
	"testing"
)

// TestV04ReleaseArtifacts is the release gate for the v0.4 iteration. It keeps
// the version sources, CHANGELOG, README badge and install snippets in sync,
// and it spells out what has to exist once sdk/VERSION moves to 0.4.x. The
// pre-release state is also checked: the Unreleased section must record the
// v0.4 work and the roadmap must still name v0.4.0.
func TestV04ReleaseArtifacts(t *testing.T) {
	canonical := strings.TrimSpace(readRepoFile(t, "sdk/VERSION"))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(canonical) {
		t.Fatalf("sdk/VERSION = %q, want X.Y.Z", canonical)
	}

	t.Run("version sources", func(t *testing.T) {
		cases := []struct {
			name string
			re   *regexp.Regexp
		}{
			{"version.go", regexp.MustCompile(`const Version = "([^"]+)"`)},
			{"sdk/python/tracekit_embed/_tracer.py", regexp.MustCompile(`(?m)^VERSION = "([^"]+)"$`)},
			{"sdk/python/pyproject.toml", regexp.MustCompile(`(?m)^version = "([^"]+)"$`)},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				body := readRepoFile(t, tc.name)
				match := tc.re.FindStringSubmatch(body)
				if match == nil {
					t.Fatalf("%s: no version found", tc.name)
				}
				if match[1] != canonical {
					t.Fatalf("%s version = %q, want %q", tc.name, match[1], canonical)
				}
			})
		}
	})

	t.Run("changelog", func(t *testing.T) {
		body := readRepoFile(t, "CHANGELOG.md")
		heading := regexp.MustCompile(`(?m)^## \[([^\]]+)\](?: - (\d{4}-\d{2}-\d{2}))?\s*$`)
		matches := heading.FindAllStringSubmatchIndex(body, -1)
		if len(matches) == 0 {
			t.Fatal("CHANGELOG.md has no version headings")
		}
		unreleasedAt, firstReleaseAt := -1, -1
		for _, match := range matches {
			name := body[match[2]:match[3]]
			if name == "Unreleased" {
				unreleasedAt = match[0]
				continue
			}
			if firstReleaseAt == -1 {
				firstReleaseAt = match[0]
			}
		}
		if firstReleaseAt == -1 {
			t.Fatal("CHANGELOG.md has no dated release heading")
		}
		if unreleasedAt >= 0 {
			if unreleasedAt > firstReleaseAt {
				t.Fatal("CHANGELOG.md Unreleased section must precede the latest release")
			}
			section := body[unreleasedAt:firstReleaseAt]
			if !strings.Contains(section, "\n- ") {
				t.Fatal("CHANGELOG.md Unreleased section has no bullets")
			}
			if !strings.Contains(section, "v0.4") && !strings.Contains(section, "T-19") &&
				!strings.Contains(section, "T-20") {
				t.Error("CHANGELOG.md Unreleased section does not record the v0.4 work")
			}
		} else if !strings.Contains(body, "## ["+canonical+"]") {
			t.Fatalf("CHANGELOG.md has neither Unreleased nor a %s section", canonical)
		}
	})

	t.Run("readme badge", func(t *testing.T) {
		body := readRepoFile(t, "README.md")
		badge := regexp.MustCompile(
			`\[!\[version\]\(https://img\.shields\.io/badge/version-([0-9]+\.[0-9]+\.[0-9]+)-[A-Za-z]+\.svg\)\]` +
				`\(https://github\.com/medivhc/tracekit/releases/tag/v([0-9]+\.[0-9]+\.[0-9]+)\)`)
		match := badge.FindStringSubmatch(body)
		if match == nil {
			t.Fatal("README.md has no version badge linking to a release tag")
		}
		if match[1] != canonical || match[2] != canonical {
			t.Fatalf("README badge versions = %q/%q, want %q", match[1], match[2], canonical)
		}
	})

	t.Run("readme install snippets", func(t *testing.T) {
		body := readRepoFile(t, "README.md")
		patterns := []struct {
			name string
			re   *regexp.Regexp
		}{
			{"release tag", regexp.MustCompile(`releases/tag/v([0-9]+\.[0-9]+\.[0-9]+)`)},
			{"go require", regexp.MustCompile(`require medivhc/tracekit v([0-9]+\.[0-9]+\.[0-9]+)`)},
			{"go replace", regexp.MustCompile(`replace medivhc/tracekit => github\.com/medivhc/tracekit v([0-9]+\.[0-9]+\.[0-9]+)`)},
			{"python pip", regexp.MustCompile(`pip install "git\+https://github\.com/medivhc/tracekit@v([0-9]+\.[0-9]+\.[0-9]+)#subdirectory=sdk/python"`)},
			{"go install", regexp.MustCompile(`go install github\.com/medivhc/tracekit/cmd/tracekit@v([0-9]+\.[0-9]+\.[0-9]+)`)},
		}
		for _, tc := range patterns {
			t.Run(tc.name, func(t *testing.T) {
				found := tc.re.FindAllStringSubmatch(body, -1)
				if len(found) == 0 {
					t.Fatalf("README.md has no %s snippet", tc.name)
				}
				for _, match := range found {
					if match[1] != canonical {
						t.Errorf("%s version = %q, want %q", tc.name, match[1], canonical)
					}
				}
			})
		}
	})

	t.Run("v0.4 readiness", func(t *testing.T) {
		roadmap := readRepoFile(t, "docs/v04-roadmap.md")
		if !strings.Contains(roadmap, "v0.4.0") {
			t.Fatal("docs/v04-roadmap.md does not name v0.4.0")
		}
		if strings.HasPrefix(canonical, "0.4.") {
			// Once the version moves, a release without these artifacts is a
			// broken release even if the version files agree.
			note := readRepoFile(t, "docs/releases/v0.4.0.md")
			if !strings.Contains(note, "v0.4.0") {
				t.Fatal("docs/releases/v0.4.0.md does not mention v0.4.0")
			}
			readRepoFile(t, "docs/sdk-api-v0.4.md")
			if !regexp.MustCompile(`(?m)^## \[0\.4\.0\] - \d{4}-\d{2}-\d{2}\s*$`).
				MatchString(readRepoFile(t, "CHANGELOG.md")) {
				t.Fatal("CHANGELOG.md has no dated v0.4.0 section")
			}
			// The note must keep pointing at the v0.4 additions that landed
			// after the initial T-22 draft: catalog, budget validator, query
			// recipes and the packaging check.
			for _, want := range []string{
				"event-catalog", "FieldBudget", "query-examples", "verify-release.sh",
			} {
				if !strings.Contains(note, want) {
					t.Errorf("docs/releases/v0.4.0.md does not mention %q", want)
				}
			}
			for _, name := range []string{
				"testdata/event-catalog.json",
				"docs/event-catalog.md",
				"docs/query-examples.md",
				"scripts/verify-release.sh",
			} {
				readRepoFile(t, name)
			}
		}
	})
}
