package tracekit

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"time"
)

// ensureDir creates the segment directory.
func ensureDir(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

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
			t.flushBufLocked()
			t.flushMu.Unlock()
		}
	}
}

// drainLocked copies at most one ring's worth of events into the current
// segment. Called with flushMu held. If the producer outran the ring, the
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
	if t.file == nil {
		if err := t.openSegmentLocked(); err != nil {
			return err
		}
	}
	if t.segBytes > 0 && t.segBytes+int64(len(line)) > t.segmentBytes {
		if err := t.rotateLocked(); err != nil {
			return err
		}
	}
	if _, err := t.buf.Write(line); err != nil {
		return err
	}
	t.segBytes += int64(len(line))
	t.written.Add(1)
	return nil
}

func (t *Tracer) openSegmentLocked() error {
	for {
		name := fmt.Sprintf("%s/tracekit-%020d-%06d.ndjson", t.dir, t.startNS, t.segSeq)
		t.segSeq++
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return err
		}
		t.file = f
		t.buf = bufio.NewWriterSize(f, 64<<10)
		t.segBytes = 0
		t.segments.Add(1)
		return nil
	}
}

func (t *Tracer) rotateLocked() error {
	if t.buf != nil {
		if err := t.buf.Flush(); err != nil {
			return err
		}
	}
	if t.file != nil {
		if err := t.file.Close(); err != nil {
			return err
		}
	}
	t.file = nil
	t.buf = nil
	return t.openSegmentLocked()
}

func (t *Tracer) flushBufLocked() {
	if t.buf != nil {
		if err := t.buf.Flush(); err != nil {
			t.writeErrors.Add(1)
			t.lastErr = err
		}
	}
}

// Flush synchronously drains the ring and flushes the segment writer. It is a
// no-op when persistence is disabled and returns ErrClosed after Close.
func (t *Tracer) Flush() error {
	if t == nil {
		return nil
	}
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.closed.Load() {
		return ErrClosed
	}
	if t.dir == "" {
		return nil
	}
	t.drainAllLocked()
	t.flushBufLocked()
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

// Close stops the background writer, drains the ring, flushes and closes the
// current segment. It is safe to call more than once.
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
		// A memory-only tracer (Dir == "") has no sink. Draining it would
		// attempt to open a segment under the empty path and fail on systems
		// where the working directory root is not writable.
		if t.dir != "" {
			t.drainAllLocked()
			if t.buf != nil {
				if err := t.buf.Flush(); err != nil {
					t.writeErrors.Add(1)
					t.lastErr = err
				}
			}
			if t.file != nil {
				if err := t.file.Close(); err != nil {
					t.lastErr = err
				}
				t.file = nil
				t.buf = nil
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

// Stats returns the default tracer's counters.
func DefaultStats() Stats {
	return defaultTracer.Load().Stats()
}
