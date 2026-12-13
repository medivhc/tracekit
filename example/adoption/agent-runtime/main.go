// Command agent-runtime is the 10-minute adoption snippet for agent-runtime:
// AGENT_TRACE* configuration, one session span that fans out to tool and
// provider spans, and an error path that still shares the session trace id.
//
//	go run ./example/adoption/agent-runtime -dir ./out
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

type config struct {
	session string
	fail    bool
}

func main() {
	var cfg config
	var dir string
	flag.StringVar(&dir, "dir", "", "override AGENT_TRACE_DIR (default ./out)")
	flag.StringVar(&cfg.session, "session", "sess-1", "session id to trace")
	flag.BoolVar(&cfg.fail, "fail", false, "emit the tool/provider error path")
	flag.Parse()
	// The real process only reads the environment; the flag is a demo convenience.
	if dir != "" {
		os.Setenv("AGENT_TRACE_DIR", dir)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "agent-runtime:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	// AGENT_TRACE=off disables tracing; AGENT_RUNTIME_TRACE* also works.
	rt, err := tracekitx.InitFromEnv("AGENT", "agent-runtime")
	if err != nil {
		return err
	}
	defer rt.Close()

	ctx, session := rt.Start(context.Background(), "session.create")
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.create",
		tracekitx.Str("session", cfg.session),
		tracekitx.Str("agent", "coder"))

	callTool(rt, ctx, cfg.session, cfg.fail)
	callProvider(rt, ctx, cfg.session, cfg.fail)

	rt.EmitSpan(session, tracekitx.LevelInfo, "session.status",
		tracekitx.Str("session", cfg.session),
		tracekitx.Str("from", "active"),
		tracekitx.Str("to", "complete"),
		tracekitx.Bool("ok", !cfg.fail))
	rt.End(session)
	fmt.Printf("agent-runtime: session=%s trace=%s dir=%s\n",
		cfg.session, tracekitx.TraceID(ctx), rt.Dir())
	return rt.Close()
}

func callTool(rt *tracekitx.Runtime, ctx context.Context, session string, fail bool) {
	ctx, span := rt.Start(ctx, "tool.call")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "tool.call",
		tracekitx.Str("session", session),
		tracekitx.Str("tool", "shell"),
		tracekitx.Str("arg", "go test ./..."))
	if fail {
		rt.EmitError(ctx, "tool.error", errors.New("exit status 1"),
			tracekitx.Str("session", session), tracekitx.Str("tool", "shell"))
	} else {
		rt.EmitContext(ctx, tracekitx.LevelInfo, "tool.result",
			tracekitx.Str("session", session),
			tracekitx.Str("tool", "shell"),
			tracekitx.Int("bytes", 2048),
			tracekitx.Dur("dur", 320*time.Millisecond))
	}
	rt.End(span)
}

func callProvider(rt *tracekitx.Runtime, ctx context.Context, session string, fail bool) {
	ctx, span := rt.Start(ctx, "provider.request")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "provider.request",
		tracekitx.Str("session", session),
		tracekitx.Str("provider", "openai"),
		tracekitx.Str("model", "gpt-4o-mini"))
	if fail {
		rt.EmitError(ctx, "provider.error", errors.New("429 rate limited"),
			tracekitx.Str("session", session), tracekitx.Str("provider", "openai"))
	} else {
		rt.EmitContext(ctx, tracekitx.LevelInfo, "provider.response",
			tracekitx.Str("session", session),
			tracekitx.Str("provider", "openai"),
			tracekitx.Int("status", 200),
			tracekitx.Int("tokens", 512),
			tracekitx.Dur("dur", 740*time.Millisecond))
	}
	rt.End(span)
}
