// Command fleet-integration is a runnable, self-contained example of the two
// real fleet integration shapes:
//
//   - fwdstack: a packet/flow data plane with sampling, conntrack, NAT and
//     queue-drop events;
//   - certwarden: an HTTP certificate lifecycle with issue/save/distribute/
//     reload events and an HTTP middleware that correlates each request.
//
// Both use the Go embed SDK (sdk/go/tracekitx) rather than tracekit directly,
// so the example doubles as the copy-paste template for new services.
//
//	go run ./example/fleet-integration -once -dir ./out
//	go run ./example/fleet-integration -addr :8099 -dir ./out
//	curl -s 'localhost:8099/cert/issue?domain=edge.example'
//	curl -s 'localhost:8099/fwd/run?packets=32'
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"strings"
	"time"

	"medivhc/tracekit/internal/platform"
	"medivhc/tracekit/sdk/go/tracekitx"
)

type config struct {
	dir      string
	service  string
	addr     string
	packets  int
	sampling int
	domains  []string
	fail     bool
	once     bool
	useEnv   bool
}

func main() {
	var cfg config
	var domains string
	flag.StringVar(&cfg.dir, "dir", "./out", "NDJSON segment directory")
	flag.StringVar(&cfg.service, "service", "fleet-integration", "root span / service name")
	flag.StringVar(&cfg.addr, "addr", ":8099", "HTTP listen address (server mode)")
	flag.IntVar(&cfg.packets, "packets", 64, "packets in the forwarding batch")
	flag.IntVar(&cfg.sampling, "sampling", 4, "emit one fwd.pkt.sample per N packets")
	flag.StringVar(&domains, "domains", "edge.example,api.example", "comma-separated cert domains")
	flag.BoolVar(&cfg.fail, "fail", false, "simulate a forwarding/certificate failure")
	flag.BoolVar(&cfg.once, "once", false, "run one forwarding+cert cycle and exit")
	flag.BoolVar(&cfg.useEnv, "env", false, "read FLEET_TRACE* environment variables")
	flag.Parse()
	for _, d := range strings.Split(domains, ",") {
		if d = strings.TrimSpace(d); d != "" {
			cfg.domains = append(cfg.domains, d)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), platform.Signals()...)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		log.Fatalf("fleet-integration: %v", err)
	}
}

func initRuntime(cfg config) (*tracekitx.Runtime, error) {
	if cfg.useEnv {
		return tracekitx.InitFromEnv("FLEET", cfg.service)
	}
	return tracekitx.Init(tracekitx.Config{
		Dir:      cfg.dir,
		Service:  cfg.service,
		Capacity: 16384,
		MinLevel: tracekitx.LevelInfo,
	})
}

func run(ctx context.Context, cfg config) error {
	rt, err := initRuntime(cfg)
	if err != nil {
		return err
	}
	defer rt.Close()

	if cfg.once {
		simulateFwd(rt, cfg.packets, cfg.sampling, cfg.fail)
		simulateCert(rt, cfg.domains, cfg.fail)
		return nil
	}

	mux := newMux(rt, cfg)
	srv := &http.Server{Addr: cfg.addr, Handler: rt.Middleware(mux)}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	rt.EmitRoot(tracekitx.LevelInfo, "service.listen",
		tracekitx.Str("addr", cfg.addr),
		tracekitx.Str("service", cfg.service),
		tracekitx.Bool("env", cfg.useEnv))
	log.Printf("fleet-integration listening on %s, segments in %s", cfg.addr, rt.Dir())
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	rt.EmitRoot(tracekitx.LevelInfo, "service.stop")
	return nil
}

func newMux(rt *tracekitx.Runtime, cfg config) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "fleet-integration\n\nGET /healthz\nGET /fwd/run?packets=32\nGET /cert/issue?domain=edge.example[&fail=1]\n")
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"ok":true}`)
	})
	mux.HandleFunc("/fwd/run", func(w http.ResponseWriter, r *http.Request) {
		packets := cfg.packets
		fmt.Sscanf(r.URL.Query().Get("packets"), "%d", &packets)
		if packets < 0 {
			packets = 0
		}
		fail := cfg.fail || r.URL.Query().Get("fail") != ""
		simulateFwd(rt, packets, cfg.sampling, fail)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"packets":%d,"ok":%t}`+"\n", packets, !fail)
	})
	mux.HandleFunc("/cert/issue", func(w http.ResponseWriter, r *http.Request) {
		domain := strings.TrimSpace(r.URL.Query().Get("domain"))
		if domain == "" {
			domain = "edge.example"
		}
		fail := cfg.fail || r.URL.Query().Get("fail") != ""
		simulateIssue(rt, domain, fail)
		w.Header().Set("Content-Type", "application/json")
		if fail {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprintf(w, `{"domain":%q,"ok":false}`+"\n", domain)
			return
		}
		fmt.Fprintf(w, `{"domain":%q,"ok":true}`+"\n", domain)
	})
	return mux
}

