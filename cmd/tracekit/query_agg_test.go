package main

import (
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
		{"p95", 300},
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

func TestQueryAggregateNearestRankP95(t *testing.T) {
	dir := t.TempDir()
	lines := make([]string, 0, 100)
	for i := 1; i <= 100; i++ {
		lines = append(lines, testLine(int64(i), "info", "latency",
			fmt.Sprintf(`"dur":%d`, i), 1, uint64(i)))
	}
	writeSeg(t, dir, "tracekit-1.ndjson", lines...)

	out, _, err := runQueryString(t, []string{
		"--dir", dir, "--agg", "p95", "--agg-field", "dur",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	res := decodeAgg(t, out)
	if res.Value != 95 {
		t.Fatalf("p95 = %v, want nearest rank 95", res.Value)
	}
	if res.Samples != 100 {
		t.Fatalf("samples = %d, want 100", res.Samples)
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
		{"unknown mode", []string{"--dir", dir, "--agg", "median"}, []string{"--agg", "median", "sum", "avg", "p95"}},
		{"empty field", []string{"--dir", dir, "--agg", "sum", "--agg-field", ""}, []string{"--agg-field", "empty"}},
		{"field without agg", []string{"--dir", dir, "--agg-field", "wait"}, []string{"--agg-field", "--agg"}},
		{"explicit default field without agg", []string{"--dir", dir, "--agg-field", "dur"}, []string{"--agg-field", "--agg"}},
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
