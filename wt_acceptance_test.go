package tracekit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// wtAcceptanceSnapshot is the machine-readable evidence behind
// docs/adoption/wt-acceptance-v04.md. It is deliberately small: the prose
// document owns the narrative, while this file makes the five-project matrix
// and its feedback reproducible and testable.
type wtAcceptanceSnapshot struct {
	Schema    int               `json:"schema"`
	Generated string            `json:"generated_at"`
	Tracekit  wtAcceptanceTool  `json:"tracekit"`
	Method    string            `json:"method"`
	Projects  []wtAcceptProject `json:"projects"`
	Cross     []wtAcceptItem    `json:"cross_project"`
}

type wtAcceptanceTool struct {
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	AcceptanceDoc string `json:"acceptance_doc"`
}

type wtAcceptProject struct {
	Name               string         `json:"name"`
	Language           string         `json:"language"`
	Head               string         `json:"head"`
	Pin                string         `json:"pin"`
	PinKind            string         `json:"pin_kind"`
	Entry              string         `json:"entry"`
	Events             []string       `json:"events"`
	ContractTest       string         `json:"contract_test"`
	ContractResult     string         `json:"contract_result"`
	LatestCompatResult string         `json:"latest_compat_result"`
	LatestCompatNote   string         `json:"latest_compat_note"`
	Feedback           []wtAcceptItem `json:"feedback"`
}

type wtAcceptItem struct {
	Priority string `json:"priority"`
	Topic    string `json:"topic"`
	Detail   string `json:"detail"`
	Source   string `json:"source"`
}

var (
	wtEventNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	wtPinRE       = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
)

// TestWTAcceptanceSnapshot keeps the v0.4 acceptance artifact internally
// consistent and pinned to the repository's canonical SDK version. It also
// verifies that the prose report and roadmap mention every project/pin, so a
// matrix edit cannot strand the human-facing pages.
func TestWTAcceptanceSnapshot(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "testdata", "wt-acceptance-v04.json"))
	if err != nil {
		t.Fatalf("read acceptance snapshot: %v", err)
	}
	var snap wtAcceptanceSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("parse acceptance snapshot: %v", err)
	}
	if snap.Schema != 1 {
		t.Fatalf("acceptance schema = %d, want 1", snap.Schema)
	}
	if snap.Generated == "" || snap.Method == "" {
		t.Fatal("acceptance snapshot must set generated_at and method")
	}
	canonical := strings.TrimSpace(readRepoFile(t, filepath.Join("sdk", "VERSION")))
	if snap.Tracekit.Version != canonical {
		t.Fatalf("snapshot tracekit.version = %q, sdk/VERSION = %q",
			snap.Tracekit.Version, canonical)
	}
	if snap.Tracekit.Commit == "" {
		t.Fatal("snapshot tracekit.commit is empty")
	}
	if snap.Tracekit.AcceptanceDoc != "docs/adoption/wt-acceptance-v04.md" {
		t.Fatalf("acceptance_doc = %q", snap.Tracekit.AcceptanceDoc)
	}

	wantProjects := map[string]bool{
		"platoon": false, "tun-cake": false, "agent-runtime": false,
		"fwdstack": false, "certwarden": false,
	}
	if len(snap.Projects) != len(wantProjects) {
		t.Fatalf("snapshot has %d projects, want %d", len(snap.Projects), len(wantProjects))
	}
	doc := readRepoFile(t, snap.Tracekit.AcceptanceDoc)
	roadmap := readRepoFile(t, filepath.Join("docs", "v04-roadmap.md"))
	if !strings.Contains(roadmap, "v0.4.0") {
		t.Error("v0.4 roadmap does not name v0.4.0")
	}

	validResult := func(value string) bool {
		switch value {
		case "pass", "fail", "skipped":
			return true
		}
		return false
	}
	for _, project := range snap.Projects {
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
			if !wtPinRE.MatchString(project.Pin) {
				t.Errorf("pin = %q, want X.Y.Z", project.Pin)
			}
			if project.Head == "" || project.Entry == "" || project.PinKind == "" {
				t.Error("head, entry and pin_kind must be set")
			}
			if len(project.Events) < 3 {
				t.Errorf("got %d events, want at least 3", len(project.Events))
			}
			for _, event := range project.Events {
				if !wtEventNameRE.MatchString(event) {
					t.Errorf("event %q is not a lower-case category.action name", event)
				}
			}
			if !validResult(project.ContractResult) || !validResult(project.LatestCompatResult) {
				t.Errorf("contract results must be pass/fail/skipped: %q / %q",
					project.ContractResult, project.LatestCompatResult)
			}
			if project.ContractTest == "" || project.LatestCompatNote == "" {
				t.Error("contract_test and latest_compat_note must be set")
			}
			if len(project.Feedback) == 0 {
				t.Error("project must record at least one feedback item")
			}
			for _, item := range project.Feedback {
				if item.Priority != "P0" && item.Priority != "P1" && item.Priority != "P2" {
					t.Errorf("feedback priority = %q, want P0/P1/P2", item.Priority)
				}
				if item.Topic == "" || item.Detail == "" || item.Source == "" {
					t.Errorf("feedback %q must set topic, detail and source", item.Topic)
				}
			}
			for _, needle := range []string{project.Name, project.Head, project.Pin} {
				if !strings.Contains(doc, needle) {
					t.Errorf("acceptance doc does not mention %q from the snapshot", needle)
				}
			}
			if !strings.Contains(roadmap, project.Name) {
				t.Errorf("v0.4 roadmap does not mention project %q", project.Name)
			}
		})
	}
	for name, seen := range wantProjects {
		if !seen {
			t.Errorf("snapshot is missing project %q", name)
		}
	}
	if len(snap.Cross) == 0 {
		t.Error("snapshot must record cross-project feedback")
	}
	for _, item := range snap.Cross {
		if item.Priority == "" || item.Topic == "" || item.Detail == "" || item.Source == "" {
			t.Errorf("cross-project feedback is incomplete: %+v", item)
		}
	}
}
