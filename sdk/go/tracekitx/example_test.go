package tracekitx_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// ExampleClip truncates a diagnostic string without splitting a UTF-8 rune.
// Use it for paths, user agents and error text before adding them as fields.
func ExampleClip() {
	fmt.Println(tracekitx.Clip("request-id-123", 10))
	// Output: request-id
}

// ExampleNew initializes the minimal entry point. An empty directory keeps
// events in the in-memory ring, which is convenient for tests and one-shot
// commands; pass "./out" to persist NDJSON segments.
func ExampleNew() {
	rt, err := tracekitx.New("checkout", "")
	if err != nil {
		panic(err)
	}
	defer rt.Close()

	rt.Info("queue.enqueue",
		tracekitx.Str("queue", "inbound"),
		tracekitx.Int("len", 42),
	)

	var enqueued int
	for _, ev := range rt.Snapshot() {
		if ev.Name == "queue.enqueue" {
			enqueued++
		}
	}
	fmt.Println(rt.Enabled(), enqueued)
	// Output: true 1
}

// ExampleRuntime_Aggregate writes two spans to NDJSON, flushes them, and
// computes the average of the dur field. Empty QueryFilter.Dir/Files defaults
// to the runtime's own directory.
func ExampleRuntime_Aggregate() {
	dir, err := os.MkdirTemp("", "tracekitx-example-agg-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	rt, err := tracekitx.New("checkout", dir)
	if err != nil {
		panic(err)
	}
	defer rt.Close()

	for _, d := range []time.Duration{10 * time.Millisecond, 30 * time.Millisecond} {
		rt.Info("job.handle",
			tracekitx.Str("job", "sync"),
			tracekitx.Dur("dur", d),
		)
	}
	if err := rt.Flush(); err != nil {
		panic(err)
	}

	res, err := rt.Aggregate(
		tracekitx.QueryFilter{Event: "job.*"},
		tracekitx.AggAvg,
		"dur",
	)
	if err != nil {
		panic(err)
	}
	fmt.Printf("%s %.0f %d\n", res.Agg, res.Value, res.Samples)
	// Output: avg 20000000 2
}

// ExampleRuntime_Middleware wraps a handler with the built-in HTTP tracing.
// The middleware emits http.request.start/end, sets X-Trace-ID, and passes the
// response through unchanged.
func ExampleRuntime_Middleware() {
	rt, err := tracekitx.New("checkout", "")
	if err != nil {
		panic(err)
	}
	defer rt.Close()

	handler := rt.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	fmt.Println(rec.Code, rec.Header().Get("X-Trace-ID") != "")
	// Output: 204 true
}