// simulateFwd mirrors the fwdstack adapter: one pipeline span per batch, a
// sampled packet event, conntrack/NAT events on flow creation, a queue drop
// under backpressure and an error path for malformed packets.
func simulateFwd(rt *tracekitx.Runtime, packets, sampling int, fail bool) {
	if packets < 0 {
		packets = 0
	}
	if sampling <= 0 {
		sampling = 4
	}
	ctx, span := rt.Start(context.Background(), "fwd.pipeline")
	defer rt.EndContext(ctx)
	start := time.Now()

	for i := 0; i < packets; i++ {
		family := "ipv4"
		if i%5 == 0 {
			family = "ipv6"
		}
		if i%sampling == 0 {
			rt.EmitContext(ctx, tracekitx.LevelInfo, "fwd.pkt.sample",
				tracekitx.Int("len", int64(64+(i%9)*16)),
				tracekitx.Str("family", family),
				tracekitx.Int("ifindex", 7),
				tracekitx.Bool("sampled", true))
		}
		if i%8 == 0 {
			flow := fmt.Sprintf("10.0.0.%d:443->192.0.2.%d:51000", i%5+1, i%7+1)
			rt.EmitContext(ctx, tracekitx.LevelInfo, "fwd.conntrack.create",
				tracekitx.Str("flow", flow),
				tracekitx.Dur("ttl", 30*time.Second))
			rt.EmitContext(ctx, tracekitx.LevelInfo, "fwd.nat.map",
				tracekitx.Str("flow", flow),
				tracekitx.Str("nat_ip", "198.51.100.7"),
				tracekitx.Uint("port", uint64(40000+i)))
			rt.EmitContext(ctx, tracekitx.LevelInfo, "fwd.conntrack.delete",
				tracekitx.Str("flow", flow),
				tracekitx.Str("reason", "tcp_fin"))
		}
		if i%11 == 0 {
			rt.EmitContext(ctx, tracekitx.LevelInfo, "udp.deliver",
				tracekitx.Str("src", "10.0.0.1:5000"),
				tracekitx.Str("dst", "192.0.2.9:53"),
				tracekitx.Int("len", 42))
		}
		if i%13 == 0 {
			rt.EmitContext(ctx, tracekitx.LevelWarn, "fwd.queue.drop",
				tracekitx.Str("queue", "inbound"),
				tracekitx.Int("len", 4096),
				tracekitx.Str("reason", "backpressure"))
		}
	}
	if fail {
		rt.EmitError(ctx, "fwd.pkt.error", errors.New("malformed header"),
			tracekitx.Str("family", "ipv4"), tracekitx.Int("offset", 14))
	}
	rt.EmitSpan(span, tracekitx.LevelInfo, "fwd.pipeline.done",
		tracekitx.Int("packets", int64(packets)),
		tracekitx.Int("sampling", int64(sampling)),
		tracekitx.Bool("ok", !fail),
		tracekitx.Dur("dur", time.Since(start)))
}

// simulateCert mirrors the certwarden adapter: a lifecycle span around each
// domain, ACME issue events, cert save/distribute/reload transitions and an
// error path that still reloads the previous certificate.
func simulateCert(rt *tracekitx.Runtime, domains []string, fail bool) {
	for i, domain := range domains {
		simulateIssue(rt, domain, fail && i == len(domains)-1)
	}
}

func simulateIssue(rt *tracekitx.Runtime, domain string, fail bool) {
	ctx, span := rt.Start(context.Background(), "cert.renew")
	defer rt.EndContext(ctx)
	start := time.Now()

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
			tracekitx.Str("domain", domain),
			tracekitx.Str("reason", "acme"))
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
		tracekitx.Str("domain", domain),
		tracekitx.Int("agents", 3))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "cert.reload",
		tracekitx.Str("domain", domain),
		tracekitx.Bool("graceful", true))
	rt.EmitSpan(span, tracekitx.LevelInfo, "cert.issue.done",
		tracekitx.Str("domain", domain),
		tracekitx.Bool("ok", true),
		tracekitx.Dur("dur", time.Since(start)))
}
