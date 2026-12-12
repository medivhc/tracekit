// Command sdk-http wires the tracekitx HTTP middleware into a service. Every
// request gets a context span; business events carry the request trace id and
// the response exposes X-Trace-ID for correlation with client logs.
//
//	go run ./example/sdk-http -addr :8097 -dir ./out
//	curl -si 'localhost:8097/work?id=42' | grep -i x-trace-id
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"medivhc/tracekit/internal/platform"
	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	addr := flag.String("addr", ":8097", "HTTP listen address")
	dir := flag.String("dir", "./out", "NDJSON segment directory")
	flag.Parse()

	rt, err := tracekitx.Init(tracekitx.Config{Dir: *dir, Service: "sdk-http"})
	if err != nil {
		log.Fatalf("tracekitx.Init: %v", err)
	}
	defer rt.Close()

	srv := &http.Server{Addr: *addr, Handler: rt.Middleware(handler(rt))}
	ctx, stop := signal.NotifyContext(context.Background(), platform.Signals()...)
	defer stop()
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	log.Printf("sdk-http listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func handler(rt *tracekitx.Runtime) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/work", func(w http.ResponseWriter, r *http.Request) {
		ctx, span := rt.Start(r.Context(), "work.handle")
		defer rt.End(span)

		start := time.Now()
		rt.EmitContext(ctx, tracekitx.LevelInfo, "queue.enqueue",
			tracekitx.Str("queue", "inbound"),
			tracekitx.Str("id", r.URL.Query().Get("id")),
		)
		if r.URL.Query().Has("fail") {
			rt.EmitError(ctx, "ext.call.error", os.ErrDeadlineExceeded,
				tracekitx.Str("target", "upstream"),
				tracekitx.Dur("dur", time.Since(start)),
			)
			http.Error(w, "upstream timeout", http.StatusBadGateway)
			return
		}
		rt.EmitContext(ctx, tracekitx.LevelInfo, "ext.call",
			tracekitx.Str("target", "upstream"),
			tracekitx.Dur("dur", time.Since(start)),
		)
		_, _ = w.Write([]byte("done\n"))
	})
	return mux
}
