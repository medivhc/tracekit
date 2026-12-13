package main

import (
	"encoding/json"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestGuideEmitsCertificateAndHTTPEvents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CERTWARDEN_TRACE_DIR", dir)
	t.Setenv("CERTWARDEN_TRACE", "")
	if err := run(true); err != nil {
		t.Fatalf("run: %v", err)
	}
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	names := make(map[string]int, len(evs))
	for _, ev := range evs {
		names[ev.Name]++
	}
	for _, want := range []string{
		"trace.start", "process.start", "process.stop",
		"acme.issue.start", "acme.issue.done", "acme.issue.error",
		"cert.save.start", "cert.save.done",
		"bundle.build.start", "bundle.build.done",
		"http.request.start", "http.request.end", "trace.stop",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}
	if names["http.request.end"] != 2 {
		t.Fatalf("http.request.end = %d, want 2", names["http.request.end"])
	}

	var rootTrace uint64
	var httpStarts, httpEnds []uint64
	domainTrace := make(map[string]uint64)
	var saw502 bool
	for _, ev := range evs {
		switch {
		case ev.Name == "trace.start":
			rootTrace = ev.TraceID
		case ev.Name == "http.request.start":
			httpStarts = append(httpStarts, ev.TraceID)
		case ev.Name == "http.request.end":
			httpEnds = append(httpEnds, ev.TraceID)
			if got, ok := ev.KV["status"].(json.Number); ok && got.String() == "502" {
				saw502 = true
				if ev.Level != tracekit.LevelError {
					t.Fatalf("502 level = %v, want error", ev.Level)
				}
			}
		}
		switch ev.Name {
		case "acme.issue.error":
			if ev.Level != tracekit.LevelError {
				t.Fatalf("%s level = %v, want error", ev.Name, ev.Level)
			}
		case "process.start", "process.stop", "trace.stop":
			if ev.TraceID != rootTrace {
				t.Fatalf("%s trace=%#x, want root %#x", ev.Name, ev.TraceID, rootTrace)
			}
		}
		if strings.HasPrefix(ev.Name, "acme.") || strings.HasPrefix(ev.Name, "cert.") || strings.HasPrefix(ev.Name, "bundle.") {
			domain, _ := ev.KV["domain"].(string)
			if domain == "" {
				t.Fatalf("%s missing domain", ev.Name)
			}
			if prev, ok := domainTrace[domain]; ok && prev != ev.TraceID {
				t.Fatalf("%s domain=%s trace=%#x, want %#x", ev.Name, domain, ev.TraceID, prev)
			}
			domainTrace[domain] = ev.TraceID
		}
	}
	if rootTrace == 0 {
		t.Fatal("trace.start has zero trace id")
	}
	if len(httpStarts) != 2 || len(httpEnds) != 2 {
		t.Fatalf("http start/end = %d/%d, want 2/2", len(httpStarts), len(httpEnds))
	}
	for i := range httpStarts {
		if httpStarts[i] != httpEnds[i] {
			t.Fatalf("http request %d start=%#x end=%#x", i, httpStarts[i], httpEnds[i])
		}
	}
	if !saw502 {
		t.Fatal("no http.request.end with status 502")
	}
}
