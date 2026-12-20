package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// statsByFixture writes a deterministic segment whose events cover the id and
// kv group dimensions, then returns the directory.
func statsByFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "queue.enqueue", `"queue":"inbound","len":3`, 1, 10),
		testLine(2000, "warn", "queue.drop", `"queue":"inbound","reason":"full"`, 1, 11),
		testLine(3000, "info", "queue.enqueue", `"queue":"retry","len":7`, 2, 12),
		testLine(4000, "error", "db.query", `"table":"items"`, 2, 13),
	)
	return dir
}

// TestStatsByParentAndKVGroupKeys proves the new stats dimensions render group
// keys exactly like "query --agg --group-by", which already accepted parent and
// kv:KEY. Before T-61 stats rejected both with "unknown --by".
func TestStatsByParentAndKVGroupKeys(t *testing.T) {
	dir := statsByFixture(t)

	t.Run("parent", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if err := runStats([]string{"--dir", dir, "--by", "parent", "--top", "10"}, &out, &errOut); err != nil {
			t.Fatalf("runStats --by parent: %v (%s)", err, errOut.String())
		}
		got := out.String()
		// Every fixture event is a root child of parent 0, so the single group
		// key is the zero id rendered by tkwire.FormatID.
		if !strings.Contains(got, "parent\t0=4\n") {
			t.Fatalf("stats --by parent missing group row:\n%s", got)
		}
	})

	t.Run("kv", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if err := runStats([]string{"--dir", dir, "--by", "kv:queue", "--top", "10"}, &out, &errOut); err != nil {
			t.Fatalf("runStats --by kv:queue: %v (%s)", err, errOut.String())
		}
		got := out.String()
		// Two inbound events, one retry, and the missing-key bucket from
		// db.query. Rows sort by count desc, then key asc, so the two
		// single-count buckets put "(missing)" before "retry".
		if !strings.Contains(got, "kv:queue\tinbound=2 (missing)=1 retry=1\n") {
			t.Fatalf("stats --by kv:queue group row:\n%s", got)
		}
	})
}

// TestStatsByGroupKeysMatchAggGroupBy is the parity guard: the same events
// grouped through "stats --by" and "query --agg --group-by" must produce the
// same keys and counts. It reads both real command outputs and compares them.
func TestStatsByGroupKeysMatchAggGroupBy(t *testing.T) {
	dir := statsByFixture(t)

	for _, dim := range []string{"parent", "kv:queue", "kv:reason"} {
		dim := dim
		t.Run(dim, func(t *testing.T) {
			var statsOut, statsErr bytes.Buffer
			if err := runStats([]string{"--dir", dir, "--by", dim, "--top", "0"}, &statsOut, &statsErr); err != nil {
				t.Fatalf("runStats --by %s: %v (%s)", dim, err, statsErr.String())
			}
			statsCounts := parseStatsGroupRow(t, statsOut.String(), dim)

			var aggOut, aggErr bytes.Buffer
			if err := runQuery([]string{"--dir", dir, "--agg", "count", "--group-by", dim, "--top", "0", "--format", "jsonl"},
				strings.NewReader(""), &aggOut, &aggErr); err != nil {
				t.Fatalf("runQuery --group-by %s: %v (%s)", dim, err, aggErr.String())
			}
			aggCounts := parseAggGroupCounts(t, aggOut.String())

			if len(statsCounts) != len(aggCounts) {
				t.Fatalf("%s groups: stats %v vs agg %v", dim, statsCounts, aggCounts)
			}
			for key, want := range aggCounts {
				if got, ok := statsCounts[key]; !ok || got != want {
					t.Fatalf("%s group %q: stats %d (present=%v), agg %d", dim, key, got, ok, want)
				}
			}
		})
	}
}

