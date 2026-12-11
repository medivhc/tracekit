// Command sdk-workers demonstrates multi-writer safety and the ring-full
// policy. Several goroutines emit into one runtime; the ring drops the oldest
// events (counted, never blocking) and Emit after Close is rejected instead of
// panicking.
//
//	go run ./example/sdk-workers -capacity 256 -workers 8 -events 500
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"sync"

	"medivhc/tracekit/sdk/go/tracekitx"
)

type result struct {
	emitted  uint64
	dropped  uint64
	ringLen  int
	rejected uint64
}

func main() {
	capacity := flag.Int("capacity", 256, "ring capacity in events")
	workers := flag.Int("workers", 8, "concurrent writers")
	events := flag.Int("events", 500, "events per writer")
	flag.Parse()

	r, err := run(*capacity, *workers, *events)
	if err != nil {
		log.Fatalf("sdk-workers: %v", err)
	}
	fmt.Printf("emitted=%d dropped=%d ring=%d rejected=%d\n",
		r.emitted, r.dropped, r.ringLen, r.rejected)
}

// run keeps persistence disabled so the ring is not drained: that makes the
// drop accounting deterministic (Dropped == Emitted - Capacity once full).
func run(capacity, workers, events int) (result, error) {
	rt, err := tracekitx.Init(tracekitx.Config{
		Capacity: capacity,
		Service:  "sdk-workers",
	})
	if err != nil {
		return result{}, err
	}

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(w int) {
			defer wg.Done()
			span := rt.Child(rt.Root(), "worker")
			defer rt.End(span)
			for i := 0; i < events; i++ {
				rt.Info("queue.process",
					tracekitx.Int("worker", int64(w)),
					tracekitx.Int("seq", int64(i)),
				)
			}
		}(w)
	}
	wg.Wait()

	st := rt.Stats()
	out := result{emitted: st.Emitted, dropped: st.Dropped, ringLen: st.RingLen}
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
	out.rejected = rt.Rejected()
	return out, nil
}
