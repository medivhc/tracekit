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

func TestTailFollowsRenameRecreateRotation(t *testing.T) {
	dir := t.TempDir()
	pathA := writeSeg(t, dir, "tracekit-1.ndjson", testLine(1000, "info", "seed-a", ``, 1, 1))
	pathB := writeSeg(t, dir, "tracekit-2.ndjson", testLine(1000, "info", "seed-b", ``, 1, 2))

	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{"--dir", dir, "-n", "1", "--interval", "10ms"}, &out, io.Discard)
	}()
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"seed-b"`) })

	// Rename+recreate A with a file larger than the old offset: a size-only
	// check would seek into the middle of the new file and miss rotated-a1.
	if err := os.Rename(pathA, pathA+".1"); err != nil {
		t.Fatal(err)
	}
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(2000, "info", "rotated-a1", ``, 1, 3),
		testLine(2001, "info", "rotated-a2", ``, 1, 4),
		testLine(2002, "info", "rotated-a3", ``, 1, 5),
	)

	// Rename+recreate B with a file of exactly the old size: a size-only
	// check would see size == offset and never read it.
	if err := os.Rename(pathB, pathB+".1"); err != nil {
		t.Fatal(err)
	}
	writeSeg(t, dir, "tracekit-2.ndjson", testLine(1000, "info", "seed-c", ``, 1, 2))

	waitFor(t, 2*time.Second, func() bool {
		text := out.String()
		return strings.Contains(text, `"event":"rotated-a1"`) &&
			strings.Contains(text, `"event":"rotated-a2"`) &&
			strings.Contains(text, `"event":"rotated-a3"`) &&
			strings.Contains(text, `"event":"seed-c"`)
	})

	// Continued appends to the recreated file must follow from the new end.
	appendFile(t, filepath.Join(dir, "tracekit-1.ndjson"),
		testLine(3000, "warn", "rotated-after", ``, 1, 6))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"rotated-after"`) })

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
	lines := nonEmptyLines(out.String())
	seen := make(map[string]int)
	for _, line := range lines {
		for _, ev := range []string{"seed-b", "rotated-a1", "rotated-a2", "rotated-a3", "seed-c", "rotated-after"} {
			if strings.Contains(line, `"event":"`+ev+`"`) {
				seen[ev]++
			}
		}
	}
	for _, ev := range []string{"seed-b", "rotated-a1", "rotated-a2", "rotated-a3", "seed-c", "rotated-after"} {
		if seen[ev] != 1 {
			t.Fatalf("event %s seen %d times, want 1:\n%s", ev, seen[ev], out.String())
		}
	}
}

func TestTailFollowsCopyTruncateRegrow(t *testing.T) {
	dir := t.TempDir()
	path := writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "before-1", ``, 1, 1),
		testLine(1001, "info", "before-2", ``, 1, 2),
		testLine(1002, "info", "before-3", ``, 1, 3),
	)

	var out, errOut syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{"--dir", dir, "-n", "1", "--interval", "10ms"}, &out, &errOut)
	}()
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"before-3"`) })

	// Simulate logrotate copytruncate: same inode is truncated and rewritten
	// with more lines than the old offset, so both file identity and the
	// "size < offset" check would miss it.
	lines := make([]string, 0, 12)
	for i := 1; i <= 12; i++ {
		lines = append(lines, testLine(2000+int64(i), "warn", fmt.Sprintf("rewritten-%02d", i), fmt.Sprintf(`"n":%d`, i), 1, 4))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool {
		text := out.String()
		return strings.Contains(text, `"event":"rewritten-01"`) &&
			strings.Contains(text, `"event":"rewritten-12"`)
	})
	if !strings.Contains(errOut.String(), "rewritten in place, restarting at 0") {
		t.Fatalf("stderr missing rewrite warning: %q", errOut.String())
	}

	appendFile(t, path, testLine(3000, "error", "rewritten-after", ``, 1, 5))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), `"event":"rewritten-after"`) })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}

	seen := make(map[string]int)
	for _, line := range nonEmptyLines(out.String()) {
		for _, ev := range []string{"before-3", "rewritten-01", "rewritten-06", "rewritten-12", "rewritten-after"} {
			if strings.Contains(line, `"event":"`+ev+`"`) {
				seen[ev]++
			}
		}
	}
	for _, ev := range []string{"before-3", "rewritten-01", "rewritten-06", "rewritten-12", "rewritten-after"} {
		if seen[ev] != 1 {
			t.Fatalf("event %s seen %d times, want 1:\n%s", ev, seen[ev], out.String())
		}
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

func TestTailProjectJSONAndLevel(t *testing.T) {
	root := t.TempDir()
	writeSeg(t, filepath.Join(root, "platoon"), "tracekit-1.ndjson",
		testLine(1000, "info", "platoon.worker.start", `"worker":1`, 1, 1),
		testLine(2000, "warn", "platoon.task.retry", `"task":7`, 1, 2),
	)
	writeSeg(t, filepath.Join(root, "fwdstack"), "tracekit-1.ndjson",
		testLine(3000, "error", "net.drop", `"ifindex":3`, 2, 3),
	)

	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{
		"--dir", root, "--project", "platoon", "--level", "warn",
		"--json", "--follow=false", "-n", "10",
	}, &out, &errOut); err != nil {
		t.Fatalf("runTail: %v (%s)", err, errOut.String())
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 1 {
		t.Fatalf("lines = %d, want 1:\n%s", len(lines), out.String())
	}
	var got struct {
		Project string         `json:"project"`
		Event   string         `json:"event"`
		Level   string         `json:"level"`
		Version int            `json:"v"`
		KV      map[string]any `json:"kv"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("decode tail JSON: %v\n%s", err, lines[0])
	}
	if got.Project != "platoon" {
		t.Fatalf("project = %q, want platoon", got.Project)
	}
	if got.Event != "platoon.task.retry" || got.Level != "warn" || got.Version != 1 {
		t.Fatalf("unexpected event: %+v", got)
	}
	if v, ok := got.KV["task"].(float64); !ok || v != 7 {
		t.Fatalf("kv.task = %v, want 7", got.KV["task"])
	}
	if strings.Contains(out.String(), "net.drop") {
		t.Fatalf("fwdstack event leaked:\n%s", out.String())
	}
}

