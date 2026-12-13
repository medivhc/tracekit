package tracekit_test

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// markdownLinkRE matches inline markdown links and images. The repository uses
// only inline links (no reference-style definitions), so a small extractor is
// enough; fenced code blocks are skipped before matching.
var markdownLinkRE = regexp.MustCompile(`!?\[[^\]\n]*\]\(([^)\n]+)\)`)

// docLink is one local link found in a markdown file. external links are
// dropped during parsing, so every returned link is a repository path.
type docLink struct {
	line  int
	raw   string // target as written, before stripping anchors/titles
	path  string // cleaned absolute path (when err is empty)
	local bool
	err   string
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("tests must run from the repository root: %v", err)
	}
	return root
}

func markdownFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor":
				if path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk markdown files: %v", err)
	}
	sort.Strings(files)
	return files
}

// localLinkTarget parses a raw markdown link target and returns the repository
// path to check. external=true means the link should be ignored (http, mailto,
// in-page anchors, protocol-relative URLs).
func localLinkTarget(raw string) (target string, external bool) {
	target = strings.TrimSpace(raw)
	if target == "" {
		return "", true
	}
	if strings.HasPrefix(target, "<") {
		if end := strings.IndexByte(target, '>'); end > 0 {
			target = target[1:end]
		}
	} else if i := strings.IndexAny(target, " \t"); i >= 0 {
		// Drop an optional markdown title: (path "title").
		target = target[:i]
	}
	if target == "" || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "//") {
		return "", true
	}
	if u, err := url.Parse(target); err == nil && u.Scheme != "" {
		return "", true
	}
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if target == "" {
		return "", true
	}
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	return target, false
}

func resolveDocLink(root, source, target string) (string, error) {
	var resolved string
	if strings.HasPrefix(target, "/") {
		resolved = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(target, "/")))
	} else {
		resolved = filepath.Join(filepath.Dir(source), filepath.FromSlash(target))
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("link escapes repository")
	}
	return resolved, nil
}

