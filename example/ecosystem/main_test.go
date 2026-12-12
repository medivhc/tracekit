package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestEcosystemGoAndPythonShareSchema(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	root := t.TempDir()
	if err := run(root, python, false); err != nil {
		t.Fatalf("run: %v", err)
	}

	gateway := queryDir(t, filepath.Join(root, "gateway"))
	worker := queryDir(t, filepath.Join(root, "worker"))
	requireNames(t, "gateway", gateway,
		"trace.start", "http.request", "db.query", "http.response", "trace.stop")
	requireNames(t, "worker", worker,
		"trace.start", "job.claim", "job.done", "trace.stop")

	assertStartMeta(t, "gateway", gateway, "go")
	assertStartMeta(t, "worker", worker, "python")
	// The process root span emits span.start but no span.end; trace.stop marks
	// process exit. Both examples therefore have exactly one open span. This
	// also keeps the counts printed in README.md honest.
	assertOpenRootSpan(t, "gateway", gateway)
	assertOpenRootSpan(t, "worker", worker)

	for _, tc := range []struct {
		project string
		events  []tracekit.Event
	}{
		{"gateway", gateway},
		{"worker", worker},
	} {
		for _, ev := range tc.events {
			if ev.Version != 1 {
				t.Fatalf("%s/%s schema v=%d, want 1", tc.project, ev.Name, ev.Version)
			}
			if ev.TraceID == 0 || ev.SpanID == 0 {
				t.Fatalf("%s/%s has zero trace/span", tc.project, ev.Name)
			}
		}
	}

	// One request in the gateway is one trace: the HTTP, DB and response
	// events must all carry the trace started by Start(ctx, "checkout").
	var requestTrace uint64
	for _, ev := range gateway {
		if ev.Name == "http.request" {
			requestTrace = ev.TraceID
		}
	}
	if requestTrace == 0 {
		t.Fatal("http.request has zero trace id")
	}
	for _, ev := range gateway {
		if !strings.HasPrefix(ev.Name, "http.") && !strings.HasPrefix(ev.Name, "db.") {
			continue
		}
		if ev.TraceID != requestTrace {
			t.Fatalf("gateway/%s trace=%#x, want %#x", ev.Name, ev.TraceID, requestTrace)
		}
	}

	// Both SDKs must agree on the lifecycle event names and levels.
	for _, tc := range []struct {
		project string
		events  []tracekit.Event
	}{
		{"gateway", gateway},
		{"worker", worker},
	} {
		for _, ev := range tc.events {
			if ev.Name != "trace.start" && ev.Name != "trace.stop" &&
				ev.Name != "span.start" && ev.Name != "span.end" {
				continue
			}
			if ev.Level != tracekit.LevelInfo {
				t.Fatalf("%s/%s level=%v, want info", tc.project, ev.Name, ev.Level)
			}
		}
	}
}

func TestEcosystemGoOnly(t *testing.T) {
	root := t.TempDir()
	if err := run(root, "python3", true); err != nil {
		t.Fatalf("run: %v", err)
	}
	gateway := queryDir(t, filepath.Join(root, "gateway"))
	requireNames(t, "gateway", gateway,
		"trace.start", "http.request", "db.query", "http.response", "trace.stop")
	assertStartMeta(t, "gateway", gateway, "go")

	if _, err := os.Stat(filepath.Join(root, "worker")); !os.IsNotExist(err) {
		t.Fatalf("worker directory exists in -no-python mode: %v", err)
	}
}

func queryDir(t *testing.T, dir string) []tracekit.Event {
	t.Helper()
	events, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query(%s): %v", dir, err)
	}
	if len(events) == 0 {
		t.Fatalf("Query(%s) returned no events", dir)
	}
	return events
}

func requireNames(t *testing.T, project string, events []tracekit.Event, want ...string) {
	t.Helper()
	names := make(map[string]int, len(events))
	for _, ev := range events {
		names[ev.Name]++
	}
	for _, name := range want {
		if names[name] == 0 {
			t.Fatalf("%s missing %q; got %v", project, name, names)
		}
	}
}

func assertStartMeta(t *testing.T, project string, events []tracekit.Event, wantSDK string) {
	t.Helper()
	for _, ev := range events {
		if ev.Name != "trace.start" {
			continue
		}
		if got, _ := ev.KV["sdk"].(string); got != wantSDK {
			t.Fatalf("%s trace.start sdk=%v, want %s", project, ev.KV["sdk"], wantSDK)
		}
		if got, _ := ev.KV["version"].(string); got != tracekit.Version {
			t.Fatalf("%s trace.start version=%v, want %s", project, ev.KV["version"], tracekit.Version)
		}
		return
	}
	t.Fatalf("%s has no trace.start", project)
}

func assertOpenRootSpan(t *testing.T, project string, events []tracekit.Event) {
	t.Helper()
	var starts, ends int
	for _, ev := range events {
		switch ev.Name {
		case "span.start":
			starts++
		case "span.end":
			ends++
		}
	}
	if starts != ends+1 {
		t.Fatalf("%s span.start=%d span.end=%d, want exactly one open process root span",
			project, starts, ends)
	}
}
