// Command sdk-workers demonstrates multi-writer safety, ring-full accounting
// and the v0.2 close contract.
//
// Several goroutines emit into one runtime. The memory-only ring drops the
// oldest events (counted, never blocking); after Close new emits are rejected
// and counted instead of panicking. The example is deterministic by default, so
// it doubles as an integration test and a manual benchmark.
//
//	go run ./example/sdk-workers
//	go run ./example/sdk-workers -capacity 1024 -workers 8 -events 5000
//	go run ./example/sdk-workers -json
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// config is the validated command-line/run configuration.
type config struct {
	capacity int
	workers  int
	events   int
	asJSON   bool
}

// result is the observable outcome of one run. JSON tags keep it stable for
// scripts that consume `-json`.
type result struct {
	Emitted      uint64  `json:"emitted"`
	Dropped      uint64  `json:"dropped"`
	RingLen      int     `json:"ring"`
	Rejected     uint64  `json:"rejected"`
	Closed       bool    `json:"closed"`
	ElapsedMS    float64 `json:"elapsed_ms"`
	EventsPerSec float64 `json:"events_per_sec"`
}

func main() {
	cfg, err := parseConfig(os.Args[1:], os.Stderr)
	if err != nil {
		log.Fatalf("sdk-workers: %v", err)
	}
	r, err := run(cfg)
	if err != nil {
		log.Fatalf("sdk-workers: %v", err)
	}
	if cfg.asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
			log.Fatalf("sdk-workers: encode: %v", err)
		}
		return
	}
	fmt.Printf("emitted=%d dropped=%d ring=%d rejected=%d closed=%t events_per_sec=%.0f\n",
		r.Emitted, r.Dropped, r.RingLen, r.Rejected, r.Closed, r.EventsPerSec)
}

// parseConfig parses flags and validates them before any tracer is created.
func parseConfig(args []string, output io.Writer) (config, error) {
	fs := flag.NewFlagSet("sdk-workers", flag.ContinueOnError)
	fs.SetOutput(output)
	var cfg config
	fs.IntVar(&cfg.capacity, "capacity", 256, "ring capacity in events (rounded up to a power of two)")
	fs.IntVar(&cfg.workers, "workers", 8, "concurrent writers")
	fs.IntVar(&cfg.events, "events", 500, "events per writer")
	fs.BoolVar(&cfg.asJSON, "json", false, "emit one JSON object instead of key=value text")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() != 0 {
		return config{}, fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	if err := cfg.validate(); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func (c config) validate() error {
	if c.capacity <= 0 {
		return fmt.Errorf("capacity must be > 0, got %d", c.capacity)
	}
	if c.workers <= 0 {
		return fmt.Errorf("workers must be > 0, got %d", c.workers)
	}
	if c.events < 0 {
		return fmt.Errorf("events must be >= 0, got %d", c.events)
	}
	return nil
}

// run keeps persistence disabled so the ring is not drained: that makes the
// drop accounting deterministic (Dropped == Emitted - Capacity once full).
func run(cfg config) (result, error) {
	if err := cfg.validate(); err != nil {
		return result{}, err
	}
	started := time.Now()
	rt, err := tracekitx.Init(tracekitx.Config{
		Capacity: cfg.capacity,
		Service:  "sdk-workers",
	})
	if err != nil {
		return result{}, err
	}

	var wg sync.WaitGroup
	wg.Add(cfg.workers)
	for w := 0; w < cfg.workers; w++ {
		go func(w int) {
			defer wg.Done()
			span := rt.Child(rt.Root(), "worker")
			defer rt.End(span)
			for i := 0; i < cfg.events; i++ {
				rt.Emit(span, tracekitx.LevelInfo, "queue.process",
					tracekitx.Int("worker", int64(w)),
					tracekitx.Int("seq", int64(i)),
				)
			}
		}(w)
	}
	wg.Wait()

	st := rt.Stats()
	out := result{Emitted: st.Emitted, Dropped: st.Dropped, RingLen: st.RingLen}
	if err := rt.Close(); err != nil {
		return out, err
	}

	// After Close the SDK rejects and counts new events; Flush reports
	// ErrClosed so shutdown code can distinguish "already closed" from a real
	// write error.
	for i := 0; i < 3; i++ {
		rt.Info("late.event", tracekitx.Int("i", int64(i)))
	}
	if err := rt.Flush(); !errors.Is(err, tracekitx.ErrClosed) {
		return out, fmt.Errorf("Flush after Close = %v, want ErrClosed", err)
	}
	out.Rejected = rt.Rejected()
	out.Closed = rt.Stats().Closed
	out.ElapsedMS = float64(time.Since(started)) / float64(time.Millisecond)
	if secs := out.ElapsedMS / 1000; secs > 0 {
		out.EventsPerSec = float64(out.Emitted) / secs
	}
	return out, nil
}