// parseStatsGroupRow extracts "key=count" pairs from the "<dim>\t..." row.
func parseStatsGroupRow(t *testing.T, out, dim string) map[string]int64 {
	t.Helper()
	counts := map[string]int64{}
	found := false
	for _, line := range nonEmptyLines(out) {
		label, row, ok := strings.Cut(line, "\t")
		if !ok || label != dim {
			continue
		}
		found = true
		if row == "-" {
			continue
		}
		for _, pair := range strings.Fields(row) {
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				t.Fatalf("stats group pair %q is not key=count", pair)
			}
			var n int64
			if err := json.Unmarshal([]byte(value), &n); err != nil {
				t.Fatalf("stats group count %q: %v", value, err)
			}
			counts[key] = n
		}
	}
	if !found {
		t.Fatalf("stats output has no %q group row:\n%s", dim, out)
	}
	return counts
}

// parseAggGroupCounts reads the JSONL aggregate rows and maps group -> events.
func parseAggGroupCounts(t *testing.T, out string) map[string]int64 {
	t.Helper()
	counts := map[string]int64{}
	lines := nonEmptyLines(out)
	if len(lines) == 0 {
		t.Fatalf("aggregate output is empty")
	}
	for _, line := range lines {
		var row aggResult
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("decode agg row %q: %v", line, err)
		}
		if row.Agg != "count" {
			t.Fatalf("agg row = %q, want count", row.Agg)
		}
		counts[row.Group] = row.Events
	}
	return counts
}

// TestStatsByRejectsUnknownDimensions keeps the error contract: unknown
// dimensions fail before scanning, name the six accepted forms, and write no
// stdout.
func TestStatsByRejectsUnknownDimensions(t *testing.T) {
	dir := statsByFixture(t)
	for _, by := range []string{"nope", "kv:", "kv:   "} {
		by := by
		t.Run(by, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runStats([]string{"--dir", dir, "--by", by}, &out, &errOut)
			if err == nil {
				t.Fatalf("runStats --by %q succeeded, want error", by)
			}
			if !strings.Contains(err.Error(), "unknown --by") {
				t.Fatalf("error = %v, want unknown --by", err)
			}
			if !strings.Contains(err.Error(), "kv:KEY") {
				t.Fatalf("error = %v, want the accepted dimensions listed", err)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", out.String())
			}
		})
	}
}

// TestStatsByJSONGroupShape pins the JSON contract for the new dimensions: the
// by field carries the canonical spelling and groups maps keys to counts.
func TestStatsByJSONGroupShape(t *testing.T) {
	dir := statsByFixture(t)
	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--by", "kv:queue", "--top", "0", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("runStats --json: %v (%s)", err, errOut.String())
	}
	var res statsResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode stats JSON: %v\n%s", err, out.String())
	}
	if res.By != "kv:queue" {
		t.Fatalf("by = %q, want kv:queue", res.By)
	}
	want := map[string]int64{"(missing)": 1, "inbound": 2, "retry": 1}
	if len(res.Groups) != len(want) {
		t.Fatalf("groups = %v, want %v", res.Groups, want)
	}
	for key, n := range want {
		if res.Groups[key] != n {
			t.Fatalf("groups[%q] = %d, want %d", key, res.Groups[key], n)
		}
	}
}

// TestStatsDefaultDimensionsUnchanged is the compatibility guard: without --by
// the output still has exactly the historical segments/events/bytes/range/
// truncated/level/event rows and no group row.
func TestStatsDefaultDimensionsUnchanged(t *testing.T) {
	dir := statsByFixture(t)
	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir}, &out, &errOut); err != nil {
		t.Fatalf("runStats: %v (%s)", err, errOut.String())
	}
	var labels []string
	for _, line := range nonEmptyLines(out.String()) {
		label, _, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("stats line %q has no tab separator", line)
		}
		labels = append(labels, label)
	}
	want := []string{"segments", "events", "bytes", "range", "truncated", "level", "event"}
	if strings.Join(labels, ",") != strings.Join(want, ",") {
		t.Fatalf("default stats rows = %v, want %v", labels, want)
	}
}
