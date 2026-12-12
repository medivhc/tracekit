// Package workload defines the fixed trace event corpus used by the P17
// ingest and query benchmarks.
//
// The same Sample sequence feeds both paths: EmitAll writes it through the
// tracer's ring/NDJSON writer, while WriteNDJSON materializes it as the exact
// on-disk format consumed by Scan/Query and the SQLite bridge. Keeping the
// generator in one place means an ingest number and a query number always
// describe the same events.
package workload

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit"
)

const (
	// DefaultEvents matches the 20k-event corpus used by the T-05 query and P5
	// bridge baselines, so this round is directly comparable. Use the -events
	// flag to scale the corpus without changing the generator.
	DefaultEvents = 20_000
	// DefaultSegmentBytes keeps the default corpus at one NDJSON segment,
	// matching the previous 20k query benchmark.
	DefaultSegmentBytes = 8 << 20
)

// BaseTime is fixed so timestamps, time windows and line bytes are
// reproducible across runs.
var BaseTime = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

// Sample is one event in the fixed workload. The named fields cover the three
// event families; only the fields for Sample.Event are used.
type Sample struct {
	Index    int
	Level    tracekit.Level
	Event    string
	TimeNS   int64
	TraceID  uint64
	SpanID   uint64
	ParentID uint64

	Method string
	Path   string
	Peer   string
	Queue  string
	Reason string
	Op     string
	Table  string

	Status int64
	Len    int64
	Dur    int64
	Bytes  int64
	Rows   int64
	OK     bool
}

// At returns the deterministic sample at index i. The mix is 60% HTTP,
// 20% queue and 20% database; roughly 8% warn, 2% error and 7% debug.
func At(i int) Sample {
	s := Sample{
		Index:   i,
		Level:   tracekit.LevelInfo,
		TimeNS:  BaseTime.Add(time.Duration(i) * time.Millisecond).UnixNano(),
		TraceID: 0x1000000 + uint64(i/4),
		SpanID:  0x2000000 + uint64(i),
	}
	if i%4 != 0 {
		s.ParentID = s.SpanID - 1
	}
	switch {
	case i%50 == 0:
		s.Level = tracekit.LevelError
	case i%10 == 0:
		s.Level = tracekit.LevelWarn
	case i%13 == 0:
		s.Level = tracekit.LevelDebug
	}

	switch {
	case i%5 < 3: // 60% HTTP
		s.Event = "http.request"
		s.Method = "GET"
		s.Path = fmt.Sprintf("/api/v1/items/%d", i%1000)
		s.Peer = fmt.Sprintf("10.0.%d.%d", i%250, (i/250)%250)
		s.Status = 200
		switch {
		case i%50 == 0:
			s.Status = 500
		case i%17 == 0:
			s.Status = 404
		}
		s.Dur = int64(i%23+1) * int64(time.Millisecond)
		s.Bytes = int64(512 + i%4096)
	case i%5 == 3: // 20% queue
		s.Event = "queue.drop"
		s.Queue = "inbound"
		if i%2 == 0 {
			s.Queue = "outbound"
		}
		s.Len = int64(i % 8192)
		s.Reason = "backpressure"
		s.Dur = int64(i%7) * int64(time.Millisecond)
	default: // 20% database
		s.Event = "db.query"
		s.Op = "select"
		s.Table = "items"
		s.Rows = int64(i % 500)
		s.Dur = int64(i%11) * int64(time.Millisecond)
		s.OK = i%97 != 0
	}
	return s
}

// Emit writes the sample through the tracer's normal emit path. It uses
// explicit field constructors (no per-sample slice) so the measurement stays
// representative of real call sites.
func (s Sample) Emit(tr *tracekit.Tracer) {
	switch s.Event {
	case "http.request":
		tr.Emit(s.Level, s.Event,
			tracekit.Str("method", s.Method),
			tracekit.Str("path", s.Path),
			tracekit.Int("status", s.Status),
			tracekit.Int("dur", s.Dur),
			tracekit.Int("bytes", s.Bytes),
			tracekit.Str("peer", s.Peer),
		)
	case "queue.drop":
		tr.Emit(s.Level, s.Event,
			tracekit.Str("queue", s.Queue),
			tracekit.Int("len", s.Len),
			tracekit.Str("reason", s.Reason),
			tracekit.Int("dur", s.Dur),
		)
	default:
		tr.Emit(s.Level, s.Event,
			tracekit.Str("op", s.Op),
			tracekit.Str("table", s.Table),
			tracekit.Int("rows", s.Rows),
			tracekit.Int("dur", s.Dur),
			tracekit.Bool("ok", s.OK),
		)
	}
}

