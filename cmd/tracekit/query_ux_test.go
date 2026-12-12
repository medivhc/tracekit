package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func withParent(tsNS int64, level, event, kv string, trace, span, parent uint64) string {
	return fmt.Sprintf(
		`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x%x","span":"0x%x","parent":"0x%x","event":%q,"kv":{%s}}`,
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level, trace, span, parent, event, kv)
}

func runQueryString(t *testing.T, args []string, input string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := runQuery(args, strings.NewReader(input), &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestQueryTextFormat(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		withParent(1700000000123456789, "error", "queue.drop",
			`"len":7,"queue":"inbound","note":"a b"`, 0xab, 0xcd, 0xef),
		withParent(1700000001000000000, "info", "ping", ``, 1, 2, 0),
	)

	out, errOut, err := runQueryString(t, []string{"--dir", dir, "--format", "text"}, "")
	if err != nil {
		t.Fatalf("runQuery: %v (%s)", err, errOut)
	}
	want := "2023-11-14T22:13:20.123Z  ERROR  " + fmt.Sprintf("%-30s", "queue.drop") +
		"  trace=0xab span=0xcd parent=0xef\n" +
		"    len=7 note=\"a b\" queue=inbound\n" +
		"2023-11-14T22:13:21.000Z  INFO   " + fmt.Sprintf("%-30s", "ping") +
		"  trace=0x1 span=0x2\n"
	if out != want {
		t.Fatalf("text output:\n%q\nwant:\n%q", out, want)
	}
}

func TestQueryTextFormatWrapsLongKV(t *testing.T) {
	dir := t.TempDir()
	kv := `"a":"` + strings.Repeat("x", 60) + `","b":"` + strings.Repeat("y", 60) + `"`
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1700000000000000000, "info", "big", kv, 1, 2))

	out, _, err := runQueryString(t, []string{"--dir", dir, "--format", "text"}, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 3 {
		t.Fatalf("wrapped lines = %d, want 3 (header + 2 kv): %q", len(lines), out)
	}
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, textKVIndent) {
			t.Fatalf("kv line %q lacks indent", line)
		}
	}
}

func TestQueryTextFormatNoKV(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1700000000000000000, "warn", "solo", ``, 1, 2))
	out, _, err := runQueryString(t, []string{"--dir", dir, "--format", "text"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("events without kv should be one line: %q", out)
	}
	if !strings.Contains(out, "WARN   solo") {
		t.Fatalf("level/name not aligned: %q", out)
	}
}

func TestQueryDefaultFormatIsJSONL(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "a", `"n":1`, 1, 2),
		testLine(2000, "info", "b", `"n":2`, 1, 2),
	)
	out, _, err := runQueryString(t, []string{"--dir", dir}, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 2 {
		t.Fatalf("lines = %d: %q", len(lines), out)
	}
	for _, line := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("default output is not JSONL: %v (%q)", err, line)
		}
	}
	// "json" and "ndjson" are accepted aliases for pipelines that spell it
	// differently.
	for _, alias := range []string{"json", "ndjson"} {
		outAlias, _, err := runQueryString(t, []string{"--dir", dir, "--format", alias}, "")
		if err != nil {
			t.Fatalf("--format %s: %v", alias, err)
		}
		if outAlias != out {
			t.Fatalf("--format %s differs from jsonl:\n%q\n%q", alias, outAlias, out)
		}
	}
}

