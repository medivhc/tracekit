package tracekit_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMkdocsSiteConfig keeps the published documentation site buildable
// without requiring mkdocs in the normal Go test environment: it checks the
// config shape, every nav target, and the pages the Python SDK site promises.
func TestMkdocsSiteConfig(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "mkdocs.yml"))
	if err != nil {
		t.Fatalf("read mkdocs.yml: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"site_name:",
		"docs_dir: docs",
		"strict: true",
		"theme:",
		"name: material",
		"nav:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("mkdocs.yml is missing %q", want)
		}
	}

	docsDir := filepath.Join(root, "docs")
	navRE := regexp.MustCompile(`(?m)^\s+-\s+[^:\n]+:\s+(\S+\.md)\s*$`)
	targets := navRE.FindAllStringSubmatch(text, -1)
	if len(targets) < 20 {
		t.Fatalf("mkdocs.yml nav has only %d page targets, want at least 20", len(targets))
	}
	seen := make(map[string]bool)
	for _, match := range targets {
		target := match[1]
		seen[target] = true
		if _, err := os.Stat(filepath.Join(docsDir, filepath.FromSlash(target))); err != nil {
			t.Errorf("mkdocs.yml nav target %q does not exist under docs/", target)
		}
	}
	for _, required := range []string{
		"python-sdk/index.md",
		"sdk/python.md",
		"wt-adoption-kit-v2.md",
		"benchmarks.md",
	} {
		if !seen[required] {
			t.Errorf("mkdocs.yml nav does not include required page %q", required)
		}
	}

	// The site is the published form of docs/: every markdown page must be in
	// the nav, otherwise it only exists as an orphan that search may never
	// surface. Keep this in sync with TestDocsIndexCoversAllDocs, which checks
	// reachability from docs/index.md rather than the nav.
	var missing []string
	err = filepath.Walk(docsDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(docsDir, path)
		if relErr != nil {
			return relErr
		}
		target := filepath.ToSlash(rel)
		if !seen[target] {
			missing = append(missing, target)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk docs dir: %v", err)
	}
	if len(missing) > 0 {
		t.Errorf("mkdocs.yml nav is missing %d docs pages: %s",
			len(missing), strings.Join(missing, ", "))
	}

	requirements, err := os.ReadFile(filepath.Join(root, "requirements-docs.txt"))
	if err != nil {
		t.Fatalf("read requirements-docs.txt: %v", err)
	}
	if !strings.Contains(string(requirements), "mkdocs-material") {
		t.Error("requirements-docs.txt must pin mkdocs-material")
	}

	workflow, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "docs.yml"))
	if err != nil {
		t.Fatalf("read docs workflow: %v", err)
	}
	for _, want := range []string{
		"./scripts/verify-docsite.sh",
		"upload-pages-artifact",
		"deploy-pages",
		"requirements-docs.txt",
		"test_docsite_budget.py",
	} {
		if !strings.Contains(string(workflow), want) {
			t.Errorf("docs workflow is missing %q", want)
		}
	}

	script, err := os.ReadFile(filepath.Join(root, "scripts", "verify-docsite.sh"))
	if err != nil {
		t.Fatalf("read scripts/verify-docsite.sh: %v", err)
	}
	for _, want := range []string{
		"docsite_budget.py", "site/index.html",
		"DOCSITE_MAX_SECONDS", "DOCSITE_MAX_PAGE_MB",
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("verify-docsite.sh is missing %q", want)
		}
	}

	budgetScript, err := os.ReadFile(filepath.Join(root, "scripts", "docsite_budget.py"))
	if err != nil {
		t.Fatalf("read scripts/docsite_budget.py: %v", err)
	}
	for _, want := range []string{
		`"mkdocs"`, `"build"`, `"--strict"`, `"--clean"`, "measure_site", "check_budget",
	} {
		if !strings.Contains(string(budgetScript), want) {
			t.Errorf("docsite_budget.py is missing %q", want)
		}
	}
}