func documentLinks(root, source string, body []byte) []docLink {
	var links []docLink
	inFence := false
	for i, line := range strings.Split(string(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range markdownLinkRE.FindAllStringSubmatch(line, -1) {
			raw := strings.TrimSpace(match[1])
			target, external := localLinkTarget(raw)
			if external {
				continue
			}
			link := docLink{line: i + 1, raw: raw, local: true}
			if resolved, err := resolveDocLink(root, source, target); err != nil {
				link.err = err.Error()
			} else {
				link.path = resolved
			}
			links = append(links, link)
		}
	}
	return links
}

// TestDocsLinkIntegrity keeps every relative markdown link inside the
// repository resolvable. It runs as part of `go test ./...`, so a moved or
// renamed document fails CI instead of silently shipping a dead link.
func TestDocsLinkIntegrity(t *testing.T) {
	root := repoRoot(t)
	var problems []string
	for _, file := range markdownFiles(t, root) {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, link := range documentLinks(root, file, body) {
			relSource, _ := filepath.Rel(root, file)
			if link.err != "" {
				problems = append(problems,
					fmt.Sprintf("%s:%d: %q: %s", relSource, link.line, link.raw, link.err))
				continue
			}
			if _, err := os.Stat(link.path); err != nil {
				relTarget, _ := filepath.Rel(root, link.path)
				problems = append(problems,
					fmt.Sprintf("%s:%d: %q: %s", relSource, link.line, link.raw, relTarget))
			}
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		t.Fatalf("broken documentation links (%d):\n%s",
			len(problems), strings.Join(problems, "\n"))
	}
}

// TestDocsIndexNavigation pins the four primary entry points, the section
// headings of the documentation index, and the link from the root README.
func TestDocsIndexNavigation(t *testing.T) {
	root := repoRoot(t)
	indexPath := filepath.Join(root, "docs", "index.md")
	body, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("docs/index.md is missing: %v", err)
	}
	text := string(body)

	entries := []struct {
		label  string
		target string
	}{
		{"README / 快速开始", "../README.md"},
		{"五项目接入总览", "adoption/README.md"},
		{"platoon 接入", "adoption/platoon.md"},
		{"tun-cake 接入", "adoption/tun-cake.md"},
		{"agent-runtime 接入", "adoption/agent-runtime.md"},
		{"fwdstack 接入", "adoption/fwdstack.md"},
		{"certwarden 接入", "adoption/certwarden.md"},
		{"T-12 接入演示", "t12-adoption.md"},
		{"SDK 总览", "../sdk/README.md"},
		{"SDK 接入 5 步", "sdk-quickstart.md"},
		{"Go SDK 契约", "sdk-api-v0.5.md"},
		{"Python SDK", "../sdk/python/README.md"},
		{"API 参考", "api-reference.md"},
		{"查询语法", "query-cli-guide.md"},
		{"查询示例索引", "query-examples.md"},
		{"性能基准", "benchmarks.md"},
		{"产品视角验收", "product-acceptance.md"},
	}
	for _, entry := range entries {
		if !strings.Contains(text, "]("+entry.target+")") {
			t.Errorf("docs/index.md does not link %s (%s)", entry.label, entry.target)
		}
	}

	for _, heading := range []string{
		"## 快速开始", "## 五项目接入", "## SDK", "## 查询语法", "## 性能基准",
	} {
		if !strings.Contains(text, heading) {
			t.Errorf("docs/index.md is missing heading %q", heading)
		}
	}

	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	if !strings.Contains(string(readme), "](docs/index.md)") {
		t.Error("README.md does not link docs/index.md")
	}
}

// TestDocsIndexCoversAllDocs makes the index a real sitemap: every document
// under docs/ (except the index itself) must be reachable from it by following
// local markdown links. Direct index entries are preferred, but transitive
// reachability keeps the test honest when a canonical page (for example the SDK
// contract) links a detailed companion document. Historical work-package notes
// still need a path from the index so they do not become undiscoverable.
func TestDocsIndexCoversAllDocs(t *testing.T) {
	root := repoRoot(t)
	indexPath := filepath.Join(root, "docs", "index.md")
	if _, err := os.Stat(indexPath); err != nil {
		t.Fatalf("docs/index.md is missing: %v", err)
	}
	docsDir := filepath.Join(root, "docs")

	reachable := make(map[string]bool)
	queue := []string{indexPath}
	for len(queue) > 0 {
		file := queue[0]
		queue = queue[1:]
		if reachable[file] {
			continue
		}
		reachable[file] = true
		body, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, link := range documentLinks(root, file, body) {
			if link.err != "" {
				continue
			}
			rel, err := filepath.Rel(docsDir, link.path)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue // links outside docs/ are not part of the sitemap graph
			}
			if !strings.EqualFold(filepath.Ext(link.path), ".md") || reachable[link.path] {
				continue
			}
			queue = append(queue, link.path)
		}
	}

	var missing []string
	for _, file := range markdownFiles(t, root) {
		rel, err := filepath.Rel(docsDir, file)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if rel == "index.md" || reachable[filepath.Clean(file)] {
			continue
		}
		missing = append(missing, filepath.ToSlash(filepath.Join("docs", rel)))
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("docs/index.md cannot reach %d documents:\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}

// TestDocsGoModuleInstall pins the install path that actually works. The
// module declares "medivhc/tracekit" while the repository lives at
// github.com/medivhc/tracekit, so `go get medivhc/tracekit` fails with
// "malformed module path: missing dot in first path element". Onboarding docs
// must pair require with a versioned replace instead.
func TestDocsGoModuleInstall(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range []string{
		"README.md",
		"docs/sdk-quickstart.md",
		"sdk/go/tracekitx/README.md",
	} {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(body)
		if strings.Contains(text, "go get medivhc/tracekit") {
			t.Errorf("%s recommends `go get medivhc/tracekit`, which fails; use require + replace", rel)
		}
		if !strings.Contains(text, "replace medivhc/tracekit") {
			t.Errorf("%s does not document `replace medivhc/tracekit` for external modules", rel)
		}
	}
}

// TestGitignoreCoversOnboardingArtifacts keeps the quickstart from dirtying
// the worktree: README and docs build to ./bin/tracekit and write ./traces or
// ./out, so all three must stay out of git.
func TestGitignoreCoversOnboardingArtifacts(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(repoRoot(t), ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	text := string(body)
	for _, want := range []string{"/bin/", "/traces/", "/traces-agg/", "/out/"} {
		if !strings.Contains(text, want) {
			t.Errorf(".gitignore does not ignore onboarding artifact %s", want)
		}
	}
}
