package tracekitx

import (
	"strings"
	"testing"

	"medivhc/tracekit"
)

const testEventCatalogPath = "../../../testdata/event-catalog.json"

func loadTestEventCatalog(t *testing.T) *EventCatalog {
	t.Helper()
	catalog, err := LoadEventCatalog(testEventCatalogPath)
	if err != nil {
		t.Fatalf("load event catalog: %v", err)
	}
	return catalog
}

func assertBudgetRule(t *testing.T, issues []BudgetIssue, rule string, warning bool) {
	t.Helper()
	for _, issue := range issues {
		if issue.Rule == rule && issue.Warning == warning {
			return
		}
	}
	t.Fatalf("missing %s issue (warning=%v) in %v", rule, warning, issues)
}

func TestDefaultFieldBudgetMatchesCatalog(t *testing.T) {
	catalog := loadTestEventCatalog(t)
	want := DefaultFieldBudget()

	if catalog.Limits.EventNameBytes != want.EventNameBytes {
		t.Errorf("event_name_bytes = %d, want %d", catalog.Limits.EventNameBytes, want.EventNameBytes)
	}
	if catalog.Limits.KVBytes != want.KVBytes {
		t.Errorf("kv_bytes = %d, want %d", catalog.Limits.KVBytes, want.KVBytes)
	}
	gotLevels := make(map[string]bool, len(catalog.Limits.Levels))
	for _, level := range catalog.Limits.Levels {
		gotLevels[level] = true
	}
	for _, level := range want.Levels {
		if !gotLevels[level] {
			t.Errorf("catalog is missing default level %q", level)
		}
	}
	if len(gotLevels) != len(want.Levels) {
		t.Errorf("catalog levels = %v, want %v", catalog.Limits.Levels, want.Levels)
	}
	for key, limit := range want.ClipBytes {
		if catalog.Limits.ClipBytes[key] != limit {
			t.Errorf("clip_bytes[%q] = %d, want %d", key, catalog.Limits.ClipBytes[key], limit)
		}
	}
}

func TestEventCatalogNormalPath(t *testing.T) {
	catalog := loadTestEventCatalog(t)
	for _, project := range catalog.Projects {
		for _, event := range project.Events {
			level := LevelInfo
			if len(event.Levels) > 0 {
				if parsed, ok := tracekit.ParseLevel(event.Levels[0]); ok {
					level = parsed
				}
			}
			fields := make([]Field, 0, len(event.KV))
			for _, key := range event.KV {
				fields = append(fields, Str(key, "ok"))
			}
			for _, issue := range catalog.ValidateProject(project.Name, event.Name, level, fields...) {
				if !issue.Warning {
					t.Errorf("%s/%s: unexpected issue: %s", project.Name, event.Name, issue)
				}
			}
		}
	}
}

func TestFieldBudgetOverLimit(t *testing.T) {
	budget := loadTestEventCatalog(t).Limits

	longName := strings.Repeat("a", budget.EventNameBytes+1)
	assertBudgetRule(t, budget.Validate(longName, LevelInfo), "event_name_bytes", false)

	assertBudgetRule(t, budget.Validate("queue.enqueue", Level(9)), "level", false)

	big := Str("blob", strings.Repeat("x", budget.KVBytes))
	assertBudgetRule(t, budget.Validate("queue.enqueue", LevelInfo, big), "kv_bytes", false)

	clipped := Str("error", strings.Repeat("x", budget.ClipBytes["error"]+1))
	assertBudgetRule(t, budget.Validate("queue.enqueue", LevelInfo, clipped), "clip_bytes", false)
}

func TestEventCatalogWarnsOnUnknownEvent(t *testing.T) {
	catalog := loadTestEventCatalog(t)

	issues := catalog.Validate("custom.event", LevelInfo)
	assertBudgetRule(t, issues, "event_unknown", true)

	issues = catalog.ValidateProject("platoon", "custom.event", LevelInfo)
	assertBudgetRule(t, issues, "event_unknown", true)

	issues = catalog.ValidateProject("no-such-project", "lifecycle.start", LevelInfo)
	assertBudgetRule(t, issues, "project_unknown", true)

	// A known event under the right project is clean.
	if issues := catalog.ValidateProject("platoon", "lifecycle.start", LevelInfo, Str("service", "demo")); len(issues) != 0 {
		t.Fatalf("known event has issues: %v", issues)
	}
}

func TestParseEventCatalogRejectsMissingBudget(t *testing.T) {
	for _, raw := range []string{`{}`, `{"schema":1}`, `{"schema":1,"limits":{"event_name_bytes":48}}`} {
		if _, err := ParseEventCatalog([]byte(raw)); err == nil {
			t.Errorf("ParseEventCatalog(%s) unexpectedly succeeded", raw)
		}
	}
}
