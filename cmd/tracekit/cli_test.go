package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testLine(tsNS int64, level, event, kv string, trace, span uint64) string {
	return fmt.Sprintf(`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x%x","span":"0x%x","parent":"0","event":%q,"kv":{%s}}`,
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level, trace, span, event, kv)
}

func writeSeg(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStatsJSON(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "http.request", `"path":"/a"`, 1, 10),
		testLine(2000, "warn", "http.request", `"path":"/b"`, 1, 11),
		testLine(3000, "error", "queue.drop", `"len":7`, 2, 12),
		testLine(4000, "info", "queue.drop", `"len":8,"big":"x"`, 2, 13),
	)
	// Mark the last event as truncated.
	data, err := os.ReadFile(filepath.Join(dir, "tracekit-1.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.Replace(data, []byte(`"event":"queue.drop","kv":{"len":8,"big":"x"}`),
		[]byte(`"event":"queue.drop","kv":{"len":8,"big":"x"},"trunc_kv":true`), 1)
	if err := os.WriteFile(filepath.Join(dir, "tracekit-1.ndjson"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--json"}, &out, &errOut); err != nil {
		t.Fatalf("runStats: %v (%s)", err, errOut.String())
	}
	var res statsResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode stats JSON: %v\n%s", err, out.String())
	}
	if res.Events != 4 {
		t.Fatalf("events = %d, want 4", res.Events)
	}
	if res.Segments != 1 {
		t.Fatalf("segments = %d, want 1", res.Segments)
	}
	if res.Levels["info"] != 2 || res.Levels["warn"] != 1 || res.Levels["error"] != 1 {
		t.Fatalf("levels = %v", res.Levels)
	}
	if res.EventsByName["http.request"] != 2 || res.EventsByName["queue.drop"] != 2 {
		t.Fatalf("events_by_name = %v", res.EventsByName)
	}
	if res.Truncated != 1 {
		t.Fatalf("truncated = %d, want 1", res.Truncated)
	}
	if res.FromNS != 1000 || res.ToNS != 4000 {
		t.Fatalf("range = %d..%d, want 1000..4000", res.FromNS, res.ToNS)
	}
}

func TestStatsFiltersAndGroups(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "a", `"k":"v"`, 7, 20),
		testLine(2000, "debug", "a", `"k":"v"`, 7, 21),
		testLine(3000, "warn", "b", `"k":"other"`, 8, 22),
	)

	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--level", "info", "--by", "span", "--top", "1"}, &out, &errOut); err != nil {
		t.Fatalf("runStats: %v (%s)", err, errOut.String())
	}
	got := out.String()
	if !strings.Contains(got, "events\t2") {
		t.Fatalf("filtered events missing:\n%s", got)
	}
	if !strings.Contains(got, "span\t0x") {
		t.Fatalf("span group missing:\n%s", got)
	}
	// debug is below --level info, so the 0x15 span must not appear.
	if strings.Contains(got, "0x15=") {
		t.Fatalf("debug span leaked into groups:\n%s", got)
	}
}

func TestTailInitialLines(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "e1", ``, 1, 1),
		testLine(2000, "warn", "e2", ``, 1, 2),
		testLine(3000, "info", "e3", ``, 1, 3),
	)
	writeSeg(t, dir, "tracekit-2.ndjson",
		testLine(4000, "error", "e4", ``, 1, 4),
	)

	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--follow=false", "-n", "2"}, &out, &errOut); err != nil {
		t.Fatalf("runTail: %v (%s)", err, errOut.String())
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"event":"e3"`) || !strings.Contains(lines[1], `"event":"e4"`) {
		t.Fatalf("unexpected tail lines: %v", lines)
	}
}

func TestTailFilters(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "keep", ``, 1, 1),
		testLine(2000, "debug", "drop", ``, 1, 2),
		testLine(3000, "error", "keep", ``, 1, 3),
	)
	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "--follow=false", "-n", "10", "--level", "warn", "--event", "keep"}, &out, &errOut); err != nil {
		t.Fatalf("runTail: %v", err)
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"keep"`) || !strings.Contains(lines[0], `"level":"error"`) {
		t.Fatalf("unexpected filtered tail: %v", lines)
	}
}

func TestTailFollowsRotation(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "traces")
	writeSeg(t, dir, "tracekit-1.ndjson", testLine(1000, "info", "first", ``, 1, 1))

	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{"--dir", dir, "-n", "1", "--interval", "10ms"}, &out, io.Discard)
	}()

	// Initial scan (including the existing line) must finish before appends.
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"first"`) })

	appendFile(t, filepath.Join(dir, "tracekit-1.ndjson"), testLine(1500, "info", "appended", ``, 1, 3))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"appended"`) })

	writeSeg(t, dir, "tracekit-2.ndjson", testLine(2000, "warn", "rotated", ``, 1, 2))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"rotated"`) })

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
}

func appendFile(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
