package tracekitx

import (
	"encoding/json"
	"math"
	"testing"

	"medivhc/tracekit"
)

// TestAggAccumulatorScalarModes pins the shared reduction used by Aggregate
// and AggregateGroups, including missing, non-numeric and non-finite values.
func TestAggAccumulatorScalarModes(t *testing.T) {
	events := []tracekit.Event{
		{KV: map[string]any{"n": json.Number("2")}},
		{KV: map[string]any{"n": 3.0}},
		{KV: map[string]any{"n": "5ms"}},
		{KV: map[string]any{"n": "not-a-number"}},
		{},
		{KV: map[string]any{"n": math.NaN()}},
	}
	const sum = 2 + 3 + 5e6
	cases := []struct {
		mode    string
		events  int64
		samples int64
		skipped int64
		value   float64
	}{
		{AggCount, 6, 6, 0, 6},
		{AggSum, 6, 3, 3, sum},
		{AggAvg, 6, 3, 3, sum / 3},
		{AggP50, 6, 3, 3, 3.0},
		{AggP90, 6, 3, 3, 5e6},
		{AggP95, 6, 3, 3, 5e6},
		{AggP99, 6, 3, 3, 5e6},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			acc := &aggAccumulator{result: AggResult{Agg: tc.mode, Field: "n"}}
			for _, ev := range events {
				acc.add(tc.mode, "n", ev)
			}
			acc.finish(tc.mode)
			got := acc.result
			if got.Events != tc.events || got.Samples != tc.samples || got.Skipped != tc.skipped {
				t.Fatalf("counters = events=%d samples=%d skipped=%d, want %d/%d/%d",
					got.Events, got.Samples, got.Skipped, tc.events, tc.samples, tc.skipped)
			}
			if got.Value != tc.value {
				t.Fatalf("value = %v, want %v", got.Value, tc.value)
			}
		})
	}
}

// TestAggregateGroupsReconcileWithScalar verifies that grouped and scalar
// reductions still agree after sharing aggAccumulator: total events, samples
// and skipped counts are identical, sum/count add up, and avg is the weighted
// mean of the group averages.
func TestAggregateGroupsReconcileWithScalar(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	for _, mode := range []string{AggCount, AggSum, AggAvg} {
		t.Run(mode, func(t *testing.T) {
			scalar, err := rt.Aggregate(tracekit.QueryFilter{Event: "agg.*"}, mode, "dur")
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			rows, err := rt.AggregateGroups(
				tracekit.QueryFilter{Event: "agg.*"}, mode, "dur", "kv:phase", 0)
			if err != nil {
				t.Fatalf("AggregateGroups: %v", err)
			}

			var events, samples, skipped int64
			var total float64
			for _, row := range rows {
				events += row.Events
				samples += row.Samples
				skipped += row.Skipped
				switch mode {
				case AggCount, AggSum:
					total += row.Value
				case AggAvg:
					total += row.Value * float64(row.Samples)
				}
			}
			if events != scalar.Events || samples != scalar.Samples || skipped != scalar.Skipped {
				t.Fatalf("group totals events=%d samples=%d skipped=%d, scalar=%d/%d/%d",
					events, samples, skipped, scalar.Events, scalar.Samples, scalar.Skipped)
			}
			switch mode {
			case AggCount, AggSum:
				if total != scalar.Value {
					t.Fatalf("group total = %v, scalar = %v", total, scalar.Value)
				}
			case AggAvg:
				if samples == 0 {
					t.Fatal("no samples in avg fixture")
				}
				if got, want := total/float64(samples), scalar.Value; got != want {
					t.Fatalf("weighted group avg = %v, scalar = %v", got, want)
				}
			}
		})
	}
}
