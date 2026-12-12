package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// The CLI half of the shared contract matrix. It deliberately drives the real
// flag parser and scanner (not just parseKVFilter) so grammar, time handling
// and boundary behavior stay aligned with the Go SDK and Python SDK.
type cliContractMatrix struct {
	Version        int                    `json:"version"`
	Events         []cliContractEvent     `json:"events"`
	FieldOperators []cliContractFieldCase `json:"field_operators"`
	EventPatterns  []cliContractPattern   `json:"event_patterns"`
	Levels         []cliContractLevel     `json:"levels"`
}

type cliContractEvent struct {
	ID     string         `json:"id"`
	Event  string         `json:"event"`
	Level  string         `json:"level"`
	Trace  string         `json:"trace"`
	Span   string         `json:"span"`
	Parent string         `json:"parent"`
	TSNS   int64          `json:"ts_ns"`
	KV     map[string]any `json:"kv"`
}

type cliContractFieldCase struct {
	ID      string   `json:"id"`
	Filters []string `json:"filters"`
	Want    []string `json:"want"`
}

type cliContractPattern struct {
	Filter string   `json:"filter"`
	Want   []string `json:"want"`
}

type cliContractLevel struct {
	Input string `json:"input"`
	Wire  string `json:"wire"`
}

func loadCLIContractMatrix(t *testing.T) cliContractMatrix {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contract-matrix.json"))
	if err != nil {
		t.Fatalf("read contract matrix: %v", err)
	}
	var m cliContractMatrix
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode contract matrix: %v", err)
	}
	if m.Version != 1 || len(m.Events) == 0 {
		t.Fatalf("unexpected contract matrix: version=%d events=%d", m.Version, len(m.Events))
	}
	return m
}

func writeCLIContractMatrix(t *testing.T, m cliContractMatrix) string {
	t.Helper()
	dir := t.TempDir()
	var lines []string
	for _, ev := range m.Events {
		line, err := json.Marshal(map[string]any{
			"v":      1,
			"ts":     time.Unix(0, ev.TSNS).UTC().Format(time.RFC3339Nano),
			"ts_ns":  ev.TSNS,
			"level":  ev.Level,
			"trace":  ev.Trace,
			"span":   ev.Span,
			"parent": ev.Parent,
			"event":  ev.Event,
			"kv":     ev.KV,
		})
		if err != nil {
			t.Fatalf("marshal %s: %v", ev.ID, err)
		}
		lines = append(lines, string(line))
	}
	writeSeg(t, dir, "contract.ndjson", lines...)
	return dir
}

