package tracekitx

import (
	"testing"

	"medivhc/tracekit"
)

// TestAggregateScalarMatchesGroupedRow pins the shared aggBucket contract: a
// scalar run and the matching grouped row must agree on events, samples,
// skipped and value for every mode. Before the accumulator was shared the two
// entry points had separate copies of this arithmetic.
func TestAggregateScalarMatchesGroupedRow(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()

	for _, mode := range []string{AggCount, AggSum, AggAvg, AggP95} {
		t.Run(mode, func(t *testing.T) {
			groups, err := rt.AggregateGroups(
				tracekit.QueryFilter{Event: "agg.*"}, mode, "dur", "level", 0)
			if err != nil {
				t.Fatalf("AggregateGroups: %v", err)
			}
			rows := make(map[string]AggResult, len(groups))
			for _, row := range groups {
				rows[row.Group] = row
			}

			for _, level := range []Level{LevelInfo, LevelWarn, LevelError} {
				scalar, err := rt.Aggregate(
					tracekit.QueryFilter{Event: "agg.*", Levels: []Level{level}}, mode, "dur")
				if err != nil {
					t.Fatalf("Aggregate(%s): %v", level, err)
				}
				row, ok := rows[level.String()]
				if !ok {
					t.Fatalf("no grouped row for level %s: %+v", level, groups)
				}
				row.GroupBy, row.Group = "", ""
				if scalar != row {
					t.Fatalf("scalar %+v != grouped row %+v for level %s", scalar, row, level)
				}
			}
		})
	}
}

// TestAggBucketSamplingRules covers the mixed values the fixture writes:
// integer nanoseconds, a duration string, a non-numeric string and a missing
// field. Only the first two count as samples; the rest are skipped.
func TestAggBucketSamplingRules(t *testing.T) {
	bucket := aggBucket{}
	events := []tracekit.Event{
		{KV: map[string]any{"dur": int64(10)}},
		{KV: map[string]any{"dur": "20ms"}},
		{KV: map[string]any{"dur": "not-a-number"}},
		{KV: map[string]any{"other": int64(1)}},
		{KV: map[string]any{"dur": []any{1}}},
	}
	for _, ev := range events {
		bucket.add(AggSum, "dur", ev)
	}
	bucket.finish(AggSum)

	if bucket.row.Events != 5 || bucket.row.Samples != 2 || bucket.row.Skipped != 3 {
		t.Fatalf("counters = %+v, want 5 events / 2 samples / 3 skipped", bucket.row)
	}
	if want := float64(int64(10) + int64(20e6)); bucket.row.Value != want {
		t.Fatalf("sum = %v, want %v", bucket.row.Value, want)
	}

	empty := aggBucket{}
	empty.finish(AggAvg)
	if empty.row.Value != 0 {
		t.Fatalf("empty avg = %v, want 0", empty.row.Value)
	}
}
