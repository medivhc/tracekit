package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func queryLines(t *testing.T, dir string, extra ...string) ([]string, string, error) {
	t.Helper()
	args := append([]string{"--dir", dir}, extra...)
	var out, errOut bytes.Buffer
	err := runQuery(args, strings.NewReader(""), &out, &errOut)
	return nonEmptyLines(out.String()), errOut.String(), err
}

func TestQueryTimeRangeAndLast(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(now.Add(-2*time.Minute).UnixNano(), "info", "old", ``, 1, 1),
		testLine(now.Add(-time.Minute).UnixNano(), "info", "mid", ``, 1, 2),
		testLine(now.Add(-30*time.Second).UnixNano(), "info", "new", ``, 1, 3),
	)

	since := now.Add(-90 * time.Second).UTC().Format(time.RFC3339Nano)
	lines, _, err := queryLines(t, dir, "--since", since)
	if err != nil {
		t.Fatalf("--since: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("--since lines = %d, want 2: %v", len(lines), lines)
	}

	until := now.Add(-90 * time.Second).UTC().Format(time.RFC3339Nano)
	lines, _, err = queryLines(t, dir, "--until", until)
	if err != nil {
		t.Fatalf("--until: %v", err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"old"`) {
		t.Fatalf("--until lines = %v, want old", lines)
	}

	lines, _, err = queryLines(t, dir, "--last", "45s")
	if err != nil {
		t.Fatalf("--last: %v", err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"new"`) {
		t.Fatalf("--last lines = %v, want new", lines)
	}

	lines, _, err = queryLines(t, dir, "--since", "5m")
	if err != nil {
		t.Fatalf("relative --since: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("relative --since lines = %d, want 3", len(lines))
	}

	if _, _, err := queryLines(t, dir, "--last", "1m", "--since", "5m"); err == nil {
		t.Fatal("--last with --since should fail")
	}
}

func TestQueryUnixEpochBound(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1_000_000_000, "info", "first", ``, 1, 1),
		testLine(2_000_000_000, "info", "second", ``, 1, 2),
	)

	// A bare 0 is Unix epoch, not "now". It should keep every event.
	lines, _, err := queryLines(t, dir, "--since", "0")
	if err != nil {
		t.Fatalf("--since 0: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("--since 0 lines = %d, want 2: %v", len(lines), lines)
	}

	// --until 0 is the epoch, so everything later is excluded.
	lines, _, err = queryLines(t, dir, "--until", "0")
	if err != nil {
		t.Fatalf("--until 0: %v", err)
	}
	if len(lines) != 0 {
		t.Fatalf("--until 0 lines = %v, want none", lines)
	}

	// A zero relative duration still means "now", distinct from the epoch.
	lines, _, err = queryLines(t, dir, "--since", "0s")
	if err != nil {
		t.Fatalf("--since 0s: %v", err)
	}
	if len(lines) != 0 {
		t.Fatalf("--since 0s lines = %v, want none", lines)
	}
}

func TestQueryKVOperators(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "error", "api", `"status":500,"path":"/api/x","ok":false,"dur":1500000`, 1, 1),
		testLine(2000, "info", "health", `"status":200,"path":"/healthz","ok":true,"dur":100000`, 1, 2),
		testLine(3000, "error", "api", `"status":503,"path":"/api/y"`, 1, 3),
		testLine(4000, "info", "bare", ``, 1, 4),
	)

	tests := []struct {
		name  string
		args  []string
		want  int
		event string
	}{
		{"gte", []string{"--kv", "status>=500"}, 2, ""},
		{"lt", []string{"--kv", "status<300"}, 1, ""},
		{"double-equals", []string{"--kv", "status==500"}, 1, ""},
		{"substring", []string{"--kv", "path~health"}, 1, ""},
		{"bool", []string{"--kv", "ok=false"}, 1, ""},
		{"not-equal-missing", []string{"--kv", "ok!=true"}, 3, ""},
		{"exists", []string{"--kv", "ok"}, 2, ""},
		{"not-exists", []string{"--kv", "!ok"}, 2, ""},
		{"duration", []string{"--kv", "dur>=1ms"}, 1, ""},
		{"order-nonnumeric", []string{"--kv", "path>a"}, 0, ""},
		{"and", []string{"--kv", "status>=500", "--kv", "path~api"}, 2, ""},
		{"event+field", []string{"--kv", "status>=500", "--event", "api"}, 2, "api"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lines, _, err := queryLines(t, dir, tc.args...)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if len(lines) != tc.want {
				t.Fatalf("lines = %d, want %d: %v", len(lines), tc.want, lines)
			}
			if tc.event != "" {
				for _, line := range lines {
					if !strings.Contains(line, `"event":"`+tc.event+`"`) {
						t.Fatalf("unexpected event: %s", line)
					}
				}
			}
		})
	}

	if _, _, err := queryLines(t, dir, "--kv", "=broken"); err == nil {
		t.Fatal("empty key should fail")
	}
	if _, _, err := queryLines(t, dir, "--kv", "path~"); err == nil {
		t.Fatal("empty substring should fail")
	}
}

