package tracekit

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultCapacity    = 65536
	defaultSegmentSize = 8 << 20
	defaultFlushPeriod = 100 * time.Millisecond

	maxKVBytes   = 256
	maxNameBytes = 48

	flagKVTruncated   = 1 << 0
	flagNameTruncated = 1 << 1
)

// ringSlot is one fixed-size slot. Keeping every event in a pre-allocated slot
// is what makes Emit allocation-free: no map, no interface, no growing slice.
type ringSlot struct {
	mu sync.Mutex

	pos     uint64
	ts      int64
	trace   uint64
	span    uint64
	parent  uint64
	level   Level
	flags   uint8
	nameLen uint8
	kvLen   uint16
	name    [maxNameBytes]byte
	kv      [maxKVBytes]byte
}

// Tracer owns one ring, its identifiers and (optionally) the NDJSON sink.
type Tracer struct {
	capacity uint64
	mask     uint64
	slots    []ringSlot

	writePos  atomic.Uint64
	readPos   atomic.Uint64
	dropped   atomic.Uint64
	truncated atomic.Uint64
	rejected  atomic.Uint64
	inflight  atomic.Int64
	closed    atomic.Bool

	minLevel Level

	idBase    uint64
	idCounter atomic.Uint64

	// Persistence. All fields below are protected by flushMu except the
	// atomics and the immutable config copied at Init.
	dir           string
	persist       bool
	sink          Sink
	flushInterval time.Duration
	flushMu       sync.Mutex
	lineBuf       []byte
	lastErr       error
	written       atomic.Uint64
	writeErrors   atomic.Uint64
	stop          chan struct{}
	wg            sync.WaitGroup
	closeOnce     sync.Once
	closeErr      error
}

var defaultTracer atomic.Pointer[Tracer]

// Init creates a tracer, makes it the process default and returns it. Calling
// Init again replaces the default pointer; the caller remains responsible for
// closing the previous tracer. A non-empty Config.Dir enables persistence.
//
// Zero or negative sizes select defaults (65536 events, 8 MiB segments,
// 100ms flush). Only negative sizes are rejected, naming the field and the
// accepted range:
//
//	t, err := tracekit.Init(tracekit.Config{Dir: "./out"})
//	if err != nil {
//	    return fmt.Errorf("init tracing: %w", err)
//	}
//	defer t.Close()
func Init(cfg Config) (*Tracer, error) {
	if cfg.Capacity < 0 {
		return nil, fmt.Errorf("tracekit: init: capacity must be >= 0, got %d (0 uses the %d-event default)", cfg.Capacity, defaultCapacity)
	}
	if cfg.SegmentBytes < 0 {
		return nil, fmt.Errorf("tracekit: init: segment bytes must be >= 0, got %d (0 uses the %d-byte default)", cfg.SegmentBytes, defaultSegmentSize)
	}
	if cfg.FlushInterval < 0 {
		return nil, fmt.Errorf("tracekit: init: flush interval must be >= 0, got %s (0 uses the %s default)", cfg.FlushInterval, defaultFlushPeriod)
	}
	capacity := cfg.Capacity
	if capacity <= 0 {
		capacity = defaultCapacity
	}
	n := 1
	for n < capacity {
		n <<= 1
	}
	capacity = n

	segBytes := cfg.SegmentBytes
	if segBytes <= 0 {
		segBytes = defaultSegmentSize
	}
	period := cfg.FlushInterval
	if period <= 0 {
		period = defaultFlushPeriod
	}

	t := &Tracer{
		capacity:      uint64(capacity),
		mask:          uint64(capacity - 1),
		slots:         make([]ringSlot, capacity),
		minLevel:      cfg.MinLevel,
		dir:           cfg.Dir,
		flushInterval: period,
		idBase:        randomBase(),
		lineBuf:       make([]byte, 0, 1024),
	}

	backend := cfg.Backend
	if backend == nil && t.dir != "" {
		backend = NDJSONBackend{}
	}
	if backend != nil {
		sink, err := backend.Open(BackendConfig{
			Dir:          t.dir,
			SegmentBytes: segBytes,
			StartNS:      time.Now().UnixNano(),
		})
		if err != nil {
			return nil, err
		}
		if sink == nil {
			return nil, fmt.Errorf("tracekit: init: backend %T returned a nil sink; Backend.Open must return a Sink or an error", backend)
		}
		t.sink = sink
		t.persist = true
		t.stop = make(chan struct{})
		t.wg.Add(1)
		go t.flushLoop()
	}

	defaultTracer.Store(t)
	return t, nil
}

// Default returns the tracer installed by the last Init, or nil.
func Default() *Tracer { return defaultTracer.Load() }

func randomBase() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		v := binary.LittleEndian.Uint64(b[:])
		if v != 0 {
			return v
		}
	}
	return uint64(time.Now().UnixNano()) | 1<<63
}

// newID is only used when creating spans, never on the emit path.
func (t *Tracer) newID() uint64 {
	return t.idBase + t.idCounter.Add(1)
}

// Emit records a plain event. It is safe for concurrent use and never blocks.
func (t *Tracer) Emit(level Level, event string, kv ...Field) {
	t.emit(0, 0, 0, level, event, kv)
}

// EmitSpan records an event attached to span s.
func (t *Tracer) EmitSpan(s Span, level Level, event string, kv ...Field) {
	t.emit(s.TraceID, s.ID, s.ParentID, level, event, kv)
}