func cliEventIDs(t *testing.T, out string, byTS map[int64]string) []string {
	t.Helper()
	var ids []string
	for _, line := range nonEmptyLines(out) {
		var ev struct {
			TSNS int64 `json:"ts_ns"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("decode output %q: %v", line, err)
		}
		id, ok := byTS[ev.TSNS]
		if !ok {
			t.Fatalf("output event ts_ns=%d is not in the matrix", ev.TSNS)
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func sameStrings(a, b []string) bool {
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

func TestCLIContractFieldOperators(t *testing.T) {
	m := loadCLIContractMatrix(t)
	dir := writeCLIContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}

	for _, tc := range m.FieldOperators {
		t.Run(tc.ID, func(t *testing.T) {
			args := []string{"--dir", dir}
			for _, filter := range tc.Filters {
				args = append(args, "--kv", filter)
			}
			out, errOut, err := runQueryString(t, args, "")
			if err != nil {
				t.Fatalf("runQuery(%v): %v (%s)", args, err, errOut)
			}
			got := cliEventIDs(t, out, byTS)
			want := sortedCopy(tc.Want)
			if !sameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.ID, got, want)
			}
		})
	}
}

func TestCLIContractEventPatterns(t *testing.T) {
	m := loadCLIContractMatrix(t)
	dir := writeCLIContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}
	for _, tc := range m.EventPatterns {
		t.Run(tc.Filter, func(t *testing.T) {
			out, errOut, err := runQueryString(t, []string{"--dir", dir, "--event", tc.Filter}, "")
			if err != nil {
				t.Fatalf("runQuery: %v (%s)", err, errOut)
			}
			got := cliEventIDs(t, out, byTS)
			want := sortedCopy(tc.Want)
			if !sameStrings(got, want) {
				t.Fatalf("%s: got %v, want %v", tc.Filter, got, want)
			}
		})
	}
}

func TestCLIContractLevelAliases(t *testing.T) {
	m := loadCLIContractMatrix(t)
	dir := writeCLIContractMatrix(t, m)
	byTS := make(map[int64]string, len(m.Events))
	ranks := make(map[string]int)
	for i, name := range []string{"trace", "debug", "info", "warn", "error", "fatal"} {
		ranks[name] = i
	}
	for _, ev := range m.Events {
		byTS[ev.TSNS] = ev.ID
	}
	for _, tc := range m.Levels {
		t.Run(tc.Input, func(t *testing.T) {
			out, errOut, err := runQueryString(t, []string{"--dir", dir, "--level", tc.Input}, "")
			if tc.Wire == "" {
				if err == nil || !strings.Contains(err.Error(), "unknown level") {
					t.Fatalf("--level %q error = %v, want unknown level", tc.Input, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("--level %q: %v (%s)", tc.Input, err, errOut)
			}
			min := ranks[tc.Wire]
			var want []string
			for _, ev := range m.Events {
				if ranks[ev.Level] >= min {
					want = append(want, ev.ID)
				}
			}
			got := cliEventIDs(t, out, byTS)
			if !sameStrings(got, sortedCopy(want)) {
				t.Fatalf("--level %q: got %v, want %v", tc.Input, got, sortedCopy(want))
			}
		})
	}
}

func TestCLIContractRelativeTime(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSeg(t, dir, "clock.ndjson",
		testLine(now.Add(-2*time.Minute).UnixNano(), "info", "old", ``, 1, 1),
		testLine(now.Add(-time.Minute).UnixNano(), "info", "mid", ``, 1, 2),
		testLine(now.Add(-30*time.Second).UnixNano(), "info", "new", ``, 1, 3),
	)
	count := func(args ...string) int {
		t.Helper()
		out, errOut, err := runQueryString(t, append([]string{"--dir", dir}, args...), "")
		if err != nil {
			t.Fatalf("runQuery(%v): %v (%s)", args, err, errOut)
		}
		return len(nonEmptyLines(out))
	}

	if got := count("--since", "5m"); got != 3 {
		t.Fatalf("--since 5m = %d, want 3", got)
	}
	if got := count("--since", "90s"); got != 2 {
		t.Fatalf("--since 90s = %d, want 2", got)
	}
	if got := count("--until", "90s"); got != 1 {
		t.Fatalf("--until 90s = %d, want 1", got)
	}
	if got := count("--last", "45s"); got != 1 {
		t.Fatalf("--last 45s = %d, want 1", got)
	}
	if got := count("--last", "1.5"); got != 0 {
		t.Fatalf("--last 1.5 = %d, want 0 (bare seconds, 1.5s window)", got)
	}
	if got := count("--last", "1h30m"); got != 3 {
		t.Fatalf("--last 1h30m = %d, want 3", got)
	}
	if got := count("--since", "0"); got != 3 {
		t.Fatalf("--since 0 = %d, want 3 (Unix epoch)", got)
	}

	// Keyword parsing is checked directly to avoid a midnight flake.
	today, err := parseCLITime("today")
	if err != nil {
		t.Fatalf("parseCLITime(today): %v", err)
	}
	if today.Hour() != 0 || today.Minute() != 0 || today.Second() != 0 || today.Nanosecond() != 0 {
		t.Fatalf("today = %v, want midnight", today)
	}
	yesterday, err := parseCLITime("yesterday")
	if err != nil {
		t.Fatalf("parseCLITime(yesterday): %v", err)
	}
	if yesterday.AddDate(0, 0, 1).Format("2006-01-02") != today.Format("2006-01-02") {
		t.Fatalf("yesterday = %v, want one day before %v", yesterday, today)
	}
	nowParsed, err := parseCLITime("now")
	if err != nil {
		t.Fatalf("parseCLITime(now): %v", err)
	}
	if d := time.Since(nowParsed); d < 0 || d > time.Second {
		t.Fatalf("now = %v, want within 1s of current time", nowParsed)
	}
	if _, err := parseAgo("1h30m"); err != nil {
		t.Fatalf("parseAgo(1h30m): %v", err)
	}
	if _, err := parseAgo("1.5"); err != nil {
		t.Fatalf("parseAgo(1.5): %v", err)
	}
}

func TestCLIContractErrorSemantics(t *testing.T) {
	dir := t.TempDir()
	seg := writeSeg(t, dir, "contract.ndjson", testLine(1000, "info", "e", ``, 1, 1))
	base := []string{"--dir", dir}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"invalid-level", append(base, "--level", "loud"), "unknown level"},
		{"invalid-glob", append(base, "--event", "["), "invalid glob"},
		{"invalid-id", append(base, "--trace", "not-an-id"), "--trace:"},
		{"missing-dir", []string{"--dir", filepath.Join(dir, "missing")}, "--dir"},
		{"dir-is-file", []string{"--dir", seg}, "not a directory"},
		{"missing-file", []string{"--file", filepath.Join(dir, "missing.ndjson")}, "--file"},
		{"no-source", []string{"--event", "e"}, "provide --dir DIR or --file FILE"},
		{"stdin-mixed", []string{"-", "--dir", dir}, "only source"},
		{"empty-kv-key", append(base, "--kv", "=x"), "missing key"},
		{"empty-substring", append(base, "--kv", "k~"), "substring filter needs a value"},
		{"unknown-flag", []string{"--evnt", "x"}, "unknown flag --evnt"},
		{"missing-flag-value", []string{"--dir"}, "needs a value"},
		{"last-conflict", append(base, "--last", "1m", "--since", "5m"), "cannot be combined"},
		{"negative-since", append(base, "--since=-5m"), "must be positive"},
		{"negative-last", append(base, "--last=-1m"), "must be positive"},
		{"bad-format", append(base, "--format", "yaml"), "--format: unknown"},
		{"bad-agg", append(base, "--agg", "median"), "--agg: unknown"},
		{"agg-field-without-agg", append(base, "--agg-field", "dur"), "--agg-field requires --agg"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runQueryString(t, tc.args, "")
			if err == nil {
				t.Fatalf("runQuery(%v) = nil error, want %q", tc.args, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("runQuery(%v) error = %q, want %q", tc.args, err, tc.want)
			}
		})
	}
}

func contractMaxLine(contentLen int) string {
	prefix := `{"v":1,"ts_ns":1,"level":"info","trace":"0x1","span":"0x1","parent":"0","event":"max","kv":{"blob":"`
	suffix := `"}}`
	return prefix + strings.Repeat("x", contentLen-len(prefix)-len(suffix)) + suffix
}

func TestCLIContractStreamingBoundaries(t *testing.T) {
	const maxLine = 8 << 20
	good := testLine(1700000000000000000, "info", "good", `"n":1`, 1, 1)
	next := testLine(1700000000000000001, "info", "next", `"n":2`, 1, 2)

	t.Run("partial-file-line-ignored", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "contract.ndjson")
		// The trailing event is valid JSON but not newline-terminated, so it
		// may still be in flight. File scanning must ignore it.
		if err := os.WriteFile(path, []byte(good+"\n"+next), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runQueryString(t, []string{"--dir", dir}, "")
		if err != nil {
			t.Fatalf("partial file line: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 1 || !strings.Contains(lines[0], `"event":"good"`) {
			t.Fatalf("partial file line output = %v, want only good", lines)
		}
	})

	t.Run("crlf-and-blank-lines", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "contract.ndjson")
		if err := os.WriteFile(path, []byte("\n"+good+"\r\n\r\n"+next+"\r\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runQueryString(t, []string{"--dir", dir}, "")
		if err != nil {
			t.Fatalf("crlf: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 2 {
			t.Fatalf("crlf output = %d lines, want 2", len(lines))
		}
	})

	t.Run("malformed-file-line", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "contract.ndjson")
		if err := os.WriteFile(path, []byte(good+"\nnot json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := runQueryString(t, []string{"--dir", dir}, "")
		if err == nil || !strings.Contains(err.Error(), "contract.ndjson:2:") {
			t.Fatalf("malformed error = %v, want contract.ndjson:2", err)
		}
		out, _, err := runQueryString(t, []string{"--dir", dir, "--skip-bad"}, "")
		if err != nil {
			t.Fatalf("--skip-bad: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 1 {
			t.Fatalf("--skip-bad output = %d lines, want 1", len(lines))
		}
	})

	t.Run("line-limit-includes-newline", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "contract.ndjson")
		// maxLine bytes including '\n' is accepted; one more byte is not.
		if err := os.WriteFile(path, []byte(contractMaxLine(maxLine-1)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, err := runQueryString(t, []string{"--dir", dir}, "")
		if err != nil {
			t.Fatalf("line at limit: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 1 {
			t.Fatalf("line at limit output = %d lines, want 1", len(lines))
		}
		if err := os.WriteFile(path, []byte(contractMaxLine(maxLine)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err = runQueryString(t, []string{"--dir", dir}, "")
		if err == nil || !strings.Contains(err.Error(), "line too long") || !strings.Contains(err.Error(), "8388608") {
			t.Fatalf("over-limit error = %v, want line too long (8388608 bytes)", err)
		}
		out, _, err = runQueryString(t, []string{"--dir", dir, "--skip-bad"}, "")
		if err != nil {
			t.Fatalf("--skip-bad over limit: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 0 {
			t.Fatalf("--skip-bad over-limit output = %d lines, want 0", len(lines))
		}
	})

	t.Run("stdin-final-line-decoded", func(t *testing.T) {
		out, _, err := runQueryString(t, []string{"-"}, good+"\n"+next)
		if err != nil {
			t.Fatalf("stdin final line: %v", err)
		}
		if lines := nonEmptyLines(out); len(lines) != 2 {
			t.Fatalf("stdin final line output = %d lines, want 2", len(lines))
		}
	})

	t.Run("stdin-malformed-line", func(t *testing.T) {
		_, _, err := runQueryString(t, []string{"-"}, "not json\n"+good)
		if err == nil || !strings.Contains(err.Error(), "stdin:1") {
			t.Fatalf("stdin malformed error = %v, want stdin:1", err)
		}
	})

	t.Run("stdin-oversized-line", func(t *testing.T) {
		huge := strings.Repeat("x", 9<<20)
		_, _, err := runQueryString(t, []string{"-"}, huge)
		if err == nil || !strings.Contains(err.Error(), "line exceeds") || !strings.Contains(err.Error(), fmt.Sprint(maxStdinLineBytes)) {
			t.Fatalf("stdin oversized error = %v, want line exceeds %d", err, maxStdinLineBytes)
		}
	})
}
