package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

func queryEvents(t *testing.T, dir string) []tracekit.Event {
	t.Helper()
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	return evs
}

func eventNames(evs []tracekit.Event) map[string]int {
	out := make(map[string]int, len(evs))
	for _, ev := range evs {
		out[ev.Name]++
	}
	return out
}

func TestRunOnceEmitsBothIntegrationShapes(t *testing.T) {
	dir := t.TempDir()
	cfg := config{
		dir:      dir,
		service:  "fleet-test",
		packets:  20,
		sampling: 4,
		domains:  []string{"edge.example", "api.example"},
		fail:     true,
		once:     true,
	}
	if err := run(context.Background(), cfg); err != nil {
		t.Fatalf("run: %v", err)
	}

	evs := queryEvents(t, dir)
	names := eventNames(evs)
	for _, want := range []string{
		"trace.start", "trace.stop",
		"fwd.pipeline.done", "fwd.pkt.sample",
		"fwd.conntrack.create", "fwd.conntrack.delete", "fwd.nat.map",
		"fwd.queue.drop", "udp.deliver", "fwd.pkt.error",
		"cert.issue.start", "acme.issue.start", "acme.issue.error",
		"cert.issue.error", "cert.issue.done", "cert.save.done",
		"cert.distribute", "cert.reload",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}

	// All forwarding events belong to the pipeline span.
	var pipelineTrace, pipelineSpan uint64
	for _, ev := range evs {
		if ev.Name == "fwd.pipeline.done" {
			pipelineTrace, pipelineSpan = ev.TraceID, ev.SpanID
		}
	}
	if pipelineTrace == 0 || pipelineSpan == 0 {
		t.Fatalf("pipeline span missing: trace=%d span=%d", pipelineTrace, pipelineSpan)
	}
	for _, ev := range evs {
		if !strings.HasPrefix(ev.Name, "fwd.") || ev.Name == "fwd.pipeline.done" {
			continue
		}
		if ev.TraceID != pipelineTrace || ev.SpanID != pipelineSpan {
			t.Fatalf("%s not on pipeline span: %d/%d", ev.Name, ev.TraceID, ev.SpanID)
		}
	}

	// The failing ACME path is error level and carries the reason field.
	var sawACME bool
	for _, ev := range evs {
		if ev.Name != "acme.issue.error" {
			continue
		}
		sawACME = true
		if ev.Level != tracekit.LevelError {
			t.Fatalf("acme error level = %v", ev.Level)
		}
		if got, _ := ev.KV["error"].(string); !strings.Contains(got, "dns-01") {
			t.Fatalf("acme error field = %v", ev.KV["error"])
		}
	}
	if !sawACME {
		t.Fatal("acme.issue.error missing")
	}

	// A successful first domain must still save/distribute/reload.
	for _, ev := range evs {
		if ev.Name == "cert.reload" {
			if got, _ := ev.KV["domain"].(string); got == "edge.example" {
				return
			}
		}
	}
	t.Fatal("cert.reload for edge.example missing")
}

func TestServerMiddlewareAndHandlers(t *testing.T) {
	dir := t.TempDir()
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir: dir, Service: "fleet-http", Capacity: 4096,
		MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	cfg := config{packets: 8, sampling: 2, domains: []string{"edge.example"}}
	srv := httptest.NewServer(rt.Middleware(newMux(rt, cfg)))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/cert/issue?domain=edge.example")
	if err != nil {
		t.Fatalf("GET cert: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cert status = %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Trace-ID") == "" {
		t.Fatal("missing X-Trace-ID")
	}

	resp, err = http.Get(srv.URL + "/cert/issue?domain=api.example&fail=1")
	if err != nil {
		t.Fatalf("GET cert fail: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("fail status = %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/fwd/run?packets=8")
	if err != nil {
		t.Fatalf("GET fwd: %v", err)
	}
	resp.Body.Close()

	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	rt.Close()

	evs := queryEvents(t, dir)
	names := eventNames(evs)
	for _, want := range []string{"http.request.start", "http.request.end",
		"cert.issue.done", "fwd.pipeline.done"} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}
	if names["http.request.end"] != 3 {
		t.Fatalf("http.request.end = %d, want 3", names["http.request.end"])
	}
	var badStatus bool
	for _, ev := range evs {
		if ev.Name != "http.request.end" {
			continue
		}
		if got, ok := ev.KV["status"].(json.Number); ok && got.String() == "502" {
			badStatus = true
			if ev.Level != tracekit.LevelError {
				t.Fatalf("502 level = %v", ev.Level)
			}
		}
	}
	if !badStatus {
		t.Fatal("no http.request.end with status 502")
	}
}
