// Command demo is a tiny HTTP service that shows how a project wires
// tracekit into its request path. It emits a root span per request plus one
// child span per stage, and persists the ring to NDJSON segments.
//
//	go run ./example/demo -addr :8080 -dir ./traces
//	curl -s 'localhost:8080/job?id=42'
//	tracekit tail -dir ./traces
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os/signal"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/platform"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dir := flag.String("dir", "./traces", "NDJSON segment directory")
	capacity := flag.Int("capacity", 8192, "ring buffer capacity")
	flush := flag.Duration("flush", 100*time.Millisecond, "flush interval")
	flag.Parse()

	tr, err := tracekit.Init(tracekit.Config{
		Capacity:      *capacity,
		Dir:           *dir,
		FlushInterval: *flush,
	})
	if err != nil {
		log.Fatalf("tracekit.Init: %v", err)
	}
	defer tr.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "demo service\n\nGET /job?id=42[&fail=1]\nGET /healthz\n")
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/job", handleJob)

	srv := &http.Server{Addr: *addr, Handler: mux}
	ctx, stop := signal.NotifyContext(context.Background(), platform.Signals()...)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("demo listening on %s, segments in %s", *addr, *dir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("listen: %v", err)
	}
	if err := tr.Close(); err != nil {
		log.Printf("tracekit.Close: %v", err)
	}
	log.Print("demo stopped")
}

func handleJob(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		id = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	fail := r.URL.Query().Get("fail") != ""

	ctx, span := tracekit.StartSpanContext(r.Context(), "demo.job")
	defer tracekit.EndSpanContext(ctx)
	tracekit.EmitSpan(span, tracekit.LevelInfo, "demo.job.start",
		tracekit.Str("id", id), tracekit.Str("method", r.Method))

	start := time.Now()
	runStage(ctx, "load", id)
	runStage(ctx, "compute", id)
	if fail {
		runStage(ctx, "compute.hot", id)
	}
	runStage(ctx, "save", id)

	dur := time.Since(start)
	level := tracekit.LevelInfo
	status := http.StatusOK
	if fail {
		level = tracekit.LevelError
		status = http.StatusInternalServerError
	}
	tracekit.EmitSpan(span, level, "demo.job.done",
		tracekit.Str("id", id),
		tracekit.Dur("dur", dur),
		tracekit.Bool("ok", !fail))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, "{\"id\":%q,\"ok\":%t}\n", id, !fail)
}

// runStage emits a child span for one stage. Callers pass the request context
// so stages are siblings under the job span.
func runStage(ctx context.Context, name, id string) {
	sctx, span := tracekit.StartSpanContext(ctx, "demo.stage."+name)
	defer tracekit.EndSpanContext(sctx)

	start := time.Now()
	timer := time.NewTimer(time.Duration(2+rand.Intn(8)) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		tracekit.EmitSpan(span, tracekit.LevelWarn, "demo.stage.cancel",
			tracekit.Str("stage", name), tracekit.Str("id", id))
		return
	case <-timer.C:
	}

	if name == "compute.hot" {
		tracekit.EmitSpan(span, tracekit.LevelError, "demo.stage.error",
			tracekit.Str("stage", name),
			tracekit.Str("id", id),
			tracekit.Str("reason", "simulated overload"))
		return
	}
	tracekit.EmitSpan(span, tracekit.LevelInfo, "demo.stage.done",
		tracekit.Str("stage", name),
		tracekit.Str("id", id),
		tracekit.Dur("dur", time.Since(start)))
}
