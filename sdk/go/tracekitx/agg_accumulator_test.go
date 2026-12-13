package tracekitx

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"medivhc/tracekit"
)

func TestAggAccumulatorModes(t *testing.T) {
	events := []tracekit.Event{
		{Name: "one", KV: map[string]any{"n": json.Number("2"), "dur": "5ms"}},
		{Name: "two", KV: map[string]any{"n": int64(3)}},
		{Name: "three", KV: map[string]any{"n": "not-a-number"}},
		{Name: "four"},
		{Name: "five", KV: map[string]any{"n": float64(5)}},
	}
	tests := []struct {
		name        string
		mode        string
		field       string
		wantValue   float64
		wantEvents  int64
		wantSamples int64
		wantSkipped int64
	}{
		{name: "count ignores field", mode: AggCount, field: "", wantValue: 5, wantEvents: 5, wantSamples: 5},
		{name: "sum numeric samples", mode: AggSum, field: "n", wantValue: 10, wantEvents: 5, wantSamples: 3, wantSkipped: 2},
		{name: "avg numeric samples", mode: AggAvg, field: "n", wantValue: 10.0 / 3.0, wantEvents: 5, wantSamples: 3, wantSkipped: 2},
		{name: "p95 nearest rank", mode: AggP95, field: "n", wantValue: 5, wantEvents: 5, wantSamples: 3, wantSkipped: 2},
		{name: "duration string", mode: AggSum, field: "dur", wantValue: float64(5 * time.Millisecond), wantEvents: 5, wantSamples: 1, wantSkipped: 4},
		{name: "no samples stays zero", mode: AggAvg, field: "missing", wantValue: 0, wantEvents: 5, wantSamples: 0, wantSkipped: 5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			acc := aggAccumulator{result: AggResult{Agg: tc.mode, Field: tc.field}}
			for _, ev := range events {
				acc.add(ev, tc.mode, tc.field)
			}
			got := acc.finish(tc.mode)
			if got.Agg != tc.mode || got.Field != tc.field {
				t.Fatalf("row identity = %q/%q, want %q/%q", got.Agg, got.Field, tc.mode, tc.field)
			}
			if got.Events != tc.wantEvents || got.Samples != tc.wantSamples || got.Skipped != tc.wantSkipped {
				t.Fatalf("events/samples/skipped = %d/%d/%d, want %d/%d/%d",
					got.Events, got.Samples, got.Skipped, tc.wantEvents, tc.wantSamples, tc.wantSkipped)
			}
			if math.Abs(got.Value-tc.wantValue) > 1e-9 {
				t.Fatalf("value = %v, want %v", got.Value, tc.wantValue)
			}
		})
	}
}

func TestAggAccumulatorRejectsNonFinite(t *testing.T) {
	events := []tracekit.Event{
		{KV: map[string]any{"n": math.NaN()}},
		{KV: map[string]any{"n": math.Inf(1)}},
		{KV: map[string]any{"n": math.Inf(-1)}},
		{KV: map[string]any{"n": "NaN"}},
	}
	acc := aggAccumulator{result: AggResult{Agg: AggSum, Field: "n"}}
	for _, ev := range events {
		acc.add(ev, AggSum, "n")
	}
	got := acc.finish(AggSum)
	if got.Events != 4 || got.Samples != 0 || got.Skipped != 4 || got.Value != 0 {
		t.Fatalf("non-finite row = %+v, want 4 events, 0 samples, 4 skipped, 0 value", got)
	}
}

func TestAggAccumulatorFinishIdempotent(t *testing.T) {
	acc := aggAccumulator{result: AggResult{Agg: AggP95, Field: "n"}}
	for i := int64(1); i <= 20; i++ {
		acc.add(tracekit.Event{KV: map[string]any{"n": i}}, AggP95, "n")
	}
	first := acc.finish(AggP95)
	second := acc.finish(AggP95)
	if first != second {
		t.Fatalf("finish is not idempotent: %+v then %+v", first, second)
	}
	if first.Value != 19 {
		t.Fatalf("p95 of 1..20 = %v, want 19 (nearest rank)", first.Value)
	}
}
