package tracekit

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// eventCatalog is the machine-readable acceptance vocabulary documented in
// docs/event-catalog.md. The catalog deliberately mirrors the events asserted
// by the five-project tracing contract tests (testdata/wt-acceptance-v04.json)
// so downstream CI has one baseline to compare emitted names against.
type eventCatalog struct {
	Schema             int                   `json:"schema"`
	EventSchema        int                   `json:"event_schema"`
	Generated          string                `json:"generated_at"`
	Doc                string                `json:"doc"`
	AcceptanceSnapshot string                `json:"acceptance_snapshot"`
	Baseline           string                `json:"baseline"`
	Limits             eventCatalogLimits    `json:"limits"`
	Projects           []eventCatalogProject `json:"projects"`
}

type eventCatalogLimits struct {
	EventNameBytes int            `json:"event_name_bytes"`
	KVBytes        int            `json:"kv_bytes"`
	Levels         []string       `json:"levels"`
	ClipBytes      map[string]int `json:"clip_bytes"`
}

type eventCatalogProject struct {
	Name     string             `json:"name"`
	Language string             `json:"language"`
	Pin      string             `json:"pin"`
	Doc      string             `json:"doc"`
	Events   []eventCatalogItem `json:"events"`
}

type eventCatalogItem struct {
	Name   string   `json:"name"`
	Levels []string `json:"levels"`
	KV     []string `json:"kv"`
	Source string   `json:"source"`
}

