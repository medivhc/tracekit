// Command certwarden is the 10-minute adoption snippet for certwarden:
// CERTWARDEN_TRACE* configuration, ACME/certificate lifecycle spans, and the
// HTTP middleware that correlates every admin request with a trace id.
//
//	go run ./example/adoption/certwarden -dir ./out
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	var dir string
	var fail bool
	flag.StringVar(&dir, "dir", "", "override CERTWARDEN_TRACE_DIR (default ./out)")
	flag.BoolVar(&fail, "fail", false, "emit the ACME failure path")
	flag.Parse()
	if dir != "" {
		os.Setenv("CERTWARDEN_TRACE_DIR", dir)
	}
	if err := run(fail); err != nil {
		fmt.Fprintln(os.Stderr, "certwarden:", err)
		os.Exit(1)
	}
}

func run(fail bool) error {
	// CERTWARDEN_TRACE=off disables tracing without code changes.
	rt, err := tracekitx.InitFromEnv("CERTWARDEN", "certwarden")
	if err != nil {
		return err
	}
	defer rt.Close()

	rt.EmitRoot(tracekitx.LevelInfo, "process.start",
		tracekitx.Str("role", "server"), tracekitx.Int("pid", int64(os.Getpid())))

	issue(rt, "edge.example", false)
	issue(rt, "api.example", fail)

	// Wire the admin handler exactly as cmd/warden-server does.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, `{"ok":true}`)
	})
	mux.HandleFunc("/cert/issue", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fail") != "" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprintln(w, `{"ok":true}`)
	})
	handler := rt.Middleware(mux)
	for _, path := range []string{"/healthz", "/cert/issue?fail=1"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		fmt.Printf("certwarden: GET %s -> %d trace=%s\n",
			path, rec.Code, rec.Header().Get("X-Trace-ID"))
	}

	rt.EmitRoot(tracekitx.LevelInfo, "process.stop")
	fmt.Printf("certwarden: wrote NDJSON to %s\n", rt.Dir())
	return rt.Close()
}

func issue(rt *tracekitx.Runtime, domain string, fail bool) {
	ctx, span := rt.Start(context.Background(), "cert.renew")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.issue.start",
		tracekitx.Str("domain", domain))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "acme.issue.start",
		tracekitx.Str("domain", domain),
		tracekitx.Str("challenge", "dns-01"),
		tracekitx.Str("ca", "pebble"))
	if fail {
		rt.EmitError(ctx, "acme.issue.error", errors.New("dns-01 challenge failed"),
			tracekitx.Str("domain", domain))
		rt.EmitContext(ctx, tracekitx.LevelError, "cert.issue.error",
			tracekitx.Str("domain", domain), tracekitx.Str("reason", "acme"))
		rt.End(span)
		return
	}
	rt.EmitContext(ctx, tracekitx.LevelInfo, "acme.issue.done",
		tracekitx.Str("domain", domain),
		tracekitx.Dur("dur", 120*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.save.start",
		tracekitx.Str("domain", domain))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.save.done",
		tracekitx.Str("domain", domain),
		tracekitx.Int("bytes", 4096),
		tracekitx.Dur("dur", 3*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.distribute",
		tracekitx.Str("domain", domain), tracekitx.Int("agents", 3))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.reload",
		tracekitx.Str("domain", domain), tracekitx.Bool("graceful", true))
	rt.End(span)
}
