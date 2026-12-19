package tracekit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// wtCoverageMatrix is the machine-readable form of docs/wt-coverage-audit.md.
// The prose page explains the evidence; this file makes the ">= 3 categories"
// rule and the event-catalog gaps reviewable in CI instead of relying on a
// human to recount table rows.
type wtCoverageMatrix struct {
	Schema     int                       `json:"schema"`
	Generated  string                    `json:"generated_at"`
	Method     string                    `json:"method"`
	AuditDoc   string                    `json:"audit_doc"`
	Catalog    string                    `json:"catalog"`
	Categories map[string]string         `json:"categories"`
	Projects   []wtCoverageMatrixProject `json:"projects"`
}

type wtCoverageMatrixProject struct {
	Name              string              `json:"name"`
	Language          string              `json:"language"`
	Branch            string              `json:"branch"`
	Head              string              `json:"head"`
	OriginHead        string              `json:"origin_head"`
	MainHead          string              `json:"main_head"`
	ReachableFromMain bool                `json:"reachable_from_main"`
	Pin               string              `json:"pin"`
	Categories        map[string][]string `json:"categories"`
	Catalog           wtCoverageCatalog   `json:"catalog"`
	Test              string              `json:"test"`
	Gaps              []string            `json:"gaps"`
}

type wtCoverageCatalog struct {
	Expected  int      `json:"expected"`
	Missing   []string `json:"missing"`
	AuditOnly []string `json:"audit_only"`
	Note      string   `json:"note"`
}

type wtCoverageEventCatalog struct {
	Projects []struct {
		Name   string `json:"name"`
		Events []struct {
			Name string `json:"name"`
		} `json:"events"`
	} `json:"projects"`
}

var wtCoverageCommitRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// TestWTCoverageMatrix enforces the T-31 acceptance rule: every downstream
// wt-tracekit snapshot must evidence at least three of the A-E business event
// categories, and its recorded catalog gaps must match testdata/event-catalog.json.
func TestWTCoverageMatrix(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "testdata", "wt-coverage.json"))
	if err != nil {
		t.Fatalf("read coverage matrix: %v", err)
	}
	var matrix wtCoverageMatrix
	if err := json.Unmarshal(raw, &matrix); err != nil {
		t.Fatalf("parse coverage matrix: %v", err)
	}

	if matrix.Schema != 1 {
		t.Fatalf("coverage schema = %d, want 1", matrix.Schema)
	}
	if matrix.Generated == "" || matrix.Method == "" {
		t.Fatal("coverage matrix must set generated_at and method")
	}
	if matrix.AuditDoc != "docs/wt-coverage-audit.md" {
		t.Fatalf("audit_doc = %q", matrix.AuditDoc)
	}
	if matrix.Catalog != "testdata/event-catalog.json" {
		t.Fatalf("catalog = %q", matrix.Catalog)
	}

	wantCategories := []string{"A", "B", "C", "D", "E"}
	if len(matrix.Categories) != len(wantCategories) {
		t.Fatalf("categories = %v, want A-E", matrix.Categories)
	}
	for _, name := range wantCategories {
		if strings.TrimSpace(matrix.Categories[name]) == "" {
			t.Errorf("category %s has no description", name)
		}
	}

	rawCatalog, err := os.ReadFile(filepath.Join(root, matrix.Catalog))
	if err != nil {
		t.Fatalf("read event catalog: %v", err)
	}
	var catalog wtCoverageEventCatalog
	if err := json.Unmarshal(rawCatalog, &catalog); err != nil {
		t.Fatalf("parse event catalog: %v", err)
	}
	catalogEvents := make(map[string]map[string]bool, len(catalog.Projects))
	for _, project := range catalog.Projects {
		events := make(map[string]bool, len(project.Events))
		for _, event := range project.Events {
			events[event.Name] = true
		}
		catalogEvents[project.Name] = events
	}

	doc := readRepoFile(t, matrix.AuditDoc)
	if !strings.Contains(doc, "testdata/wt-coverage.json") {
		t.Errorf("%s does not mention testdata/wt-coverage.json", matrix.AuditDoc)
	}
	nav := readRepoFile(t, "mkdocs.yml")
	if !strings.Contains(nav, "wt-coverage-audit.md") {
		t.Error("mkdocs.yml nav does not include wt-coverage-audit.md")
	}
	index := readRepoFile(t, "docs/index.md")
	if !strings.Contains(index, "wt-coverage-audit.md") {
		t.Error("docs/index.md does not link to wt-coverage-audit.md")
	}

	wantProjects := map[string]bool{
		"platoon": false, "tun-cake": false, "agent-runtime": false,
		"fwdstack": false, "certwarden": false,
	}
	if len(matrix.Projects) != len(wantProjects) {
		t.Fatalf("matrix has %d projects, want %d", len(matrix.Projects), len(wantProjects))
	}

	for _, project := range matrix.Projects {
		project := project
		t.Run(project.Name, func(t *testing.T) {
			if _, ok := wantProjects[project.Name]; !ok {
				t.Fatalf("unexpected project %q", project.Name)
			}
			if wantProjects[project.Name] {
				t.Fatalf("duplicate project %q", project.Name)
			}
			wantProjects[project.Name] = true

			if project.Language != "go" && project.Language != "python" {
				t.Errorf("language = %q, want go or python", project.Language)
			}
			if project.Branch == "" || project.Pin == "" || project.Test == "" {
				t.Error("branch, pin and test must be set")
			}
			if project.Branch != "origin/main" {
				t.Errorf("branch = %q, want origin/main snapshot (T-46)", project.Branch)
			}
			if project.Head != project.MainHead {
				t.Errorf("head = %q, main_head = %q; origin/main snapshot must match", project.Head, project.MainHead)
			}
			if project.OriginHead != project.Head {
				t.Errorf("origin_head = %q, head = %q; origin/main snapshot must match", project.OriginHead, project.Head)
			}
			if !project.ReachableFromMain {
				t.Error("reachable_from_main = false for an origin/main snapshot")
			}
			if !wtCoverageCommitRE.MatchString(project.Head) {
				t.Errorf("head = %q, want a 7-40 char lower-case commit", project.Head)
			}
			if !wtCoverageCommitRE.MatchString(project.MainHead) {
				t.Errorf("main_head = %q, want a 7-40 char lower-case commit", project.MainHead)
			}
			if project.OriginHead != "" && !wtCoverageCommitRE.MatchString(project.OriginHead) {
				t.Errorf("origin_head = %q, want a commit", project.OriginHead)
			}

			covered := 0
			union := make(map[string]bool)
			for _, category := range wantCategories {
				events, ok := project.Categories[category]
				if !ok {
					continue
				}
				if len(events) == 0 {
					t.Errorf("category %s is present but empty", category)
					continue
				}
				covered++
				seen := make(map[string]bool, len(events))
				for _, event := range events {
					if !wtEventNameRE.MatchString(event) {
						t.Errorf("category %s event %q is not a lower-case category.action name", category, event)
					}
					if seen[event] {
						t.Errorf("category %s repeats event %q", category, event)
					}
					seen[event] = true
					union[event] = true
				}
			}
			for category := range project.Categories {
				known := false
				for _, want := range wantCategories {
					if category == want {
						known = true
						break
					}
				}
				if !known {
					t.Errorf("unknown category %q (want A-E)", category)
				}
			}
			if covered < 3 {
				t.Errorf("covered %d categories, want at least 3", covered)
			}

			want, ok := catalogEvents[project.Name]
			if !ok {
				t.Fatalf("project %q is missing from the event catalog", project.Name)
			}
			if project.Catalog.Expected != len(want) {
				t.Errorf("catalog.expected = %d, catalog has %d events", project.Catalog.Expected, len(want))
			}
			missing := make([]string, 0)
			for event := range want {
				if !union[event] {
					missing = append(missing, event)
				}
			}
			sort.Strings(missing)
			recorded := append([]string(nil), project.Catalog.Missing...)
			sort.Strings(recorded)
			if strings.Join(missing, ",") != strings.Join(recorded, ",") {
				t.Errorf("catalog gaps = %v, computed %v", recorded, missing)
			}
			for _, event := range project.Catalog.AuditOnly {
				if !want[event] {
					t.Errorf("audit_only event %q is not in the catalog", event)
				}
			}
			if len(project.Catalog.AuditOnly) > 0 && project.Catalog.Note == "" {
				t.Error("audit_only events need a catalog.note explaining why the literal is not a trace event")
			}

			for _, field := range []string{project.Name, project.Branch, project.Head, project.MainHead} {
				if !strings.Contains(doc, field) {
					t.Errorf("%s does not mention %q", matrix.AuditDoc, field)
				}
			}
			if project.OriginHead != "" && !strings.Contains(doc, project.OriginHead) {
				t.Errorf("%s does not mention origin head %q", matrix.AuditDoc, project.OriginHead)
			}
		})
	}
	for name, seen := range wantProjects {
		if !seen {
			t.Errorf("matrix is missing project %q", name)
		}
	}
}
