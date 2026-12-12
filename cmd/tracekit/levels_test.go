package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestQueryExactLevelsFlag(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1, "debug", "debug.event", ``, 1, 1),
		testLine(2, "info", "info.event", ``, 1, 2),
		testLine(3, "warn", "warn.event", ``, 1, 3),
		testLine(4, "error", "error.event", ``, 1, 4),
		testLine(5, "fatal", "fatal.event", ``, 1, 5),
	)

	run := func(args ...string) []string {
		t.Helper()
		var out, errOut bytes.Buffer
		if err := runQuery(append([]string{"--dir", dir}, args...), strings.NewReader(""), &out, &errOut); err != nil {
			t.Fatalf("runQuery(%v): %v (%s)", args, err, errOut.String())
		}
		return eventNames(t, out.String())
	}

	if got, want := run("--levels", "warn,error"), []string{"warn.event", "error.event"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("--levels warn,error = %v, want %v", got, want)
	}
	// Repeatable form, aliases, and de-duplication.
	if got, want := run("--levels", "warning", "--levels", "err,warn"), []string{"warn.event", "error.event"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("repeatable --levels = %v, want %v", got, want)
	}
	// --level remains an inclusive lower bound; combining intersects.
	if got, want := run("--level", "error", "--levels", "warn,error"), []string{"error.event"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("--level + --levels = %v, want %v", got, want)
	}

	var out, errOut bytes.Buffer
	if err := runQuery([]string{"--dir", dir, "--levels", "loud"}, strings.NewReader(""), &out, &errOut); err == nil {
		t.Fatal("--levels loud should fail")
	} else if !strings.Contains(err.Error(), "--levels: unknown level") {
		t.Fatalf("--levels error = %q", err)
	}
}

func TestStatsExactLevelsFlag(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(1, "info", "info.event", ``, 1, 1),
		testLine(2, "warn", "warn.event", ``, 1, 2),
		testLine(3, "error", "error.event", ``, 1, 3),
		testLine(4, "fatal", "fatal.event", ``, 1, 4),
	)
	var out, errOut bytes.Buffer
	if err := runStats([]string{"--dir", dir, "--levels", "warn,error", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("runStats: %v (%s)", err, errOut.String())
	}
	var res statsResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode stats JSON: %v\n%s", err, out.String())
	}
	if res.Events != 2 {
		t.Fatalf("events = %d, want 2", res.Events)
	}
	if res.Levels["warn"] != 1 || res.Levels["error"] != 1 {
		t.Fatalf("levels = %v", res.Levels)
	}
	if _, ok := res.Levels["info"]; ok {
		t.Fatalf("info leaked into levels: %v", res.Levels)
	}
}

func eventNames(t *testing.T, output string) []string {
	t.Helper()
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Name string `json:"event"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("decode query line %q: %v", line, err)
		}
		names = append(names, ev.Name)
	}
	return names
}
