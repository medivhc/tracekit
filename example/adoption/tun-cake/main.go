// Command tun-cake is the 10-minute adoption snippet for the tun-cake data
// plane: one session span, fixed-size field arrays on the hot path, a warn-level
// queue drop and the SDK's automatic trace.start/trace.stop.
//
//	go run ./example/adoption/tun-cake -dir ./out
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

type config struct {
	dir     string
	packets int
	fail    bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.dir, "dir", "./out", "NDJSON segment directory (empty or - = memory only)")
	flag.IntVar(&cfg.packets, "packets", 16, "packets to enqueue")
	flag.BoolVar(&cfg.fail, "fail", false, "emit an engine.error path")
	flag.Parse()
	if err := run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "tun-cake:", err)
		os.Exit(1)
	}
}

func run(cfg config) error {
	rt, err := tracekitx.Init(tracekitx.Config{
		Capacity: 32768,
		Dir:      cfg.dir,
		Service:  "tun-cake",
		MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		return err
	}
	defer rt.Close()

	// Mirror cmd/tun-cake: all engine events hang off one session span, which
	// is a child of the process root (same trace id as trace.start/trace.stop).
	session := rt.Child(rt.Root(), "tun-cake.session")
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.start",
		tracekitx.Uint("trace_id", session.TraceID),
		tracekitx.Int("packets", int64(cfg.packets)))

	// Hot path: reuse a fixed array; do not allocate a map per packet.
	var f [8]tracekitx.Field
	for i := 0; i < cfg.packets; i++ {
		n := 0
		f[n] = tracekitx.Uint("flow", uint64(i))
		n++
		f[n] = tracekitx.Uint("tin", uint64(i%4))
		n++
		f[n] = tracekitx.Int("len", 64)
		n++
		rt.EmitSpan(session, tracekitx.LevelInfo, "queue.enqueue", f[:n]...)

		if i%4 == 3 {
			n = 0
			f[n] = tracekitx.Uint("flow", uint64(i))
			n++
			f[n] = tracekitx.Int("len", 4096)
			n++
			f[n] = tracekitx.Str("reason", "congested")
			n++
			rt.EmitSpan(session, tracekitx.LevelWarn, "queue.drop", f[:n]...)
			continue
		}
		n = 0
		f[n] = tracekitx.Uint("flow", uint64(i))
		n++
		f[n] = tracekitx.Int("len", 1)
		n++
		f[n] = tracekitx.Dur("sojourn", 250*time.Microsecond)
		n++
		rt.EmitSpan(session, tracekitx.LevelInfo, "queue.dequeue", f[:n]...)
	}

	// One connection lifecycle, matching the flow.new / flow.close vocabulary.
	rt.EmitSpan(session, tracekitx.LevelInfo, "flow.new",
		tracekitx.Uint("flow", 0), tracekitx.Str("proto", "udp"))
	rt.EmitSpan(session, tracekitx.LevelInfo, "flow.close",
		tracekitx.Uint("flow", 0), tracekitx.Str("state", "closed"))

	if cfg.fail {
		// cmd/tun-cake carries the error text in an "err" field.
		rt.EmitSpan(session, tracekitx.LevelError, "engine.error",
			tracekitx.Str("stage", "dequeue"), tracekitx.Str("err", "ring full"))
	}
	rt.EmitSpan(session, tracekitx.LevelInfo, "session.stop",
		tracekitx.Uint("trace_id", session.TraceID),
		tracekitx.Dur("uptime", time.Millisecond))
	rt.End(session)
	// Close flushes the ring, writes trace.stop and rotates the segment.
	if err := rt.Close(); err != nil {
		return err
	}
	fmt.Printf("tun-cake: %d packets, trace=%#x, dir=%s\n", cfg.packets, session.TraceID, cfg.dir)
	return nil
}