func TestTailProjectFiltersExplicitFiles(t *testing.T) {
	root := t.TempDir()
	keep := writeSeg(t, filepath.Join(root, "platoon"), "tracekit-1.ndjson",
		testLine(1000, "info", "platoon.keep", ``, 1, 1))
	drop := writeSeg(t, filepath.Join(root, "fwdstack"), "tracekit-1.ndjson",
		testLine(2000, "info", "fwdstack.drop", ``, 2, 2))

	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{
		"--file", keep, "--file", drop, "--project", "platoon",
		"--follow=false", "-n", "10",
	}, &out, &errOut); err != nil {
		t.Fatalf("runTail: %v (%s)", err, errOut.String())
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"platoon.keep"`) {
		t.Fatalf("unexpected lines: %v", lines)
	}
}

func TestTailProjectFollowsNewSegments(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "platoon")
	writeSeg(t, projectDir, "tracekit-1.ndjson",
		testLine(1000, "info", "platoon.ready", ``, 1, 1))

	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{
			"--dir", root, "--project", "platoon", "-n", "1", "--interval", "10ms",
		}, &out, io.Discard)
	}()
	// Wait for the initial scan before creating a new segment, otherwise the
	// file is treated as pre-existing and -n bounds the initial output.
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(out.String(), `"event":"platoon.ready"`)
	})
	writeSeg(t, projectDir, "tracekit-2.ndjson",
		testLine(2000, "info", "platoon.live", ``, 1, 2))
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(out.String(), `"event":"platoon.live"`)
	})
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

func TestTailProjectValidation(t *testing.T) {
	root := t.TempDir()
	for _, project := range []string{"../evil", "a/b", `a\\b`, ".hidden"} {
		var out, errOut bytes.Buffer
		err := runTailContext(context.Background(), []string{
			"--dir", root, "--project", project, "--follow=false", "-n", "0",
		}, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "invalid --project") {
			t.Fatalf("--project %q error = %v, want invalid project", project, err)
		}
	}
}

func TestTailJSONWithoutProject(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "root.event", `"n":1`, 1, 1))

	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{
		"--dir", dir, "--json", "--follow=false", "-n", "10",
	}, &out, &errOut); err != nil {
		t.Fatalf("runTail: %v (%s)", err, errOut.String())
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &got); err != nil {
		t.Fatalf("decode tail JSON: %v\n%s", err, out.String())
	}
	if _, ok := got["project"]; ok {
		t.Fatalf("project should be omitted without --project: %s", out.String())
	}
	if got["event"] != "root.event" || got["v"] != float64(1) {
		t.Fatalf("unexpected event: %v", got)
	}
}

func TestTailFormatsMatchQueryOutput(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "queue.enqueue", `"len":8`, 1, 1),
		testLine(2000, "warn", "queue.drop", `"len":64`, 1, 2),
	)
	for _, format := range []string{"jsonl", "text", "table", "logfmt"} {
		t.Run(format, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if err := runTailContext(context.Background(), []string{
				"--dir", dir, "--follow=false", "-n", "10", "--format", format,
			}, &out, &errOut); err != nil {
				t.Fatalf("tail --format %s: %v (%s)", format, err, errOut.String())
			}
			wantOut, wantErr, err := runQueryString(t, []string{"--dir", dir, "--format", format}, "")
			if err != nil {
				t.Fatalf("query --format %s: %v (%s)", format, err, wantErr)
			}
			if out.String() != wantOut {
				t.Fatalf("tail --format %s output differs from query:\ntail:\n%s\nquery:\n%s",
					format, out.String(), wantOut)
			}
		})
	}
}

func TestTailFormatValidationAndJSONCompatibility(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "e1", ``, 1, 1),
	)
	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(), []string{
		"--dir", dir, "--follow=false", "--format", "json-array",
	}, &out, &errOut); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("json-array tail error = %v, want unknown format", err)
	}
	if err := runTailContext(context.Background(), []string{
		"--dir", dir, "--follow=false", "--json", "--format", "logfmt",
	}, &out, &errOut); err == nil || !strings.Contains(err.Error(), "--json cannot be combined") {
		t.Fatalf("json+format error = %v", err)
	}
	if err := runTailContext(context.Background(), []string{
		"--dir", dir, "--follow=false", "-n", "1", "--json", "--format", "jsonl",
	}, &out, &errOut); err != nil {
		t.Fatalf("json + jsonl alias: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"e1"`) {
		t.Fatalf("json+jsonl output = %q", out.String())
	}
}

