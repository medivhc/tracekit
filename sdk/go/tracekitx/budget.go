package tracekitx

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"medivhc/tracekit"
)

// FieldBudget is the field-budget template published in
// testdata/event-catalog.json under "limits". It mirrors the fixed limits that
// tracekit applies at emit time: over-long event names and encoded kv bodies
// are truncated, unknown levels degrade to trace, and SDK helpers clip
// diagnostic fields. Use DefaultFieldBudget for the v0.4 values, or load the
// catalog with LoadEventCatalog so downstream CI validates the same baseline.
type FieldBudget struct {
	EventNameBytes int            `json:"event_name_bytes"`
	KVBytes        int            `json:"kv_bytes"`
	Levels         []string       `json:"levels"`
	ClipBytes      map[string]int `json:"clip_bytes"`
}

// DefaultFieldBudget returns the v0.4 budget template. The values mirror
// ring.go and testdata/event-catalog.json; TestDefaultFieldBudgetMatchesCatalog
// keeps them in sync.
func DefaultFieldBudget() FieldBudget {
	return FieldBudget{
		EventNameBytes: 48,
		KVBytes:        256,
		Levels: []string{
			LevelTrace.String(),
			LevelDebug.String(),
			LevelInfo.String(),
			LevelWarn.String(),
			LevelError.String(),
			LevelFatal.String(),
		},
		ClipBytes: map[string]int{
			"error":       clipErrorBytes,
			"http_path":   clipPathBytes,
			"http_remote": clipRemoteBytes,
			"http_panic":  clipPanicBytes,
		},
	}
}

// BudgetIssue is one finding from a field-budget validation. Rule names the
// limit that was crossed; Field is the event name or kv key involved. Warning
// issues describe catalog-baseline drift (an event outside the acceptance
// vocabulary) and should not fail CI by default.
type BudgetIssue struct {
	Rule    string
	Field   string
	Detail  string
	Warning bool
}

// String renders a stable, human-readable line suitable for CI logs.
func (i BudgetIssue) String() string {
	severity := "error"
	if i.Warning {
		severity = "warning"
	}
	if i.Field == "" {
		return fmt.Sprintf("%s: %s: %s", severity, i.Rule, i.Detail)
	}
	return fmt.Sprintf("%s: %s %s: %s", severity, i.Rule, errValue(i.Field), i.Detail)
}

// EventCatalog is the machine-readable acceptance vocabulary from
// testdata/event-catalog.json. Limits is the field-budget template; Projects is
// the per-project event baseline used for warning-only drift checks.
type EventCatalog struct {
	Schema             int              `json:"schema"`
	EventSchema        int              `json:"event_schema"`
	Generated          string           `json:"generated_at"`
	Doc                string           `json:"doc"`
	AcceptanceSnapshot string           `json:"acceptance_snapshot"`
	Baseline           string           `json:"baseline"`
	Limits             FieldBudget      `json:"limits"`
	Projects           []CatalogProject `json:"projects"`
}

// CatalogProject is one downstream project in the event catalog.
type CatalogProject struct {
	Name     string         `json:"name"`
	Language string         `json:"language"`
	Pin      string         `json:"pin"`
	Doc      string         `json:"doc"`
	Events   []CatalogEvent `json:"events"`
}

// CatalogEvent is one acceptance event and its documented levels/kv hints.
type CatalogEvent struct {
	Name   string   `json:"name"`
	Levels []string `json:"levels"`
	KV     []string `json:"kv"`
	Source string   `json:"source"`
}

// ParseEventCatalog decodes a catalog document. It rejects a missing schema or
// budget template so a malformed file cannot silently disable validation.
func ParseEventCatalog(data []byte) (*EventCatalog, error) {
	var catalog EventCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("tracekitx: parse event catalog: %w", err)
	}
	if catalog.Schema <= 0 {
		return nil, fmt.Errorf("tracekitx: event catalog has no schema")
	}
	if catalog.Limits.EventNameBytes <= 0 || catalog.Limits.KVBytes <= 0 {
		return nil, fmt.Errorf("tracekitx: event catalog has no field budget")
	}
	return &catalog, nil
}

