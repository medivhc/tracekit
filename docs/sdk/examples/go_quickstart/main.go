// Command go_quickstart is the runnable Go companion to docs/sdk/go.md.
//
// It initializes tracekitx, writes one request span with four demo.* business
// events, closes the runtime and reads the events back:
//
//	go run ./docs/sdk/examples/go_quickstart -dir /tmp/tracekit-go-demo
//
// The main_test.go file pins the documented event count, levels and field
// types so the guide and this example cannot drift apart silently.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

type summary struct {
	Dir        string
	Events     int
	DemoEvents int
	TraceID    string
}

func main() {
	dir := flag.String("dir", "./out", "NDJSON segment directory")
	flag.Parse()
	s, err := run(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "go_quickstart: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("dir=%s events=%d demo_events=%d trace=%s\n",
		s.Dir, s.Events, s.DemoEvents, s.TraceID)
}

func run(dir string) (summary, error) {
	// Initialize once at process start. Init (unlike InitFromEnv) keeps the
	// example self-contained and uses the zero Config default MinLevel.
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir:           dir,
		Service:       "sdk-docs-go",
		Capacity:      1024,
		FlushInterval: 10 * time.Millisecond,
	})
	if err != nil {
		return summary{}, err
	}

	ctx, span := rt.Start(context.Background(), "demo.request")
	traceID := tracekitx.TraceID(ctx)
	rt.EmitContext(ctx, tracekitx.LevelInfo, "demo.request.start",
		tracekitx.Str("route", "/checkout"))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "demo.request.end",
		tracekitx.Str("route", "/checkout"),
		tracekitx.Int("status", 200),
		tracekitx.Dur("dur", 12*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelWarn, "demo.queue.drop",
		tracekitx.Str("queue", "outbound"),
		tracekitx.Str("reason", "overflow"),
		tracekitx.Int("len", 8))
	rt.EmitError(ctx, "demo.upstream.error",
		errors.New("upstream timeout"),
		tracekitx.Str("target", "payments"),
		tracekitx.Dur("dur", 5*time.Millisecond))
	rt.End(span)

	// Close writes trace.stop and flushes the segment before Query reads it.
	if err := rt.Close(); err != nil {
		return summary{}, err
	}
	events, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		return summary{}, err
	}
	out := summary{Dir: rt.Dir(), Events: len(events), TraceID: traceID}
	for _, ev := range events {
		if strings.HasPrefix(ev.Name, "demo.") {
			out.DemoEvents++
		}
	}
	return out, nil
}
