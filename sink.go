package tracekit

import (
	"runtime"
	"time"
)

func (t *Tracer) flushLoop() {
	defer t.wg.Done()
	ticker := time.NewTicker(t.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-ticker.C:
			t.flushMu.Lock()
			t.drainLocked()
			t.flushSinkLocked()
			t.flushMu.Unlock()
		}
	}
}

// drainLocked copies at most one ring's worth of events into the current
// sink. Called with flushMu held. If the producer outran the ring, the
// overwritten events were already counted by Emit; skip straight to the live
// window instead of replaying stale slots.
func (t *Tracer) drainLocked() {
	t.drainLimitedLocked(t.capacity)
}

func (t *Tracer) drainLimitedLocked(max uint64) uint64 {
	var n uint64
	for n < max {
		r := t.readPos.Load()
		w := t.writePos.Load()
		if r >= w {
			return n
		}
		if w-r > t.capacity {
			r = w - t.capacity
			t.readPos.Store(r)
		}

		s := &t.slots[r&t.mask]
		if !s.mu.TryLock() {
			// Writer owns the slot; retry on the next tick.
			return n
		}
		valid := s.pos == r
		if valid {
			t.lineBuf = appendEventLine(t.lineBuf[:0], s)
		}
		s.mu.Unlock()

		if valid {
			if err := t.writeLineLocked(t.lineBuf); err != nil {
				t.writeErrors.Add(1)
				t.lastErr = err
			}
		}
		t.readPos.Store(r + 1)
		n++
	}
	return n
}

// drainAllLocked is used by Flush/Close: keep draining until the ring is empty
// or no progress can be made. Producers are expected to be quiet by then.
func (t *Tracer) drainAllLocked() {
	for t.readPos.Load() < t.writePos.Load() {
		if t.drainLimitedLocked(t.capacity) == 0 {
			return
		}
	}
}

func (t *Tracer) writeLineLocked(line []byte) error {
	if t.sink == nil {
		return nil
	}
	if err := t.sink.WriteLine(line); err != nil {
		return err
	}
	t.written.Add(1)
	return nil
}

func (t *Tracer) flushSinkLocked() {
	if t.sink == nil {
		return
	}
	if err := t.sink.Flush(); err != nil {
		t.writeErrors.Add(1)
		t.lastErr = err
	}
}

// Flush synchronously drains the ring and flushes the sink. It is a no-op when
// persistence is disabled and returns ErrClosed after Close.
func (t *Tracer) Flush() error {
	if t == nil {
		return nil
	}
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.closed.Load() {
		return ErrClosed
	}
	if t.sink == nil {
		return nil
	}
	t.drainAllLocked()
	t.flushSinkLocked()
	return t.lastErr
}

// LastError returns the most recent sink write/flush error, if any.
func (t *Tracer) LastError() error {
	if t == nil {
		return nil
	}
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	return t.lastErr
}

// Close stops the background writer, drains the ring and closes the sink. It
// is safe to call more than once.
func (t *Tracer) Close() error {
	if t == nil {
		return nil
	}
	t.closeOnce.Do(func() {
		// From this point on Emit is rejected and counted, Flush returns
		// ErrClosed. Waiting for in-flight writers guarantees that no event is
		// written to the ring after the final drain below.
		t.closed.Store(true)
		if t.stop != nil {
			close(t.stop)
			t.wg.Wait()
		}
		for t.inflight.Load() != 0 {
			runtime.Gosched()
		}
		t.flushMu.Lock()
		defer t.flushMu.Unlock()
		// A memory-only tracer (no sink) has nothing to drain. Draining it
		// would attempt to write to an empty path on systems where the working
		// directory root is not writable.
		if t.sink != nil {
			t.drainAllLocked()
			if err := t.sink.Flush(); err != nil {
				t.writeErrors.Add(1)
				t.lastErr = err
			}
			if err := t.sink.Close(); err != nil {
				t.lastErr = err
			}
		}
		t.closeErr = t.lastErr
	})
	return t.closeErr
}

// Flush drains the process default tracer.
func Flush() error {
	return defaultTracer.Load().Flush()
}

// Close closes the process default tracer.
func Close() error {
	return defaultTracer.Load().Close()
}

// Snapshot returns the default tracer's ring contents.
func Snapshot() []Event {
	return defaultTracer.Load().Snapshot()
}

// DefaultStats returns the process default tracer's counters, or the zero
// Stats before Init.
func DefaultStats() Stats {
	return defaultTracer.Load().Stats()
}