// EmitAll emits n samples into tr and returns the number of calls.
func EmitAll(tr *tracekit.Tracer, n int) int {
	for i := 0; i < n; i++ {
		At(i).Emit(tr)
	}
	return n
}

// KV returns the wire key/value object for the sample. It is only used by the
// NDJSON materializer, not by the emit hot path.
func (s Sample) KV() map[string]any {
	switch s.Event {
	case "http.request":
		return map[string]any{
			"method": s.Method,
			"path":   s.Path,
			"status": s.Status,
			"dur":    s.Dur,
			"bytes":  s.Bytes,
			"peer":   s.Peer,
		}
	case "queue.drop":
		return map[string]any{
			"queue":  s.Queue,
			"len":    s.Len,
			"reason": s.Reason,
			"dur":    s.Dur,
		}
	default:
		return map[string]any{
			"op":    s.Op,
			"table": s.Table,
			"rows":  s.Rows,
			"dur":   s.Dur,
			"ok":    s.OK,
		}
	}
}

// Spec describes a materialized corpus.
type Spec struct {
	Dir      string `json:"dir"`
	Events   int    `json:"events"`
	Bytes    int64  `json:"bytes"`
	Segments int    `json:"segments"`
	SHA256   string `json:"sha256"`
}

type wireEvent struct {
	Version int            `json:"v"`
	TS      string         `json:"ts"`
	TSNS    int64          `json:"ts_ns"`
	Level   string         `json:"level"`
	Trace   string         `json:"trace"`
	Span    string         `json:"span"`
	Parent  string         `json:"parent"`
	Event   string         `json:"event"`
	KV      map[string]any `json:"kv"`
}

func wireOf(s Sample) wireEvent {
	return wireEvent{
		Version: 1,
		TS:      time.Unix(0, s.TimeNS).UTC().Format(time.RFC3339Nano),
		TSNS:    s.TimeNS,
		Level:   s.Level.String(),
		Trace:   wireID(s.TraceID),
		Span:    wireID(s.SpanID),
		Parent:  wireID(s.ParentID),
		Event:   s.Event,
		KV:      s.KV(),
	}
}

func wireID(id uint64) string {
	if id == 0 {
		return "0"
	}
	return fmt.Sprintf("0x%x", id)
}

// WriteNDJSON materializes the fixed workload as tracekit segment files and
// returns a spec with the byte count and SHA-256 of the exact bytes written.
// Existing files produced by this package (same fixed timestamp prefix) are
// removed first so repeated runs do not mix corpora.
func WriteNDJSON(dir string, events int, segmentBytes int64) (Spec, error) {
	if events <= 0 {
		events = DefaultEvents
	}
	if segmentBytes <= 0 {
		segmentBytes = DefaultSegmentBytes
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Spec{}, err
	}
	prefix := fmt.Sprintf("tracekit-%020d-", BaseTime.Unix())
	old, err := filepath.Glob(filepath.Join(dir, prefix+"*.ndjson"))
	if err != nil {
		return Spec{}, err
	}
	for _, name := range old {
		if err := os.Remove(name); err != nil {
			return Spec{}, err
		}
	}

	spec := Spec{Dir: dir, Events: events}
	hash := sha256.New()
	var (
		file     *os.File
		w        *bufio.Writer
		segBytes int64
	)
	open := func() error {
		name := filepath.Join(dir, prefix+fmt.Sprintf("%06d.ndjson", spec.Segments))
		f, err := os.Create(name)
		if err != nil {
			return err
		}
		file, w = f, bufio.NewWriterSize(f, 256<<10)
		segBytes = 0
		spec.Segments++
		return nil
	}
	if err := open(); err != nil {
		return spec, err
	}
	for i := 0; i < events; i++ {
		line, err := json.Marshal(wireOf(At(i)))
		if err != nil {
			return spec, err
		}
		line = append(line, '\n')
		if _, err := w.Write(line); err != nil {
			return spec, err
		}
		if _, err := hash.Write(line); err != nil {
			return spec, err
		}
		spec.Bytes += int64(len(line))
		segBytes += int64(len(line))
		if segBytes >= segmentBytes {
			if err := w.Flush(); err != nil {
				return spec, err
			}
			if err := file.Close(); err != nil {
				return spec, err
			}
			if err := open(); err != nil {
				return spec, err
			}
		}
	}
	if err := w.Flush(); err != nil {
		return spec, err
	}
	if err := file.Close(); err != nil {
		return spec, err
	}
	spec.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return spec, nil
}
