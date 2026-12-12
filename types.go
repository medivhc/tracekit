// Package tracekit is the fleet-wide, zero-dependency trace/event library.
//
// The hot path (Emit / EmitSpan) is designed to be non-blocking and
// allocation-free: events are copied into a pre-allocated ring buffer of
// fixed-size slots. A background writer drains the ring into rotated NDJSON
// segment files (the default Backend) or into any custom Sink configured
// through Config.Backend. Events that cannot be kept (ring full and not
// consumed, or a slot contended by a reader) are counted in Stats().Dropped.
package tracekit

import (
	"errors"
	"math"
	"time"
)

// ErrClosed is returned by operations that require a live tracer after Close.
var ErrClosed = errors.New("tracekit: closed")

// Level is the severity of an event. Lower values are more verbose.
type Level uint8

const (
	LevelTrace Level = iota
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

var levelNames = [...]string{
	"trace",
	"debug",
	"info",
	"warn",
	"error",
	"fatal",
}

// String returns the lowercase wire name of the level.
func (l Level) String() string {
	if int(l) < len(levelNames) {
		return levelNames[l]
	}
	return "unknown"
}

// ParseLevel parses a level name (case-insensitive aliases are handled by the
// CLI, not here).
func ParseLevel(s string) (Level, bool) {
	for i, name := range levelNames {
		if name == s {
			return Level(i), true
		}
	}
	switch s {
	case "warning":
		return LevelWarn, true
	case "err":
		return LevelError, true
	case "critical", "crit":
		return LevelFatal, true
	}
	return LevelTrace, false
}

// FieldKind is the wire type of a Field. The zero value is a string.
type FieldKind uint8

const (
	KindString FieldKind = iota
	KindInt
	KindUint
	KindBool
	KindFloat
	KindDuration
)

// Field is a single structured key/value pair. It deliberately contains no
// interface{} so that constructing and emitting fields stays allocation-free.
type Field struct {
	Key  string
	Str  string
	Int  int64
	Kind FieldKind
}

// Str builds a string field.
func Str(key, value string) Field { return Field{Key: key, Str: value} }

// Int builds a signed integer field.
func Int(key string, value int64) Field { return Field{Key: key, Int: value, Kind: KindInt} }

// Uint builds an unsigned integer field.
func Uint(key string, value uint64) Field { return Field{Key: key, Int: int64(value), Kind: KindUint} }

// Bool builds a boolean field.
func Bool(key string, value bool) Field {
	var v int64
	if value {
		v = 1
	}
	return Field{Key: key, Int: v, Kind: KindBool}
}

// Float builds a floating point field.
func Float(key string, value float64) Field {
	return Field{Key: key, Int: int64(math.Float64bits(value)), Kind: KindFloat}
}

// Dur builds a duration field, encoded as integer nanoseconds.
func Dur(key string, value time.Duration) Field {
	return Field{Key: key, Int: int64(value), Kind: KindDuration}
}

// Event is the decoded form of one trace event. It is used by Snapshot and by
// the query API; it is not used on the emit path.
type Event struct {
	Version   int
	Time      time.Time
	TimeNS    int64
	Level     Level
	TraceID   uint64
	SpanID    uint64
	ParentID  uint64
	Name      string
	KV        map[string]any
	Truncated bool
}

// Span identifies a unit of work. TraceID is shared by all spans in a trace,
// ParentID points at the enclosing span (zero for a root span).
//
// Span is a small value type. Pass it across package boundaries by value or
// through context (StartSpanContext / SpanFromContext); no global lookup is
// required and no allocation is involved.
type Span struct {
	TraceID  uint64
	ID       uint64
	ParentID uint64
	StartNS  int64
}

// IsZero reports whether s is the zero span.
func (s Span) IsZero() bool { return s.ID == 0 }

// Stats is a point-in-time counters snapshot.
type Stats struct {
	Capacity    int
	Emitted     uint64 // events accepted into the ring (write position)
	Dropped     uint64 // events not retained (ring overwrite or slot contention)
	Truncated   uint64 // events whose kv payload did not fit into the slot
	Written     uint64 // NDJSON lines successfully handed to the segment writer
	WriteErrors uint64
	Rejected    uint64 // Emit calls after Close (not accepted into the ring)
	RingLen     int
	Segments    uint64
	Persist     bool
	Closed      bool
}

// Config controls a Tracer. The zero value is usable: 64k events, memory only.
type Config struct {
	// Capacity is the number of events kept in the ring. It is rounded up to
	// a power of two. Default 65536.
	Capacity int

	// Dir enables the default NDJSON backend and names its output directory.
	// Empty means memory only (Snapshot is still available, but nothing is
	// written to disk) unless Backend is set.
	Dir string

	// Backend replaces the default NDJSON storage backend. When nil, a
	// non-empty Dir selects NDJSONBackend and an empty Dir keeps the tracer
	// memory-only. A non-nil Backend is opened once by Init; see docs/backends.md.
	Backend Backend

	// SegmentBytes is the approximate maximum size of one NDJSON segment
	// before rotation. Default 8 MiB. It is passed to Backend as well.
	SegmentBytes int64

	// FlushInterval is the background drain/flush period. Default 100ms.
	FlushInterval time.Duration

	// MinLevel filters events below this level before they touch the ring.
	// Default LevelTrace (keep everything).
	MinLevel Level
}
