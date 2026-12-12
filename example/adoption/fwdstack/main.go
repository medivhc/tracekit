// Command fwdstack is the 10-minute adoption snippet for fwdstack: a process
// root span, a storage probe that degrades to a memory-only ring instead of
// blocking the data plane, and route/UDP/ICMP events carrying one trace id.
//
//	go run ./example/adoption/fwdstack -path ./out/trace.ndjson
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// DefaultPath mirrors internal/trace.DefaultPath.
const DefaultPath = "./out/trace.ndjson"

type config struct {
	path      string
	component string
	fail      bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.path, "path", DefaultPath, "NDJSON path (- = memory only)")
	flag.StringVar(&cfg.component, "component", "fwdstack", "root span name")
	flag.BoolVar(&cfg.fail, "fail", false, "emit a udp.write.error path")
	flag.Parse()
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "fwdstack:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	rt, degraded, err := newRuntime(cfg)
	if err != nil {
		return err
	}
	defer rt.Close()

	rt.EmitRoot(tracekitx.LevelInfo, "route.add",
		tracekitx.Str("dst", "10.0.0.0/24"),
		tracekitx.Str("via", "cake0"))

	ctx, span := rt.Start(context.Background(), "udp.deliver")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "udp.deliver",
		tracekitx.Str("src", "10.0.0.1:5000"),
		tracekitx.Str("dst", "192.0.2.9:53"),
		tracekitx.Int("len", 42))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "udp.write",
		tracekitx.Str("dst", "192.0.2.9:53"),
		tracekitx.Int("len", 42),
		tracekitx.Dur("dur", 80*time.Microsecond))
	if cfg.fail {
		rt.EmitError(ctx, "udp.write.error", errors.New("network unreachable"),
			tracekitx.Str("dst", "192.0.2.9:53"))
	}
	rt.End(span)

	rt.EmitRoot(tracekitx.LevelInfo, "icmp.echo",
		tracekitx.Str("dst", "192.0.2.1"),
		tracekitx.Int("id", 7))
	rt.EmitRoot(tracekitx.LevelWarn, "route.lookup_miss",
		tracekitx.Str("dst", "203.0.113.9"))

	fmt.Printf("fwdstack: trace=%s dir=%s degraded=%t\n",
		tracekitx.TraceID(ctx), rt.Dir(), degraded)
	return rt.Close()
}

// newRuntime mirrors internal/trace.New: resolve the path to a segment
// directory, probe it once, then fall back to a memory-only ring if storage is
// unusable. Tracing never blocks the forwarding path.
func newRuntime(cfg config) (*tracekitx.Runtime, bool, error) {
	if cfg.path == "" {
		cfg.path = DefaultPath
	}
	if cfg.component == "" {
		cfg.component = "fwdstack"
	}
	dir := resolveDir(cfg.path)
	degraded := false
	if dir != "" {
		if err := probeStorage(dir); err != nil {
			degraded = true
			dir = ""
		}
	}
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir: dir, Service: cfg.component,
		Capacity: 16384, MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		return nil, false, err
	}
	if degraded {
		rt.EmitRoot(tracekitx.LevelWarn, "trace.degraded",
			tracekitx.Str("reason", "storage_unavailable"),
			tracekitx.Str("path", cfg.path))
	}
	return rt, degraded, nil
}

func resolveDir(path string) string {
	if path == "-" {
		return ""
	}
	if filepath.Ext(path) == "" {
		return path
	}
	return filepath.Dir(path)
}

func probeStorage(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".fwdstack-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.WriteString("probe\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