// LoadEventCatalog reads and parses an event catalog file.
func LoadEventCatalog(path string) (*EventCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tracekitx: read event catalog: %w", err)
	}
	return ParseEventCatalog(data)
}

// Validate checks one event against the budget template. It returns hard
// violations for an over-long event name, an unknown level, an encoded kv body
// over KVBytes, and any clip_bytes field over its helper limit. It does not
// check the catalog event baseline; use EventCatalog.Validate for that.
func (b FieldBudget) Validate(event string, level Level, kv ...Field) []BudgetIssue {
	var issues []BudgetIssue
	if b.EventNameBytes > 0 && len(event) > b.EventNameBytes {
		issues = append(issues, BudgetIssue{
			Rule:   "event_name_bytes",
			Field:  event,
			Detail: fmt.Sprintf("event name is %d bytes, budget is %d", len(event), b.EventNameBytes),
		})
	}
	if len(b.Levels) > 0 && !b.allowsLevel(level) {
		issues = append(issues, BudgetIssue{
			Rule:   "level",
			Field:  level.String(),
			Detail: fmt.Sprintf("level %q is not in %s", level.String(), strings.Join(b.Levels, "/")),
		})
	}
	if b.KVBytes > 0 {
		if size, fits := tracekit.EncodedKVBytes(kv); !fits || size > b.KVBytes {
			issues = append(issues, BudgetIssue{
				Rule:   "kv_bytes",
				Detail: fmt.Sprintf("encoded kv is %d bytes, budget is %d (emit would set trunc_kv)", size, b.KVBytes),
			})
		}
	}
	for _, f := range kv {
		limit, ok := b.ClipBytes[f.Key]
		if !ok || limit <= 0 || f.Kind != tracekit.KindString {
			continue
		}
		if len(f.Str) > limit {
			issues = append(issues, BudgetIssue{
				Rule:   "clip_bytes",
				Field:  f.Key,
				Detail: fmt.Sprintf("%s is %d bytes, clip budget is %d", errValue(f.Key), len(f.Str), limit),
			})
		}
	}
	return issues
}

func (b FieldBudget) allowsLevel(level Level) bool {
	name := level.String()
	for _, allowed := range b.Levels {
		if allowed == name {
			return true
		}
	}
	return false
}

// Validate checks the budget template and warns when event is outside the
// catalog's acceptance baseline (the union of all projects). Warnings are
// reported but should not fail CI by default; the catalog is a baseline, not a
// runtime vocabulary.
func (c *EventCatalog) Validate(event string, level Level, kv ...Field) []BudgetIssue {
	if c == nil {
		return nil
	}
	issues := c.Limits.Validate(event, level, kv...)
	if !c.hasEvent("", event) {
		issues = append(issues, BudgetIssue{
			Rule:    "event_unknown",
			Field:   event,
			Detail:  "event is outside the catalog acceptance baseline; treat as a project-local extension",
			Warning: true,
		})
	}
	return issues
}

// ValidateProject is Validate scoped to one project's event baseline. An
// unknown project produces a warning and still validates the field budget.
func (c *EventCatalog) ValidateProject(project, event string, level Level, kv ...Field) []BudgetIssue {
	if c == nil {
		return nil
	}
	issues := c.Limits.Validate(event, level, kv...)
	if !c.hasProject(project) {
		issues = append(issues, BudgetIssue{
			Rule:    "project_unknown",
			Field:   project,
			Detail:  "project is not in the event catalog",
			Warning: true,
		})
		return issues
	}
	if !c.hasEvent(project, event) {
		issues = append(issues, BudgetIssue{
			Rule:    "event_unknown",
			Field:   event,
			Detail:  fmt.Sprintf("event is outside the %s acceptance baseline; treat as a project-local extension", project),
			Warning: true,
		})
	}
	return issues
}

func (c *EventCatalog) hasProject(name string) bool {
	for _, p := range c.Projects {
		if p.Name == name {
			return true
		}
	}
	return false
}

func (c *EventCatalog) hasEvent(project, event string) bool {
	for _, p := range c.Projects {
		if project != "" && p.Name != project {
			continue
		}
		for _, e := range p.Events {
			if e.Name == event {
				return true
			}
		}
	}
	return false
}