var (
	eventCatalogNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	eventCatalogKeyRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	eventCatalogDateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// TestEventCatalog keeps testdata/event-catalog.json aligned with the runtime
// field budget, the v0.4 acceptance snapshot and the human-facing page. The
// catalog is a template, not a second source of truth: any drift between it,
// ring.go and the acceptance evidence is a test failure.
func TestEventCatalog(t *testing.T) {
	raw, err := os.ReadFile("testdata/event-catalog.json")
	if err != nil {
		t.Fatalf("read event catalog: %v", err)
	}
	var catalog eventCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("parse event catalog: %v", err)
	}

	if catalog.Schema != 1 {
		t.Fatalf("catalog schema = %d, want 1", catalog.Schema)
	}
	if catalog.EventSchema != 1 {
		t.Fatalf("catalog event_schema = %d, want 1", catalog.EventSchema)
	}
	if !eventCatalogDateRE.MatchString(catalog.Generated) {
		t.Errorf("generated_at = %q, want YYYY-MM-DD", catalog.Generated)
	}
	if catalog.Doc != "docs/event-catalog.md" {
		t.Errorf("doc = %q, want docs/event-catalog.md", catalog.Doc)
	}
	if catalog.AcceptanceSnapshot != "testdata/wt-acceptance-v04.json" {
		t.Errorf("acceptance_snapshot = %q", catalog.AcceptanceSnapshot)
	}
	if strings.TrimSpace(catalog.Baseline) == "" {
		t.Error("baseline must describe the catalog scope")
	}

	t.Run("budget matches ring", func(t *testing.T) {
		if catalog.Limits.EventNameBytes != maxNameBytes {
			t.Errorf("event_name_bytes = %d, ring maxNameBytes = %d",
				catalog.Limits.EventNameBytes, maxNameBytes)
		}
		if catalog.Limits.KVBytes != maxKVBytes {
			t.Errorf("kv_bytes = %d, ring maxKVBytes = %d",
				catalog.Limits.KVBytes, maxKVBytes)
		}
		gotLevels := make(map[string]bool, len(catalog.Limits.Levels))
		for _, level := range catalog.Limits.Levels {
			gotLevels[level] = true
		}
		if len(gotLevels) != len(levelNames) {
			t.Fatalf("catalog levels = %v, want all of %v", catalog.Limits.Levels, levelNames)
		}
		for _, level := range levelNames {
			if !gotLevels[level] {
				t.Errorf("catalog is missing level %q", level)
			}
		}
		for _, key := range []string{"error", "http_path", "http_remote", "http_panic"} {
			if catalog.Limits.ClipBytes[key] <= 0 {
				t.Errorf("clip_bytes[%q] = %d, want > 0", key, catalog.Limits.ClipBytes[key])
			}
		}
	})

	snapshot := readEventCatalogSnapshot(t)
	if len(catalog.Projects) != len(snapshot) {
		t.Fatalf("catalog has %d projects, acceptance snapshot has %d",
			len(catalog.Projects), len(snapshot))
	}

	seenProjects := make(map[string]bool, len(catalog.Projects))
	for _, project := range catalog.Projects {
		project := project
		t.Run(project.Name, func(t *testing.T) {
			if seenProjects[project.Name] {
				t.Fatalf("duplicate project %q", project.Name)
			}
			seenProjects[project.Name] = true

			want, ok := snapshot[project.Name]
			if !ok {
				t.Fatalf("project %q is not in the acceptance snapshot", project.Name)
			}
			if project.Language != want.language {
				t.Errorf("language = %q, snapshot = %q", project.Language, want.language)
			}
			if project.Pin != want.pin {
				t.Errorf("pin = %q, snapshot = %q", project.Pin, want.pin)
			}
			if _, err := os.Stat(project.Doc); err != nil {
				t.Errorf("project doc %q: %v", project.Doc, err)
			}

			gotEvents := make(map[string]bool, len(project.Events))
			for _, event := range project.Events {
				if gotEvents[event.Name] {
					t.Errorf("duplicate event %q", event.Name)
				}
				gotEvents[event.Name] = true
				if !eventCatalogNameRE.MatchString(event.Name) {
					t.Errorf("event %q is not a lower-case category.action name", event.Name)
				}
				if len(event.Name) > maxNameBytes {
					t.Errorf("event %q is %d bytes, over the %d-byte budget",
						event.Name, len(event.Name), maxNameBytes)
				}
				if len(event.Levels) == 0 {
					t.Errorf("event %q has no levels", event.Name)
				}
				for _, level := range event.Levels {
					if _, ok := ParseLevel(level); !ok {
						t.Errorf("event %q has unknown level %q", event.Name, level)
					}
				}
				seenKV := make(map[string]bool, len(event.KV))
				for _, key := range event.KV {
					if !eventCatalogKeyRE.MatchString(key) {
						t.Errorf("event %q kv key %q is not lower_snake_case", event.Name, key)
					}
					if seenKV[key] {
						t.Errorf("event %q has duplicate kv key %q", event.Name, key)
					}
					seenKV[key] = true
				}
				if event.Source == "" {
					t.Errorf("event %q has no source", event.Name)
				} else if _, err := os.Stat(event.Source); err != nil {
					t.Errorf("event %q source %q: %v", event.Name, event.Source, err)
				}
			}

			for _, name := range want.events {
				if !gotEvents[name] {
					t.Errorf("acceptance event %q is missing from the catalog", name)
				}
			}
			if len(gotEvents) != len(want.events) {
				t.Errorf("catalog has %d events, acceptance snapshot has %d",
					len(gotEvents), len(want.events))
			}
		})
	}
	for name := range snapshot {
		if !seenProjects[name] {
			t.Errorf("acceptance project %q is missing from the catalog", name)
		}
	}

	t.Run("docs", func(t *testing.T) {
		page, err := os.ReadFile("docs/event-catalog.md")
		if err != nil {
			t.Fatalf("read docs/event-catalog.md: %v", err)
		}
		body := string(page)
		for _, want := range []string{
			"testdata/event-catalog.json",
			"testdata/wt-acceptance-v04.json",
			"48", "256", "trunc_kv", "trunc_name",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("docs/event-catalog.md does not mention %q", want)
			}
		}
		for _, project := range catalog.Projects {
			if !strings.Contains(body, project.Name) {
				t.Errorf("docs/event-catalog.md does not mention project %q", project.Name)
			}
		}

		nav, err := os.ReadFile("mkdocs.yml")
		if err != nil {
			t.Fatalf("read mkdocs.yml: %v", err)
		}
		if !strings.Contains(string(nav), "event-catalog.md") {
			t.Error("mkdocs.yml nav does not include event-catalog.md")
		}
		index, err := os.ReadFile("docs/index.md")
		if err != nil {
			t.Fatalf("read docs/index.md: %v", err)
		}
		if !strings.Contains(string(index), "event-catalog.md") {
			t.Error("docs/index.md does not link to event-catalog.md")
		}
	})
}

type eventCatalogSnapshotProject struct {
	language string
	pin      string
	events   []string
}

func readEventCatalogSnapshot(t *testing.T) map[string]eventCatalogSnapshotProject {
	t.Helper()
	raw, err := os.ReadFile("testdata/wt-acceptance-v04.json")
	if err != nil {
		t.Fatalf("read acceptance snapshot: %v", err)
	}
	var snapshot struct {
		Projects []struct {
			Name     string   `json:"name"`
			Language string   `json:"language"`
			Pin      string   `json:"pin"`
			Events   []string `json:"events"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("parse acceptance snapshot: %v", err)
	}
	out := make(map[string]eventCatalogSnapshotProject, len(snapshot.Projects))
	for _, project := range snapshot.Projects {
		out[project.Name] = eventCatalogSnapshotProject{
			language: project.Language,
			pin:      project.Pin,
			events:   project.Events,
		}
	}
	return out
}