func TestParseKVFilter(t *testing.T) {
	tests := []struct {
		in, key, val, op string
	}{
		{"k=v", "k", "v", ""},
		{"k==v", "k", "v", ""},
		{"k!=v", "k", "v", "!="},
		{"k~sub", "k", "sub", "~"},
		{"k!~sub", "k", "sub", "!~"},
		{"k>=5", "k", "5", ">="},
		{"k<5", "k", "5", "<"},
		{"k", "k", "", "exists"},
		{"!k", "k", "", "!exists"},
		{"path=/a>b", "path", "/a>b", ""},
	}
	for _, tc := range tests {
		got, err := parseKVFilter(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if got.Key != tc.key || got.Value != tc.val || got.Op != tc.op {
			t.Fatalf("%q = %+v, want key=%q val=%q op=%q", tc.in, got, tc.key, tc.val, tc.op)
		}
	}
}

func TestQueryEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tracekit-empty.ndjson")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	lines, _, err := queryLines(t, dir)
	if err != nil {
		t.Fatalf("empty file: %v", err)
	}
	if len(lines) != 0 {
		t.Fatalf("lines = %d, want 0", len(lines))
	}
}

func TestQueryCorruptLineAndSkipBad(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "good1", ``, 1, 1),
		`{"v":1,"event":`,
		testLine(3000, "info", "good2", ``, 1, 3),
	)

	lines, _, err := queryLines(t, dir)
	if err == nil {
		t.Fatalf("corrupt line should fail, got %d lines", len(lines))
	}
	if !strings.Contains(err.Error(), "tracekit-1.ndjson:2:") {
		t.Fatalf("error lacks file:line: %v", err)
	}

	lines, _, err = queryLines(t, dir, "--skip-bad")
	if err != nil {
		t.Fatalf("--skip-bad: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("--skip-bad lines = %d, want 2", len(lines))
	}
}