func TestTailFormatProjectAttributionAndAliases(t *testing.T) {
	root := t.TempDir()
	writeSeg(t, filepath.Join(root, "platoon"), "tracekit-1.ndjson",
		testLine(1000, "info", "platoon.ready", `"worker":1`, 1, 1),
	)
	writeSeg(t, filepath.Join(root, "fwdstack"), "tracekit-1.ndjson",
		testLine(2000, "error", "net.drop", ``, 2, 2),
	)
	for _, flag := range [][]string{
		{"--json"},
		{"--format", "jsonl"},
		{"--format", "JSON"},
	} {
		args := append([]string{
			"--dir", root, "--project", "platoon", "--follow=false", "-n", "10",
		}, flag...)
		var out, errOut bytes.Buffer
		if err := runTailContext(context.Background(), args, &out, &errOut); err != nil {
			t.Fatalf("tail %v: %v (%s)", flag, err, errOut.String())
		}
		lines := nonEmptyLines(out.String())
		if len(lines) != 1 {
			t.Fatalf("tail %v lines = %d, want 1:\n%s", flag, len(lines), out.String())
		}
		var got struct {
			Project string `json:"project"`
			Event   string `json:"event"`
		}
		if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
			t.Fatalf("tail %v decode: %v\n%s", flag, err, lines[0])
		}
		if got.Project != "platoon" || got.Event != "platoon.ready" {
			t.Fatalf("tail %v got %+v", flag, got)
		}
		if strings.Contains(out.String(), "net.drop") {
			t.Fatalf("tail %v leaked fwdstack event:\n%s", flag, out.String())
		}
	}
}

func TestTailExplicitRawPreservesLine(t *testing.T) {
	dir := t.TempDir()
	raw := `{"v":1,"ts":"2026-12-12T00:00:00.001Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"raw.keep","kv":{"x":1},"future":"kept"}`
	if err := os.WriteFile(filepath.Join(dir, "tracekit-1.ndjson"), []byte(raw+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--dir", dir, "--follow=false", "-n", "1"},
		{"--dir", dir, "--follow=false", "-n", "1", "--format", "raw"},
		{"--dir", dir, "--follow=false", "-n", "1", "--format", "RAW"},
	} {
		var out, errOut bytes.Buffer
		if err := runTailContext(context.Background(), args, &out, &errOut); err != nil {
			t.Fatalf("tail %v: %v (%s)", args, err, errOut.String())
		}
		if out.String() != raw+"\n" {
			t.Fatalf("tail %v output = %q, want original line + newline", args, out.String())
		}
	}
}

func TestTailFollowFormatTableWritesHeaderOnce(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1000, "info", "first", `"n":1`, 1, 1),
	)
	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx, []string{
			"--dir", dir, "--format", "table", "-n", "1", "--interval", "10ms",
		}, &out, io.Discard)
	}()
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), "first") })
	appendFile(t, filepath.Join(dir, "tracekit-1.ndjson"),
		testLine(2000, "warn", "appended", `"n":2`, 1, 2))
	waitFor(t, 2*time.Second, func() bool { return strings.Contains(out.String(), "appended") })
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTailContext: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop after cancel")
	}
	text := out.String()
	if got := strings.Count(text, "TIME"); got != 1 {
		t.Fatalf("table header count = %d, want 1:\n%s", got, text)
	}
	lines := nonEmptyLines(text)
	if len(lines) != 3 {
		t.Fatalf("table lines = %d, want header + 2 rows:\n%s", len(lines), text)
	}
	if !strings.Contains(lines[1], "first") || !strings.Contains(lines[2], "appended") {
		t.Fatalf("unexpected table rows:\n%s", text)
	}
}
