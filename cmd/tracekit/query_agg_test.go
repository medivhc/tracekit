package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func aggFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1_000, "info", "http.request", `"dur":100`, 1, 1),
		testLine(2_000, "info", "http.request", `"dur":200`, 1, 2),
		testLine(3_000, "warn", "http.request", `"dur":300`, 1, 3),
		testLine(4_000, "info", "http.request", `"note":"no duration"`, 1, 4),
		testLine(5_000, "info", "http.request", `"dur":"not-a-number"`, 1, 5),
	)
	return dir
}

func decodeAgg(t *testing.T, out string) aggResult {
	t.Helper()
	var res aggResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		t.Fatalf("decode aggregate %q: %v", out, err)
	}
	return res
}

func TestQueryAggregateModes(t *testing.T) {
	dir := aggFixture(t)
	tests := []struct {
		mode  string
		value float64
	}{
		{"sum", 600},
		{"avg", 200},
		{"p50", 200},
		{"p90", 300},
		{"p95", 300},
		{"p99", 300},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			out, _, err := runQueryString(t, []string{
				"--dir", dir, "--event", "http.request",
				"--agg", tc.mode, "--agg-field", "dur",
			}, "")
			if err != nil {
				t.Fatalf("runQuery: %v", err)
			}
			res := decodeAgg(t, out)
			if res.Agg != tc.mode || res.Field != "dur" {
				t.Fatalf("result = %+v", res)
			}
			if res.Value != tc.value {
				t.Fatalf("%s = %v, want %v", tc.mode, res.Value, tc.value)
			}
			if res.Events != 5 || res.Samples != 3 || res.Skipped != 2 {
				t.Fatalf("counts = events:%d samples:%d skipped:%d", res.Events, res.Samples, res.Skipped)
			}
		})
	}
}

func TestQueryAggregateNearestRankPercentiles(t *testing.T) {
	dir := t.TempDir()
	lines := make([]string, 0, 100)
	for i := 1; i <= 100; i++ {
		lines = append(lines, testLine(int64(i), "info", "latency",
			fmt.Sprintf(`"dur":%d`, i), 1, uint64(i)))
	}
	writeSeg(t, dir, "tracekit-1.ndjson", lines...)

	for _, tc := range []struct {
		mode string
		want float64
	}{
		{"p50", 50},
		{"p90", 90},
		{"p95", 95},
		{"p99", 99},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			out, _, err := runQueryString(t, []string{
				"--dir", dir, "--agg", tc.mode, "--agg-field", "dur",
			}, "")
			if err != nil {
				t.Fatal(err)
			}
			res := decodeAgg(t, out)
			if res.Value != tc.want {
				t.Fatalf("%s = %v, want nearest rank %v", tc.mode, res.Value, tc.want)
			}
			if res.Samples != 100 {
				t.Fatalf("samples = %d, want 100", res.Samples)
			}
		})
	}
}

func TestQueryAggregateTimeWindowAndLimit(t *testing.T) {
	dir := aggFixture(t)
	since := time.Unix(0, 1_500).UTC().Format(time.RFC3339Nano)
	until := time.Unix(0, 2_500).UTC().Format(time.RFC3339Nano)
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--since", since, "--until", until,
		"--agg", "sum",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	res := decodeAgg(t, out)
	if res.Value != 200 || res.Events != 1 || res.Samples != 1 {
		t.Fatalf("time window result = %+v, want only the 200ns event", res)
	}

	out, _, err = runQueryString(t, []string{
		"--dir", dir, "--limit", "2", "--agg", "sum",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	res = decodeAgg(t, out)
	if res.Value != 300 || res.Events != 2 || res.Samples != 2 {
		t.Fatalf("limit result = %+v, want first two samples", res)
	}
}

func TestQueryAggregateOutputFormats(t *testing.T) {
	dir := aggFixture(t)
	args := []string{"--dir", dir, "--agg", "sum", "--format"}

	out, _, err := runQueryString(t, append(args, "text"), "")
	if err != nil {
		t.Fatal(err)
	}
	wantText := "sum dur = 600  events=5 samples=3 skipped=2\n"
	if out != wantText {
		t.Fatalf("text = %q, want %q", out, wantText)
	}

	out, _, err = runQueryString(t, append(args, "logfmt"), "")
	if err != nil {
		t.Fatal(err)
	}
	wantLogfmt := "agg=sum field=dur value=600 events=5 samples=3 skipped=2\n"
	if out != wantLogfmt {
		t.Fatalf("logfmt = %q, want %q", out, wantLogfmt)
	}

	out, _, err = runQueryString(t, append(args, "table"), "")
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 2 {
		t.Fatalf("table = %q, want header + row", out)
	}
	wantHeader := []string{"AGG", "FIELD", "VALUE", "EVENTS", "SAMPLES", "SKIPPED"}
	if got := strings.Fields(lines[0]); !equalStrings(got, wantHeader) {
		t.Fatalf("table header = %v, want %v", got, wantHeader)
	}
	wantRow := []string{"sum", "dur", "600", "5", "3", "2"}
	if got := strings.Fields(lines[1]); !equalStrings(got, wantRow) {
		t.Fatalf("table row = %v, want %v", got, wantRow)
	}
}

func TestQueryAggregateEmptyAndValidation(t *testing.T) {
	dir := t.TempDir()
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "avg", "--agg-field", "dur",
	}, "")
	if err != nil {
		t.Fatalf("empty aggregate: %v", err)
	}
	res := decodeAgg(t, out)
	if res.Events != 0 || res.Samples != 0 || res.Value != 0 {
		t.Fatalf("empty result = %+v", res)
	}

	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"unknown mode", []string{"--dir", dir, "--agg", "median"}, []string{"--agg", "median", "sum", "avg", "p50", "p90", "p95", "p99"}},
		{"empty field", []string{"--dir", dir, "--agg", "sum", "--agg-field", ""}, []string{"--agg-field", "empty"}},
		{"field without agg", []string{"--dir", dir, "--agg-field", "wait"}, []string{"--agg-field", "--agg"}},
		{"default field without agg", []string{"--dir", dir, "--agg-field", "dur"}, []string{"--agg-field", "--agg"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runQueryString(t, tc.args, "")
			if err == nil {
				t.Fatalf("runQuery(%v) accepted, want error", tc.args)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q missing %q", err, want)
				}
			}
		})
	}
}

