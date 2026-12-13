package tracekitx

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkwire"
)

// TestReadEntryPointsRejectFileDir pins the shared QueryFilter.Dir guard used
// by Query, Export, ExportFile and CheckIndex. Before the helper was extracted
// each entry point carried its own copy; a text-only match would still pass if
// one copy drifted, so the assertion also checks the operation prefix.
func TestReadEntryPointsRejectFileDir(t *testing.T) {
	dir := t.TempDir()
	segment := filepath.Join(dir, "one.ndjson")
	if err := os.WriteFile(segment, []byte(`{"v":1}`+"\n"), 0o600); err != nil {
		t.Fatalf("write segment: %v", err)
	}
	rt, err := Init(Config{Service: "file-dir"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	cases := []struct {
		name   string
		prefix string
		call   func() error
	}{
		{
			name:   "query",
			prefix: "tracekitx: query:",
			call: func() error {
				_, err := rt.Query(tracekit.QueryFilter{Dir: segment})
				return err
			},
		},
		{
			name:   "export",
			prefix: "tracekitx: export:",
			call: func() error {
				_, err := rt.Export(io.Discard, tracekit.QueryFilter{Dir: segment}, ExportOptions{})
				return err
			},
		},
		{
			name:   "export file",
			prefix: "tracekitx: export:",
			call: func() error {
				target := filepath.Join(t.TempDir(), "out.jsonl")
				_, err := rt.ExportFile(target, tracekit.QueryFilter{Dir: segment}, ExportOptions{})
				return err
			},
		},
		{
			name:   "check index",
			prefix: "tracekitx: check index:",
			call: func() error {
				_, err := rt.CheckIndex(&SegmentIndex{}, tracekit.QueryFilter{Dir: segment})
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("got nil error for a file-valued Dir")
			}
			if !strings.HasPrefix(err.Error(), tc.prefix) {
				t.Fatalf("error = %q, want prefix %q", err, tc.prefix)
			}
			if !strings.Contains(err.Error(), "is a file; use Files for a single segment") {
				t.Fatalf("error = %q, want the Files hint", err)
			}
		})
	}
}

// TestReadEntryPointsDefaultToRuntimeDir covers the shared default-directory
// rule: an empty filter is widened to Runtime.Dir, while an explicit Files list
// is left alone.
func TestReadEntryPointsDefaultToRuntimeDir(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 128, Service: "defaults"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "defaults.one", Int("n", 1))
	rt.EmitRoot(LevelInfo, "defaults.two", Int("n", 2))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	if got := withDefaultDir(rt, tracekit.QueryFilter{}); got.Dir != dir {
		t.Fatalf("withDefaultDir(empty).Dir = %q, want %q", got.Dir, dir)
	}
	if got := withDefaultDir(nil, tracekit.QueryFilter{}); got.Dir != "" {
		t.Fatalf("withDefaultDir(nil).Dir = %q, want empty", got.Dir)
	}
	explicit := tracekit.QueryFilter{Files: []string{filepath.Join(dir, "one.ndjson")}}
	if got := withDefaultDir(rt, explicit); got.Dir != "" {
		t.Fatalf("withDefaultDir(Files).Dir = %q, want empty", got.Dir)
	}

	var buf bytes.Buffer
	stats, err := rt.Export(&buf, tracekit.QueryFilter{Event: "defaults.*"}, ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if stats.Written != 2 {
		t.Fatalf("Export written = %d, want 2", stats.Written)
	}
	if lines := strings.Count(strings.TrimSpace(buf.String()), "\n") + 1; lines != 2 {
		t.Fatalf("Export wrote %d lines, want 2 (output %q)", lines, buf.String())
	}

	target := filepath.Join(t.TempDir(), "defaults.jsonl")
	if _, err := rt.ExportFile(target, tracekit.QueryFilter{Event: "defaults.*"}, ExportOptions{}); err != nil {
		t.Fatalf("ExportFile: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if lines := strings.Count(strings.TrimSpace(string(data)), "\n") + 1; lines != 2 {
		t.Fatalf("ExportFile wrote %d lines, want 2", lines)
	}

	idx, err := rt.BuildIndex(tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	if len(idx.Segments) != 1 {
		t.Fatalf("BuildIndex segments = %d, want 1", len(idx.Segments))
	}
	check, err := rt.CheckIndex(idx, tracekit.QueryFilter{})
	if err != nil {
		t.Fatalf("CheckIndex: %v", err)
	}
	if len(check.Entries) == 0 {
		t.Fatal("CheckIndex returned no entries for the runtime directory")
	}
}

// TestAggAccumulatorModes exercises the shared accumulator directly. Aggregate
// and AggregateGroups now fold events through this type instead of keeping two
// copies of the counters.
func TestAggAccumulatorModes(t *testing.T) {
	events := []tracekit.Event{
		{KV: map[string]any{"dur": int64(10)}},
		{KV: map[string]any{"dur": int64(20)}},
		{KV: map[string]any{}},
		{KV: map[string]any{"dur": "not-a-number"}},
	}
	cases := []struct {
		mode  string
		field string
		want  AggResult
	}{
		{
			mode:  AggCount,
			field: "",
			want:  AggResult{Agg: AggCount, Events: 4, Samples: 4, Value: 4},
		},
		{
			mode:  AggSum,
			field: "dur",
			want:  AggResult{Agg: AggSum, Field: "dur", Events: 4, Samples: 2, Skipped: 2, Value: 30},
		},
		{
			mode:  AggAvg,
			field: "dur",
			want:  AggResult{Agg: AggAvg, Field: "dur", Events: 4, Samples: 2, Skipped: 2, Value: 15},
		},
		{
			mode:  AggP95,
			field: "dur",
			want:  AggResult{Agg: AggP95, Field: "dur", Events: 4, Samples: 2, Skipped: 2, Value: 20},
		},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			acc := newAggAccumulator(tc.mode, tc.field)
			for _, ev := range events {
				acc.add(ev, tc.mode, tc.field)
			}
			acc.finish(tc.mode)
			if !reflect.DeepEqual(acc.result, tc.want) {
				t.Fatalf("result = %+v, want %+v", acc.result, tc.want)
			}
		})
	}
}

// TestAggregateMatchesSingleGroupRow keeps the extracted accumulator faithful to
// both public entry points: the scalar row and the one-group row must agree for
// every mode.
func TestAggregateMatchesSingleGroupRow(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Capacity: 128, Service: "acc"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()
	rt.EmitRoot(LevelInfo, "acc.one", Int("dur", 10))
	rt.EmitRoot(LevelInfo, "acc.one", Int("dur", 20))
	rt.EmitRoot(LevelInfo, "acc.one", Str("kind", "missing"))
	rt.EmitRoot(LevelInfo, "acc.one", Str("dur", "bad"))
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	for _, tc := range []struct {
		mode  string
		field string
	}{
		{AggCount, ""},
		{AggSum, "dur"},
		{AggAvg, "dur"},
		{AggP95, "dur"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			filter := tracekit.QueryFilter{Event: "acc.one"}
			scalar, err := rt.Aggregate(filter, tc.mode, tc.field)
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			rows, err := rt.AggregateGroups(filter, tc.mode, tc.field, "event", 0)
			if err != nil {
				t.Fatalf("AggregateGroups: %v", err)
			}
			if len(rows) != 1 {
				t.Fatalf("groups = %d, want 1", len(rows))
			}
			grouped := rows[0]
			if grouped.Group != "acc.one" || grouped.GroupBy != "event" {
				t.Fatalf("group shape = %+v", grouped)
			}
			grouped.Group = ""
			grouped.GroupBy = ""
			if !reflect.DeepEqual(scalar, grouped) {
				t.Fatalf("scalar = %+v, grouped = %+v", scalar, grouped)
			}
		})
	}
}

// TestTraceIDMatchesWireFormat keeps TraceID on the same renderer as the NDJSON
// segments and the rest of the read side.
func TestTraceIDMatchesWireFormat(t *testing.T) {
	rt, err := Init(Config{Service: "trace-id"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	ctx, span := rt.Start(context.Background(), "op")
	defer rt.EndContext(ctx)
	if got, want := TraceID(ctx), tkwire.FormatID(span.TraceID); got != want {
		t.Fatalf("TraceID = %q, want %q", got, want)
	}
	if !strings.HasPrefix(TraceID(ctx), "0x") {
		t.Fatalf("TraceID = %q, want a 0x prefix", TraceID(ctx))
	}
	if got := TraceID(context.Background()); got != "" {
		t.Fatalf("TraceID(empty ctx) = %q, want empty", got)
	}
	if got := TraceID(nil); got != "" {
		t.Fatalf("TraceID(nil) = %q, want empty", got)
	}
}