// Emit records on the process default tracer. It is a no-op before Init.
func Emit(level Level, event string, kv ...Field) {
	defaultTracer.Load().emit(0, 0, 0, level, event, kv)
}

// EmitSpan records on the process default tracer. It is a no-op before Init.
func EmitSpan(s Span, level Level, event string, kv ...Field) {
	defaultTracer.Load().emit(s.TraceID, s.ID, s.ParentID, level, event, kv)
}

func (t *Tracer) emit(traceID, spanID, parentID uint64, level Level, name string, kv []Field) {
	if t == nil || level < t.minLevel {
		return
	}
	// Register as an in-flight writer so Close can wait for a consistent final
	// ring state. The closed check must happen after the increment, otherwise
	// an Emit could slip past Close's drain.
	t.inflight.Add(1)
	if t.closed.Load() {
		t.inflight.Add(-1)
		t.rejected.Add(1)
		return
	}
	pos := t.writePos.Add(1) - 1
	s := &t.slots[pos&t.mask]
	if !s.mu.TryLock() {
		// A reader currently owns this slot. Dropping the event is the only
		// non-blocking choice; a background writer will catch up next tick.
		t.inflight.Add(-1)
		t.dropped.Add(1)
		return
	}
	if r := t.readPos.Load(); pos >= r+t.capacity {
		// The event that lived in this slot has not been consumed yet and is
		// about to be overwritten: count exactly one loss for it.
		t.dropped.Add(1)
	}

	s.pos = pos
	s.ts = time.Now().UnixNano()
	s.trace = traceID
	s.span = spanID
	s.parent = parentID
	s.level = level
	s.flags = 0

	n := len(name)
	if n > maxNameBytes {
		n = maxNameBytes
		s.flags |= flagNameTruncated
	}
	s.nameLen = uint8(n)
	copy(s.name[:], name[:n])

	buf := s.kv[:0]
	ok := true
	for i := range kv {
		start := len(buf)
		if i > 0 {
			if len(buf)+1 > maxKVBytes {
				ok = false
				break
			}
			buf = append(buf, ',')
		}
		var good bool
		buf, good = appendField(buf, kv[i])
		if !good {
			buf = buf[:start]
			ok = false
			break
		}
	}
	s.kvLen = uint16(len(buf))
	if !ok {
		s.flags |= flagKVTruncated
		t.truncated.Add(1)
	}
	s.mu.Unlock()
	t.inflight.Add(-1)
}

// Snapshot returns the events currently resident in the ring, oldest first. It
// never blocks: slots being written by a concurrent Emit are skipped.
func (t *Tracer) Snapshot() []Event {
	if t == nil {
		return nil
	}
	w := t.writePos.Load()
	start := uint64(0)
	if w > t.capacity {
		start = w - t.capacity
	}
	out := make([]Event, 0, int(w-start))
	for p := start; p < w; p++ {
		s := &t.slots[p&t.mask]
		if !s.mu.TryLock() {
			continue
		}
		if s.pos == p {
			out = append(out, eventFromSlot(s))
		}
		s.mu.Unlock()
	}
	return out
}

func eventFromSlot(s *ringSlot) Event {
	ev := Event{
		Version:   1,
		Time:      time.Unix(0, s.ts),
		TimeNS:    s.ts,
		Level:     s.level,
		TraceID:   s.trace,
		SpanID:    s.span,
		ParentID:  s.parent,
		Name:      string(s.name[:s.nameLen]),
		Truncated: s.flags != 0,
	}
	ev.KV = decodeKV(s.kv[:s.kvLen])
	return ev
}

// Stats returns a consistent-enough counter snapshot.
func (t *Tracer) Stats() Stats {
	if t == nil {
		return Stats{}
	}
	w := t.writePos.Load()
	r := t.readPos.Load()
	var ringLen uint64
	if w > r {
		ringLen = w - r
		if ringLen > t.capacity {
			ringLen = t.capacity
		}
	}
	var segments uint64
	if reporter, ok := t.sink.(SinkStatser); ok {
		segments = reporter.SinkStats().Segments
	}
	return Stats{
		Capacity:    int(t.capacity),
		Emitted:     w,
		Dropped:     t.dropped.Load(),
		Truncated:   t.truncated.Load(),
		Written:     t.written.Load(),
		WriteErrors: t.writeErrors.Load(),
		Rejected:    t.rejected.Load(),
		RingLen:     int(ringLen),
		Segments:    segments,
		Persist:     t.persist,
		Closed:      t.closed.Load(),
	}
}

// NewSpan creates a child span. If parent is the zero span, a new trace is
// started; otherwise the trace id is inherited and the parent link is set.
func (t *Tracer) NewSpan(parent Span) Span {
	var s Span
	if parent.ID == 0 {
		s.TraceID = t.newID()
	} else {
		s.TraceID = parent.TraceID
		s.ParentID = parent.ID
	}
	s.ID = t.newID()
	s.StartNS = time.Now().UnixNano()
	return s
}

// StartSpan creates a span and emits a span.start event.
func (t *Tracer) StartSpan(parent Span, name string) Span {
	s := t.NewSpan(parent)
	t.EmitSpan(s, LevelInfo, "span.start", Str("name", name))
	return s
}

// End emits span.end with the elapsed duration.
func (t *Tracer) End(s Span) {
	var d time.Duration
	if s.StartNS != 0 {
		d = time.Duration(time.Now().UnixNano() - s.StartNS)
	}
	t.EmitSpan(s, LevelInfo, "span.end", Dur("dur", d))
}