func TestNumericValue(t *testing.T) {
	cases := []struct {
		in   any
		want float64
		ok   bool
	}{
		{json.Number("1.5"), 1.5, true},
		{float64(2), 2, true},
		{int64(-3), -3, true},
		{uint64(4), 4, true},
		{"5", 5, true},
		{"5ms", 5e6, true},
		{"nope", 0, false},
		{nil, 0, false},
		{true, 0, false},
	}
	for _, tc := range cases {
		got, ok := numericValue(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("numericValue(%#v) = %v,%v want %v,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func groupFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1_000, "info", "http.request", `"dur":100,"queue":"inbound"`, 1, 1),
		testLine(2_000, "info", "http.request", `"dur":300,"queue":"inbound"`, 1, 2),
		testLine(3_000, "warn", "db.query", `"dur":50,"queue":"outbound"`, 1, 3),
		testLine(4_000, "error", "db.query", `"dur":150`, 1, 4),
	)
	return dir
}

func decodeAggs(t *testing.T, out string) []aggResult {
	t.Helper()
	var results []aggResult
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var res aggResult
		if err := json.Unmarshal([]byte(line), &res); err != nil {
			t.Fatalf("decode aggregate %q: %v", line, err)
		}
		results = append(results, res)
	}
	return results
}

func TestQueryAggregateCount(t *testing.T) {
	dir := groupFixture(t)
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--format", "jsonl",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	res := decodeAgg(t, out)
	if res.Agg != "count" || res.Field != "" {
		t.Fatalf("count result = %+v, want field omitted", res)
	}
	if res.Value != 4 || res.Events != 4 || res.Samples != 4 || res.Skipped != 0 {
		t.Fatalf("count result = %+v, want 4 events", res)
	}

	out, _, err = runQueryString(t, []string{"--dir", dir, "--agg", "count", "--format", "text"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "count = 4  events=4 samples=4 skipped=0\n"; out != want {
		t.Fatalf("count text = %q, want %q", out, want)
	}
}

func TestQueryAggregateGroupByLevel(t *testing.T) {
	dir := groupFixture(t)
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--group-by", "level", "--format", "jsonl",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	results := decodeAggs(t, out)
	if len(results) != 3 {
		t.Fatalf("groups = %+v, want 3 levels", results)
	}
	// Sorted by value descending, then key ascending.
	want := []struct {
		group string
		value float64
	}{{"info", 2}, {"error", 1}, {"warn", 1}}
	for i, w := range want {
		if results[i].GroupBy != "level" || results[i].Group != w.group || results[i].Value != w.value {
			t.Fatalf("group[%d] = %+v, want %s=%v", i, results[i], w.group, w.value)
		}
	}
}

func TestQueryAggregateGroupByEventAndKV(t *testing.T) {
	dir := groupFixture(t)

	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "sum", "--agg-field", "dur",
		"--group-by", "event", "--format", "jsonl",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	results := decodeAggs(t, out)
	if len(results) != 2 || results[0].Group != "http.request" || results[0].Value != 400 {
		t.Fatalf("event groups = %+v, want http.request=400 first", results)
	}
	if results[1].Group != "db.query" || results[1].Value != 200 {
		t.Fatalf("event groups = %+v, want db.query=200 second", results)
	}

	out, _, err = runQueryString(t, []string{
		"--dir", dir, "--agg", "sum", "--agg-field", "dur",
		"--group-by", "kv:queue", "--format", "jsonl",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	results = decodeAggs(t, out)
	if len(results) != 3 {
		t.Fatalf("queue groups = %+v, want 3 (inbound/outbound/missing)", results)
	}
	if results[0].Group != "inbound" || results[0].Value != 400 {
		t.Fatalf("queue groups = %+v, want inbound=400 first", results)
	}
	if results[1].Group != "(missing)" || results[1].Value != 150 {
		t.Fatalf("queue groups = %+v, want (missing)=150 second", results)
	}
	if results[2].Group != "outbound" || results[2].Value != 50 {
		t.Fatalf("queue groups = %+v, want outbound=50 last", results)
	}
}

func TestQueryAggregateTopAndGroupedFormats(t *testing.T) {
	dir := groupFixture(t)
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--group-by", "level",
		"--top", "1", "--format", "jsonl",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	results := decodeAggs(t, out)
	if len(results) != 1 || results[0].Group != "info" || results[0].Value != 2 {
		t.Fatalf("top 1 = %+v, want info=2", results)
	}

	out, _, err = runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--group-by", "level", "--format", "table",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	wantHeader := []string{"AGG", "FIELD", "GROUP_BY", "GROUP", "VALUE", "EVENTS", "SAMPLES", "SKIPPED"}
	if got := strings.Fields(lines[0]); !equalStrings(got, wantHeader) {
		t.Fatalf("grouped table header = %v, want %v", got, wantHeader)
	}

	out, _, err = runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--group-by", "level", "--format", "text",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "count group=level:info = 2") {
		t.Fatalf("grouped text = %q", out)
	}
}

func TestQueryAggregateGroupValidation(t *testing.T) {
	dir := groupFixture(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown group", []string{"--dir", dir, "--agg", "count", "--group-by", "service"},
			"--group-by: unknown"},
		{"empty kv group", []string{"--dir", dir, "--agg", "count", "--group-by", "kv:"},
			"missing kv field"},
		{"group without agg", []string{"--dir", dir, "--group-by", "level"},
			"--group-by requires --agg"},
		{"top without agg", []string{"--dir", dir, "--top", "3"},
			"--top requires --agg"},
		{"negative top", []string{"--dir", dir, "--agg", "count", "--top", "-1"},
			"--top: must be >= 0"},
		{"top without group", []string{"--dir", dir, "--agg", "count", "--top", "2"},
			"--top requires --group-by"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runQueryString(t, tc.args, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("runQuery(%v) error = %v, want %q", tc.args, err, tc.want)
			}
		})
	}
}

func TestQueryAggregateCSVAndJSONArray(t *testing.T) {
	dir := groupFixture(t)
	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "sum", "--agg-field", "dur", "--format", "csv",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("csv rows = %d, want header + 1", len(records))
	}
	if got := records[0]; !equalStrings(got, aggCSVHeader) {
		t.Fatalf("csv header = %v, want %v", got, aggCSVHeader)
	}
	if got, want := records[1], []string{"sum", "dur", "", "", "600", "4", "4", "0"}; !equalStrings(got, want) {
		t.Fatalf("csv row = %v, want %v", got, want)
	}

	out, _, err = runQueryString(t, []string{
		"--dir", dir, "--agg", "count", "--group-by", "level", "--format", "json-array",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	var results []aggResult
	if err := json.Unmarshal([]byte(out), &results); err != nil {
		t.Fatalf("json-array %q: %v", out, err)
	}
	if len(results) != 3 || results[0].Group != "info" {
		t.Fatalf("json-array = %+v, want 3 sorted levels", results)
	}
}

func TestQueryEventCSVAndJSONArray(t *testing.T) {
	dir := groupFixture(t)
	out, _, err := runQueryString(t, []string{"--dir", dir, "--event", "http.request", "--format", "csv"}, "")
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("event csv rows = %d, want header + 2", len(records))
	}
	if got := records[0]; !equalStrings(got, eventCSVHeader) {
		t.Fatalf("event csv header = %v, want %v", got, eventCSVHeader)
	}
	if records[1][3] != "http.request" || records[1][2] != "info" {
		t.Fatalf("event csv row = %v", records[1])
	}
	var kv map[string]any
	if err := json.Unmarshal([]byte(records[1][7]), &kv); err != nil {
		t.Fatalf("csv kv %q: %v", records[1][7], err)
	}
	if kv["dur"] != float64(100) || kv["queue"] != "inbound" {
		t.Fatalf("csv kv = %v", kv)
	}

	out, _, err = runQueryString(t, []string{"--dir", dir, "--event", "db.query", "--format", "json-array"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	if err := json.Unmarshal([]byte(out), &events); err != nil {
		t.Fatalf("event json-array %q: %v", out, err)
	}
	if len(events) != 2 || events[0]["event"] != "db.query" {
		t.Fatalf("event json-array = %+v, want 2 db.query events", events)
	}
}
