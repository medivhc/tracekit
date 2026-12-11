package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func TestHandlerTracesRequestsAndErrors(t *testing.T) {
	dir := t.TempDir()
	rt, err := tracekitx.Init(tracekitx.Config{Dir: dir, Service: "sdk-http-test"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	h := rt.Middleware(handler(rt))

	cases := []struct {
		path string
		want int
	}{
		{"/healthz", http.StatusOK},
		{"/work?id=42", http.StatusOK},
		{"/work?id=7&fail=1", http.StatusBadGateway},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s status = %d, want %d", tc.path, rec.Code, tc.want)
		}
		if got := rec.Header().Get("X-Trace-ID"); got == "" {
			t.Fatalf("%s missing X-Trace-ID", tc.path)
		}
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	evs, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	counts := map[string]int{}
	var gotError *tracekitx.Event
	for i := range evs {
		counts[evs[i].Name]++
		if evs[i].Name == "ext.call.error" {
			gotError = &evs[i]
		}
	}
	for name, want := range map[string]int{
		"http.request.start": 3,
		"http.request.end":   3,
		"queue.enqueue":      2,
		"ext.call":           1,
		"ext.call.error":     1,
	} {
		if counts[name] != want {
			t.Fatalf("%s count = %d, want %d (all=%v)", name, counts[name], want, counts)
		}
	}
	if gotError == nil {
		t.Fatal("ext.call.error event missing")
	}
	if got, _ := gotError.KV["target"].(string); got != "upstream" {
		t.Fatalf("target = %v, want upstream", gotError.KV["target"])
	}
	if got, _ := gotError.KV["error"].(string); got == "" {
		t.Fatal("error field missing on ext.call.error")
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
