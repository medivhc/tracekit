package tracekitx

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkwire"
)

// TestClipKeepsUTF8Valid pins the SDK's exported Clip to the shared tktext
// implementation: a byte cut inside a rune must back up to the boundary.
func TestClipKeepsUTF8Valid(t *testing.T) {
	if got, want := Clip("ééé", 3), "é"; got != want {
		t.Fatalf("Clip(ééé, 3) = %q, want %q", got, want)
	}
	if got := Clip("abc", 0); got != "" {
		t.Fatalf("Clip(abc, 0) = %q, want empty", got)
	}
	if got := Clip("abc", 10); got != "abc" {
		t.Fatalf("Clip(abc, 10) = %q, want abc", got)
	}
}

// TestErrValueBudgetMatchesSharedLimit checks the quoted diagnostic budget
// still applies to multibyte input and stays valid UTF-8.
func TestErrValueBudgetMatchesSharedLimit(t *testing.T) {
	got := errValue(strings.Repeat("é", 400))
	if !utf8.ValidString(got) {
		t.Fatalf("errValue produced invalid UTF-8: %q", got)
	}
	if len(got) > maxErrorValueBytes+2 {
		t.Fatalf("errValue is %d bytes, want <= %d", len(got), maxErrorValueBytes+2)
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("errValue %q does not mark the cut", got)
	}
}

// TestTraceIDUsesWireFormat checks the SDK renders the trace id with the same
// 0x-prefixed lowercase hex rule as the NDJSON lines and the CLI.
func TestTraceIDUsesWireFormat(t *testing.T) {
	rt, err := Init(Config{Service: "trace-id", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	ctx, span := rt.Start(context.Background(), "child")
	defer rt.EndContext(ctx)

	got := TraceID(ctx)
	if want := tkwire.FormatID(span.TraceID); got != want {
		t.Fatalf("TraceID = %q, want %q", got, want)
	}
	if !strings.HasPrefix(got, "0x") || got != strings.ToLower(got) {
		t.Fatalf("TraceID = %q, want lowercase 0x-prefixed hex", got)
	}
}

// TestSharedFilterResolution covers the read-side conventions extracted into
// resolveFilter: an empty filter falls back to the runtime directory and a Dir
// that names a file keeps each operation's stable prefix.
func TestSharedFilterResolution(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 64, Service: "filter"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "filter.event", Str("k", "v"))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	implicit, err := rt.Query(tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("Query default dir: %v", err)
	}
	explicit, err := rt.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query explicit dir: %v", err)
	}
	if len(implicit) == 0 || len(implicit) != len(explicit) {
		t.Fatalf("default dir returned %d events, explicit dir %d", len(implicit), len(explicit))
	}

	// Use the first segment the runtime actually wrote instead of guessing the
	// rotation name.
	files, err := tracekit.Files(tracekit.QueryFilter{Dir: dir})
	if err != nil || len(files) == 0 {
		t.Fatalf("Files: %v (n=%d)", err, len(files))
	}
	fileFilter := tracekit.QueryFilter{Dir: files[0]}

	checks := []struct {
		name string
		run  func() error
		want string
	}{
		{"query", func() error {
			_, err := rt.Query(fileFilter)
			return err
		}, "tracekitx: query: dir "},
		{"check index", func() error {
			_, err := rt.CheckIndex(&SegmentIndex{}, fileFilter)
			return err
		}, "tracekitx: check index: dir "},
		{"export", func() error {
			_, err := rt.Export(io.Discard, fileFilter, ExportOptions{})
			return err
		}, "tracekitx: export: dir "},
		{"export file", func() error {
			_, err := rt.ExportFile(filepath.Join(dir, "out.ndjson"), fileFilter, ExportOptions{Overwrite: true})
			return err
		}, "tracekitx: export: dir "},
	}
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if err == nil {
				t.Fatal("filter with a file Dir was accepted")
			}
			if !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("error = %q, want prefix %q", err, tc.want)
			}
			if !strings.Contains(err.Error(), "use Files") {
				t.Fatalf("error %q does not point at Files", err)
			}
		})
	}
}

// TestAggregateMatchesSingleGroupAccumulator pins the ungrouped and grouped
// aggregations to the same accumulator: with one group key the rows must agree
// on every counter and value for all four modes.
func TestAggregateMatchesSingleGroupAccumulator(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 64, Service: "agg-shared"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	rt.EmitRoot(LevelInfo, "m.one", Dur("dur", 10e6), Str("bucket", "all"))
	rt.EmitRoot(LevelWarn, "m.two", Dur("dur", 20e6), Str("bucket", "all"))
	rt.EmitRoot(LevelError, "m.three", Str("dur", "30ms"), Str("bucket", "all"))
	rt.EmitRoot(LevelInfo, "m.four", Str("dur", "not-a-number"), Str("bucket", "all"))
	rt.EmitRoot(LevelInfo, "m.five", Str("bucket", "all"))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	filter := tracekit.QueryFilter{Event: "m.*"}
	for _, mode := range []string{AggCount, AggSum, AggAvg, AggP95} {
		t.Run(mode, func(t *testing.T) {
			scalar, err := rt.Aggregate(filter, mode, "dur")
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			groups, err := rt.AggregateGroups(filter, mode, "dur", "kv:bucket", 0)
			if err != nil {
				t.Fatalf("AggregateGroups: %v", err)
			}
			if len(groups) != 1 {
				t.Fatalf("groups = %d, want 1 (%+v)", len(groups), groups)
			}
			group := groups[0]
			if group.Group != "all" || group.GroupBy != "kv:bucket" {
				t.Fatalf("group identity = %q/%q, want all/kv:bucket", group.Group, group.GroupBy)
			}
			if scalar.Agg != group.Agg || scalar.Field != group.Field {
				t.Fatalf("scalar agg/field = %q/%q, group %q/%q",
					scalar.Agg, scalar.Field, group.Agg, group.Field)
			}
			if scalar.Events != group.Events || scalar.Samples != group.Samples || scalar.Skipped != group.Skipped {
				t.Fatalf("scalar counters = %d/%d/%d, group %d/%d/%d",
					scalar.Events, scalar.Samples, scalar.Skipped,
					group.Events, group.Samples, group.Skipped)
			}
			if scalar.Value != group.Value {
				t.Fatalf("scalar value = %v, group %v", scalar.Value, group.Value)
			}
		})
	}
}

// TestDefaultFieldBudgetMatchesHelperClipBudgets keeps the published catalog
// limits wired to the constants the SDK's own helpers use.
func TestDefaultFieldBudgetMatchesHelperClipBudgets(t *testing.T) {
	budget := DefaultFieldBudget()
	want := map[string]int{
		"error":       clipErrorBytes,
		"http_path":   clipPathBytes,
		"http_remote": clipRemoteBytes,
		"http_panic":  clipPanicBytes,
	}
	for key, limit := range want {
		if got := budget.ClipBytes[key]; got != limit {
			t.Errorf("ClipBytes[%q] = %d, want %d", key, got, limit)
		}
	}
}
