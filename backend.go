package tracekit

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// BackendConfig is the immutable configuration handed to Backend.Open. It is
// derived from Config at Init time; changing Config afterwards has no effect.
type BackendConfig struct {
	// Dir is the segment/output directory requested by the caller. It may be
	// empty when the backend does not need a directory (for example when it
	// writes to a stream chosen at construction time).
	Dir string
	// SegmentBytes is the requested rotation threshold, already defaulted.
	SegmentBytes int64
	// StartNS is the tracer start time in Unix nanoseconds. The default
	// NDJSON backend embeds it in segment names so files sort by age.
	StartNS int64
}

// Sink is a live persistence target opened by a Backend. tracekit serializes
// all Sink calls: WriteLine is only called from the single drain goroutine
// (or from Flush/Close while that goroutine is stopped), so an implementation
// does not need internal locking.
//
// WriteLine receives one complete NDJSON line, including the trailing '\n'.
// The slice is reused by tracekit after WriteLine returns, so a sink that keeps
// the data must copy it. Returning an error makes tracekit count a write error
// and continue; the hot path is never blocked by a failing sink.
type Sink interface {
	WriteLine(line []byte) error
	Flush() error
	Close() error
}

// SinkStats is a snapshot of backend-specific counters.
type SinkStats struct {
	// Segments is the number of segments/objects created so far. Backends
	// that write a single stream may leave it at zero.
	Segments uint64
}

// SinkStatser is an optional interface for Sinks that expose segment counts.
// When a sink implements it, Stats().Segments reports the value; otherwise the
// counter stays zero.
type SinkStatser interface {
	SinkStats() SinkStats
}

// Backend opens the persistence sink used by Init. Config.Backend is optional:
// when it is nil and Config.Dir is set, tracekit uses NDJSONBackend; when both
// are empty the tracer is memory-only.
//
// Implementations must not retain BackendConfig after Open returns. Open is
// called once per tracer and may return an error, in which case Init fails
// without installing a default tracer.
type Backend interface {
	Open(cfg BackendConfig) (Sink, error)
}

// NDJSONBackend is the default storage backend. It writes newline-delimited
// JSON events into timestamped segment files and rotates them at roughly
// BackendConfig.SegmentBytes.
//
// The wire format is part of tracekit's cross-language contract: the CLI,
// Python Reader and SQLite bridge all read these files unchanged.
type NDJSONBackend struct{}

// Open implements Backend.
func (NDJSONBackend) Open(cfg BackendConfig) (Sink, error) {
	if cfg.Dir == "" {
		return nil, fmt.Errorf("tracekit: NDJSON backend requires a non-empty Config.Dir")
	}
	if err := ensureDir(cfg.Dir); err != nil {
		return nil, fmt.Errorf("tracekit: create segment dir %q: %w", cfg.Dir, err)
	}
	segmentBytes := cfg.SegmentBytes
	if segmentBytes <= 0 {
		segmentBytes = defaultSegmentSize
	}
	startNS := cfg.StartNS
	if startNS == 0 {
		startNS = time.Now().UnixNano()
	}
	return &ndjsonSink{
		dir:          cfg.Dir,
		segmentBytes: segmentBytes,
		startNS:      startNS,
	}, nil
}

// ensureDir creates the output directory.
func ensureDir(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

// ndjsonSink is the default Sink. All mutable fields are guarded by tracekit's
// flushMu; segments is atomic because Stats may read it concurrently.
type ndjsonSink struct {
	dir          string
	segmentBytes int64
	startNS      int64

	segSeq   uint64
	segBytes int64
	file     *os.File
	buf      *bufio.Writer
	segments atomic.Uint64
}

var (
	_ Backend = NDJSONBackend{}
	_ Sink    = (*ndjsonSink)(nil)
)

// WriteLine implements Sink.
func (s *ndjsonSink) WriteLine(line []byte) error {
	if s.file == nil {
		if err := s.openSegment(); err != nil {
			return err
		}
	}
	if s.segmentBytes > 0 && s.segBytes+int64(len(line)) > s.segmentBytes {
		if err := s.rotate(); err != nil {
			return err
		}
	}
	return s.write(line)
}

func (s *ndjsonSink) write(line []byte) error {
	if _, err := s.buf.Write(line); err != nil {
		return err
	}
	s.segBytes += int64(len(line))
	return nil
}

// Flush implements Sink.
func (s *ndjsonSink) Flush() error {
	return s.flushBuffer()
}

// Close implements Sink. It flushes and closes the current segment; repeated
// calls are no-ops.
func (s *ndjsonSink) Close() error {
	firstErr := s.flushBuffer()
	if err := s.closeFile(); err != nil && firstErr == nil {
		firstErr = err
	}
	s.clearSegment()
	return firstErr
}

// SinkStats implements SinkStatser.
func (s *ndjsonSink) SinkStats() SinkStats {
	return SinkStats{Segments: s.segments.Load()}
}

func (s *ndjsonSink) openSegment() error {
	for {
		name := filepath.Join(s.dir, fmt.Sprintf("tracekit-%020d-%06d.ndjson", s.startNS, s.segSeq))
		s.segSeq++
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return err
		}
		s.file = f
		s.buf = bufio.NewWriterSize(f, 64<<10)
		s.segBytes = 0
		s.segments.Add(1)
		return nil
	}
}

// rotate closes the current segment and immediately opens the next one. A
// failure leaves the current segment installed so the caller can retry on the
// next WriteLine, matching Close's flush-then-close ordering.
func (s *ndjsonSink) rotate() error {
	if err := s.flushBuffer(); err != nil {
		return err
	}
	if err := s.closeFile(); err != nil {
		return err
	}
	s.clearSegment()
	return s.openSegment()
}

// flushBuffer flushes the buffered writer, if a segment is open.
func (s *ndjsonSink) flushBuffer() error {
	if s.buf == nil {
		return nil
	}
	return s.buf.Flush()
}

// closeFile closes the current segment file, if open.
func (s *ndjsonSink) closeFile() error {
	if s.file == nil {
		return nil
	}
	return s.file.Close()
}

// clearSegment forgets the current segment after it has been flushed/closed.
func (s *ndjsonSink) clearSegment() {
	s.file = nil
	s.buf = nil
}