func TestQueryStdinFiltersAndLimit(t *testing.T) {
	input := strings.Join([]string{
		testLine(1000, "info", "keep.one", `"len":10,"queue":"inbound"`, 1, 2),
		testLine(2000, "warn", "keep.two", `"len":64,"queue":"inbound"`, 1, 3),
		testLine(3000, "info", "drop.three", `"len":1,"queue":"outbound"`, 1, 4),
		testLine(4000, "error", "keep.four", `"len":128,"queue":"inbound"`, 1, 5),
	}, "\n") // deliberately no trailing newline

	out, errOut, err := runQueryString(t, []string{
		"-", "--event", "keep.*", "--kv", "queue=inbound", "--kv", "len>=64",
		"--level", "warn", "--limit", "5",
	}, input)
	if err != nil {
		t.Fatalf("stdin query: %v (%s)", err, errOut)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 2 {
		t.Fatalf("matched = %d, want keep.two + keep.four: %q", len(lines), out)
	}
	if !strings.Contains(lines[0], `"event":"keep.two"`) || !strings.Contains(lines[1], `"event":"keep.four"`) {
		t.Fatalf("events = %v", lines)
	}

	// --limit applies to stdin too, and --file - is equivalent to "-".
	out, _, err = runQueryString(t, []string{"--file", "-", "--limit", "1"}, input)
	if err != nil {
		t.Fatal(err)
	}
	if got := nonEmptyLines(out); len(got) != 1 || !strings.Contains(got[0], `"event":"keep.one"`) {
		t.Fatalf("--file - --limit 1 = %v", got)
	}
}

func TestQueryStdinTimeWindow(t *testing.T) {
	input := strings.Join([]string{
		testLine(1_000_000_000, "info", "old", ``, 1, 1),
		testLine(2_000_000_000, "info", "mid", ``, 1, 1),
		testLine(3_000_000_000, "info", "new", ``, 1, 1),
	}, "\n")
	since := time.Unix(0, 1_500_000_000).UTC().Format(time.RFC3339Nano)
	until := time.Unix(0, 2_500_000_000).UTC().Format(time.RFC3339Nano)
	out, _, err := runQueryString(t, []string{"-", "--since", since, "--until", until}, input)
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"mid"`) {
		t.Fatalf("time window = %v, want mid", lines)
	}
}

func TestQueryStdinSkipBadAndPartialLine(t *testing.T) {
	input := "not json\n" + testLine(1000, "info", "ok", `"n":1`, 1, 2)
	_, _, err := runQueryString(t, []string{"-"}, input)
	if err == nil || !strings.Contains(err.Error(), "stdin:1") {
		t.Fatalf("bad line error = %v, want stdin:1", err)
	}

	out, _, err := runQueryString(t, []string{"-", "--skip-bad"}, input)
	if err != nil {
		t.Fatalf("--skip-bad: %v", err)
	}
	if lines := nonEmptyLines(out); len(lines) != 1 || !strings.Contains(lines[0], `"event":"ok"`) {
		t.Fatalf("--skip-bad output = %q", out)
	}

	out, _, err = runQueryString(t, []string{"-", "--skip-bad", "--format", "text"}, input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "INFO   ok") {
		t.Fatalf("stdin text output = %q", out)
	}
}

func TestQueryStdinCannotMixSources(t *testing.T) {
	dir := t.TempDir()
	seg := writeSeg(t, dir, "tracekit-1.ndjson", testLine(1, "info", "a", ``, 1, 1))
	cases := [][]string{
		{"-", "--dir", dir},
		{"-", seg},
		{"--file", "-", "--file", seg},
	}
	for _, args := range cases {
		if _, _, err := runQueryString(t, args, ""); err == nil || !strings.Contains(err.Error(), "only source") {
			t.Fatalf("runQuery(%v) error = %v, want only-source error", args, err)
		}
	}
}

func TestQueryEmptyDirIsValid(t *testing.T) {
	out, _, err := runQueryString(t, []string{"--dir", t.TempDir()}, "")
	if err != nil {
		t.Fatalf("empty dir: %v", err)
	}
	if out != "" {
		t.Fatalf("empty dir output = %q", out)
	}
}

func TestQueryTableFormat(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		withParent(1700000000123456789, "error", "queue.drop",
			`"len":7,"queue":"inbound","note":"a b"`, 0xab, 0xcd, 0xef),
		withParent(1700000001000000000, "info", "ping", ``, 1, 2, 0),
	)
	out, errOut, err := runQueryString(t, []string{"--dir", dir, "--format", "table"}, "")
	if err != nil {
		t.Fatalf("runQuery: %v (%s)", err, errOut)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 3 {
		t.Fatalf("table lines = %d, want header + 2 rows: %q", len(lines), out)
	}
	wantHeader := []string{"TIME", "LEVEL", "EVENT", "TRACE", "SPAN", "PARENT", "KV"}
	if got := splitColumns(lines[0]); !equalStrings(got, wantHeader) {
		t.Fatalf("table header = %v, want %v", got, wantHeader)
	}
	wantRow := []string{
		"2023-11-14T22:13:20.123Z", "ERROR", "queue.drop", "0xab", "0xcd", "0xef",
		`len=7 note="a b" queue=inbound`,
	}
	if got := splitColumns(lines[1]); !equalStrings(got, wantRow) {
		t.Fatalf("table row = %v, want %v", got, wantRow)
	}
	// Columns line up between the header and a row.
	for _, col := range []struct{ header, value string }{
		{"LEVEL", "ERROR"}, {"EVENT", "queue.drop"}, {"TRACE", "0xab"}, {"SPAN", "0xcd"}, {"PARENT", "0xef"},
	} {
		if hi, vi := strings.Index(lines[0], col.header), strings.Index(lines[1], col.value); hi != vi {
			t.Fatalf("%s header at %d, value at %d:\n%s\n%s", col.header, hi, vi, lines[0], lines[1])
		}
	}
	// A zero parent and empty kv leave the trailing cells blank.
	if !strings.HasPrefix(lines[2], "2023-11-14T22:13:21.000Z  INFO   ping") || !strings.HasSuffix(lines[2], "0x2") {
		t.Fatalf("row without parent/kv = %q", lines[2])
	}
	if strings.HasSuffix(lines[1], " ") {
		t.Fatalf("table row has trailing spaces: %q", lines[1])
	}
}

func TestQueryTableEmptyPrintsHeader(t *testing.T) {
	out, _, err := runQueryString(t, []string{"--dir", t.TempDir(), "--format", "table"}, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := nonEmptyLines(out)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "TIME") {
		t.Fatalf("empty table = %q, want header only", out)
	}
}

func splitColumns(line string) []string {
	return regexp.MustCompile(`\s{2,}`).Split(strings.TrimRight(line, " "), -1)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestQueryLogfmtFormat(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		withParent(1700000000123456789, "error", "queue.drop",
			`"len":7,"queue":"inbound","note":"a b"`, 0xab, 0xcd, 0xef),
		withParent(1700000001000000000, "info", "ping", ``, 1, 2, 0),
	)

	out, errOut, err := runQueryString(t, []string{"--dir", dir, "--format", "logfmt"}, "")
	if err != nil {
		t.Fatalf("runQuery: %v (%s)", err, errOut)
	}
	want := "ts=2023-11-14T22:13:20.123456789Z level=error event=queue.drop " +
		"trace=0xab span=0xcd parent=0xef len=7 note=\"a b\" queue=inbound\n" +
		"ts=2023-11-14T22:13:21Z level=info event=ping trace=0x1 span=0x2\n"
	if out != want {
		t.Fatalf("logfmt output:\n%q\nwant:\n%q", out, want)
	}
}

func TestQueryLogfmtTypeAndKeyQuoting(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1700000000000000000, "warn", "quoted event",
			`"a b":"x=y","ok":true,"n":null`, 1, 2))
	out, _, err := runQueryString(t, []string{"--dir", dir, "--format", "logfmt"}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "ts=2023-11-14T22:13:20Z level=warn event=\"quoted event\" " +
		"trace=0x1 span=0x2 \"a b\"=\"x=y\" n=null ok=true\n"
	if out != want {
		t.Fatalf("logfmt quoting:\n%q\nwant:\n%q", out, want)
	}
}

func TestQueryFormatValidation(t *testing.T) {
	if _, _, err := runQueryString(t, []string{"--format", "yaml"}, ""); err == nil {
		t.Fatal("--format yaml accepted, want error")
	} else if !strings.Contains(err.Error(), "jsonl") || !strings.Contains(err.Error(), "text") ||
		!strings.Contains(err.Error(), "table") || !strings.Contains(err.Error(), "logfmt") {
		t.Fatalf("format error = %v", err)
	}
}

func TestQueryStdinEmpty(t *testing.T) {
	out, _, err := runQueryString(t, []string{"-"}, "")
	if err != nil {
		t.Fatalf("empty stdin: %v", err)
	}
	if out != "" {
		t.Fatalf("empty stdin output = %q", out)
	}
}

func TestQueryHelpAndExamples(t *testing.T) {
	out, errOut, err := runQueryString(t, []string{"--help"}, "")
	if err != nil {
		t.Fatalf("--help returned error: %v", err)
	}
	for _, want := range []string{"Usage:", "Filters", "Examples:", "--format", "table", "logfmt", "--agg", "--agg-field", "--examples"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help missing %q:\n%s", want, out)
		}
	}
	if errOut != "" {
		t.Fatalf("help wrote stderr: %q", errOut)
	}

	out, errOut, err = runQueryString(t, []string{"--examples"}, "")
	if err != nil {
		t.Fatalf("--examples returned error: %v", err)
	}
	for _, want := range []string{"tracekit query examples", "--format text", "--format table", "--format logfmt", "--agg p95", "stdin"} {
		if !strings.Contains(out, want) {
			t.Fatalf("examples missing %q:\n%s", want, out)
		}
	}
	if errOut != "" {
		t.Fatalf("examples wrote stderr: %q", errOut)
	}
}

func TestQueryUnknownFlagSuggestion(t *testing.T) {
	out, errOut, err := runQueryString(t, []string{"--formt", "text"}, "")
	if err == nil {
		t.Fatal("unknown flag accepted")
	}
	for _, want := range []string{"unknown flag --formt", "did you mean --format?", "tracekit query --help"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err, want)
		}
	}
	if out != "" || errOut != "" {
		t.Fatalf("unknown flag wrote output: out=%q err=%q", out, errOut)
	}
}

func TestQueryActionableErrors(t *testing.T) {
	dir := t.TempDir()
	seg := writeSeg(t, dir, "tracekit-1.ndjson", testLine(1, "info", "a", ``, 1, 1))
	missing := filepath.Join(t.TempDir(), "missing.ndjson")
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"no source", nil, []string{"--dir", "--file"}},
		{"missing dir", []string{"--dir", filepath.Join(t.TempDir(), "nope")}, []string{"--dir", "no such file"}},
		{"dir is file", []string{"--dir", seg}, []string{"--dir", "not a directory"}},
		{"missing file", []string{"--file", missing}, []string{"--file", "no such file"}},
		{"bad glob", []string{"--dir", dir, "--event", "a["}, []string{"--event", "invalid glob"}},
		{"bad level", []string{"--dir", dir, "--level", "nope"}, []string{"unknown level", "error", "fatal"}},
		{"last and until", []string{"--dir", dir, "--last", "5m", "--until", "now"}, []string{"--last", "--until"}},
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
