// Command sdk-quickstart is the runnable companion to docs/sdk-quickstart.md.
//
// It follows the five integration steps for sdk/go/tracekitx and emits the
// event names used by the five fleet projects (platoon, tun-cake,
// agent-runtime, fwdstack, certwarden). Run it, then query the segments:
//
//	go run ./example/sdk-quickstart -dir ./out
//	go run ./cmd/tracekit query --dir ./out --event 'queue.*' --format text
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// summary is the observable result of one run. The doc test asserts it.
type summary struct {
	Dir      string
	Events   int
	TraceID  string
	Dropped  bool
	Rejected uint64
}

func main() {
	dir := flag.String("dir", "./out", "NDJSON segment directory (- for memory only)")
	flag.Parse()
	s, err := run(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sdk-quickstart: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("dir=%s events=%d trace=%s dropped=%t rejected_after_close=%d\n",
		s.Dir, s.Events, s.TraceID, s.Dropped, s.Rejected)
}

// run performs the five steps from docs/sdk-quickstart.md.
func run(dir string) (summary, error) {
	// Step 2: initialize once at process start. InitFromEnv reads
	// TRACEKIT_TRACE*; Init with an explicit Config keeps the example
	// self-contained and is the form used by tun-cake and sdk-http.
	rt, err := tracekitx.Init(tracekitx.Config{Dir: dir, Service: "sdk-quickstart"})
	if err != nil {
		return summary{}, err
	}
	traceID, err := tracedWork(rt)
	if err != nil {
		_ = rt.Close()
		return summary{}, err
	}

	// Step 5: close before reading. Close is idempotent, writes trace.stop,
	// drains the ring, flushes and closes the segment.
	if err := rt.Close(); err != nil {
		return summary{}, err
	}

	// Query remains available after Close, exactly like the tracekit CLI.
	events, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		return summary{}, err
	}
	out := summary{
		Dir:     rt.Dir(),
		Events:  len(events),
		TraceID: traceID,
		Dropped: rt.Dropped() > 0,
	}
	if len(events) == 0 {
		return out, errors.New("no events persisted; pass a writable --dir")
	}

	// Emits after Close are rejected and counted, never panic.
	rt.Info("late.event")
	out.Rejected = rt.Rejected()
	return out, nil
}

// tracedWork is kept separate so span.end is emitted before rt.Close.
func tracedWork(rt *tracekitx.Runtime) (string, error) {
	// Step 3: one span per request/job. Pass ctx to every layer instead of
	// calling context.Background() again.
	ctx, span := rt.Start(context.Background(), "job.handle")
	defer rt.End(span)

	// Step 4: key events. Dur() is integer nanoseconds on the wire.
	started := time.Now()
	rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue",
		tracekitx.Str("queue", "inbound"), tracekitx.Int("len", 64))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.dequeue",
		tracekitx.Str("queue", "inbound"),
		tracekitx.Dur("sojourn", 250*time.Microsecond))
	rt.EmitContext(ctx, tracekitx.LevelWarn, "queue.drop",
		tracekitx.Str("queue", "outbound"),
		tracekitx.Str("reason", "overflow"), tracekitx.Int("len", 8))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "pipeline.stage.end",
		tracekitx.Str("stage", "acceptance"), tracekitx.Str("task", "login"),
		tracekitx.Dur("dur", time.Since(started)))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "http.request.end",
		tracekitx.Str("method", "POST"), tracekitx.Str("path", "/api/items"),
		tracekitx.Int("status", 200), tracekitx.Dur("dur", time.Since(started)))

	// EmitError appends a clipped "error" field and does not modify caller kv.
	rt.EmitError(ctx, "ext.call.error", os.ErrDeadlineExceeded,
		tracekitx.Str("target", "upstream"),
		tracekitx.Dur("dur", 5*time.Millisecond))

	// Background work uses Child(rt.Root(), ...): same trace, new span.
	worker := rt.Child(rt.Root(), "worker")
	rt.EmitSpan(worker, tracekitx.LevelInfo, "acme.issue",
		tracekitx.Str("domain", "edge.example"),
		tracekitx.Dur("dur", 12*time.Millisecond))
	rt.EmitSpan(worker, tracekitx.LevelInfo, "udp.deliver",
		tracekitx.Str("proto", "udp"), tracekitx.Int("packets", 3))
	rt.EmitSpan(worker, tracekitx.LevelInfo, "tool.call",
		tracekitx.Str("tool", "search"), tracekitx.Int("calls", 1))
	rt.End(worker)
	return tracekitx.TraceID(ctx), nil
}
