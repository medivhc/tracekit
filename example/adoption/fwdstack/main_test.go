package main

import (
	"os"
	"path/filepath"
	"testing"

	"medivhc/tracekit"
)

func TestGuideEmitsRouteUDPAndICMP(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.ndjson")
	if err := run(config{path: path, component: "fwdstack", fail: true}); err != nil {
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
		"trace.start", "route.add", "udp.deliver", "udp.write",
		"udp.write.error", "icmp.echo", "route.lookup_miss", "trace.stop",
	} {
		if names[want] == 0 {
			t.Fatalf("event %q missing; got %v", want, names)
		}
	}

	var rootTrace, deliverTrace, deliverSpan uint64
	for _, ev := range evs {
		switch ev.Name {
		case "trace.start":
			rootTrace = ev.TraceID
		case "udp.deliver":
			deliverTrace, deliverSpan = ev.TraceID, ev.SpanID
		case "udp.write.error":
			if ev.Level != tracekit.LevelError {
				t.Fatalf("udp.write.error level = %v", ev.Level)
			}
		case "route.lookup_miss":
			if ev.Level != tracekit.LevelWarn {
				t.Fatalf("route.lookup_miss level = %v", ev.Level)
			}
		}
	}
	if rootTrace == 0 || deliverTrace == 0 || deliverSpan == 0 {
		t.Fatalf("missing trace/span: root=%#x deliver=%#x span=%#x", rootTrace, deliverTrace, deliverSpan)
	}
	for _, ev := range evs {
		// Root events (route/icmp/trace.*) and the udp child span are two
		// traces; a span started from a context with no parent starts a new
		// trace. This is the correlation model the guide documents.
		switch ev.TraceID {
		case rootTrace:
		case deliverTrace:
			if ev.Name == "udp.write" || ev.Name == "udp.write.error" || ev.Name == "udp.deliver" {
				if ev.SpanID != deliverSpan {
					t.Fatalf("%s span=%#x, want %#x", ev.Name, ev.SpanID, deliverSpan)
				}
			}
		default:
			t.Fatalf("%s trace=%#x, want root %#x or deliver %#x", ev.Name, ev.TraceID, rootTrace, deliverTrace)
		}
	}
}

func TestGuideDegradesWhenStorageIsUnavailable(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, degraded, err := newRuntime(config{
		path: filepath.Join(blocker, "trace.ndjson"), component: "fwdstack",
	})
	if err != nil {
		t.Fatalf("newRuntime: %v", err)
	}
	defer rt.Close()
	if !degraded || rt.Dir() != "" {
		t.Fatalf("degraded=%t dir=%q, want memory-only", degraded, rt.Dir())
	}
	var saw bool
	for _, ev := range rt.Snapshot() {
		if ev.Name == "trace.degraded" && ev.Level == tracekit.LevelWarn {
			saw = true
		}
	}
	if !saw {
		t.Fatal("trace.degraded warn event missing")
	}
}