func TestQueryPartialTrailingLine(t *testing.T) {
	dir := t.TempDir()
	good := testLine(1000, "info", "good", ``, 1, 1)
	path := filepath.Join(dir, "tracekit-live.ndjson")
	if err := os.WriteFile(path, []byte(good+"\n"+`{"v":1,"event":"wri`), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, _, err := queryLines(t, dir)
	if err != nil {
		t.Fatalf("partial trailing line: %v", err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"good"`) {
		t.Fatalf("lines = %v, want only good", lines)
	}
}

func TestQueryOversizedLine(t *testing.T) {
	dir := t.TempDir()
	huge := testLine(1000, "info", "huge", fmt.Sprintf(`"blob":%q`, strings.Repeat("x", 9<<20)), 1, 1)
	writeSeg(t, dir, "tracekit-1.ndjson", huge)

	_, _, err := queryLines(t, dir)
	if err == nil {
		t.Fatal("oversized line should fail")
	}
	if !strings.Contains(err.Error(), "line too long") || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("unexpected oversized error: %v", err)
	}

	lines, _, err := queryLines(t, dir, "--skip-bad")
	if err != nil {
		t.Fatalf("--skip-bad oversized: %v", err)
	}
	if len(lines) != 0 {
		t.Fatalf("--skip-bad oversized lines = %d, want 0", len(lines))
	}
}

func TestTailShorthandNoFollow(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson", testLine(1000, "info", "one", ``, 1, 1))
	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "-f=false", "-n", "1"}, &out, &errOut); err != nil {
		t.Fatalf("tail -f=false: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"one"`) {
		t.Fatalf("missing output: %s", out.String())
	}
	out.Reset()
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--last", "5m", "--follow=false"}, &out, &errOut); err != nil {
		t.Fatalf("tail --last snapshot: %v (%s)", err, errOut.String())
	}
	if got := nonEmptyLines(out.String()); len(got) != 0 {
		t.Fatalf("tail --last 5m included 1970 fixture event: %v", got)
	}
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--last", "5m", "--since", "1h", "--follow=false"}, &out, &errOut); err == nil ||
		!strings.Contains(err.Error(), "--last cannot be combined") {
		t.Fatalf("tail --last with --since = %v, want conflict error", err)
	}
}

func TestTailOversizedLineIsSkipped(t *testing.T) {
	dir := t.TempDir()
	huge := testLine(1000, "info", "huge", fmt.Sprintf(`"blob":%q`, strings.Repeat("x", 9<<20)), 1, 1)
	writeSeg(t, dir, "tracekit-1.ndjson",
		huge,
		testLine(2000, "info", "after", ``, 1, 2),
	)
	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--follow=false", "-n", "10"}, &out, &errOut); err != nil {
		t.Fatalf("tail: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"after"`) {
		t.Fatalf("valid line after oversized missing: %s", out.String())
	}
	if !strings.Contains(errOut.String(), "skipped") {
		t.Fatalf("missing oversized diagnostic: %s", errOut.String())
	}
}

func TestTailConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	seed := testLine(time.Now().Add(-time.Second).UnixNano(), "info", "seed", ``, 1, 1)
	writeSeg(t, dir, "tracekit-1.ndjson", seed)

	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{"--dir", dir, "-n", "1", "--interval", "5ms"}, &out, io.Discard)
	}()
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"seed"`) })

	path := filepath.Join(dir, "tracekit-1.ndjson")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	const n = 100
	for i := 0; i < n; i++ {
		line := testLine(time.Now().UnixNano(), "info", "e", fmt.Sprintf(`"i":%d`, i), 1, uint64(i+2))
		if i%10 == 0 && len(line) > 30 {
			// Deliberately split a write so tail sees a partial line.
			half := len(line) / 2
			if _, err := f.WriteString(line[:half]); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
			if _, err := f.WriteString(line[half:] + "\n"); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := f.WriteString(line + "\n"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	waitFor(t, 5*time.Second, func() bool {
		seen := map[string]bool{}
		for _, line := range nonEmptyLines(out.String()) {
			if !strings.Contains(line, `"event":"e"`) {
				continue
			}
			seen[line] = true
		}
		return len(seen) == n
	})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("tail: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop")
	}

	seen := map[string]bool{}
	for _, line := range nonEmptyLines(out.String()) {
		if !strings.Contains(line, `"event":"e"`) {
			continue
		}
		if seen[line] {
			t.Fatalf("duplicate line: %s", line)
		}
		seen[line] = true
	}
	if len(seen) != n {
		t.Fatalf("unique lines = %d, want %d", len(seen), n)
	}
}
