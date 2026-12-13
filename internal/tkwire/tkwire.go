// Package tkwire holds the low-level helpers that implement tracekit's
// newline-delimited JSON wire conventions. The library reader, the tail
// follower, the SQLite bridge and the benchmark corpus all consume the same
// files, so line framing and id rendering live here instead of being copied
// into each package.
package tkwire

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"time"
)

// MaxLineBytes bounds one NDJSON line. Events are capped at a few hundred
// bytes by the encoder; anything larger is treated as a corrupt/foreign line
// instead of being allowed to exhaust memory.
const MaxLineBytes = 8 << 20

// ErrLineTooLong is returned by ReadLine when a line exceeds the caller's cap.
// The caller decides whether to skip the rest of the line or abort.
var ErrLineTooLong = errors.New("line too long")

// FormatID renders an event/span/parent id exactly like the NDJSON wire
// format: "0" for the zero id and 0x-prefixed lowercase hex otherwise.
func FormatID(id uint64) string {
	return string(AppendID(nil, id))
}

// AppendID appends the wire form of id to dst without allocating. It is the
// allocation-free form used by the NDJSON encoder on the hot path.
func AppendID(dst []byte, id uint64) []byte {
	if id == 0 {
		return append(dst, '0')
	}
	dst = append(dst, '0', 'x')
	return strconv.AppendUint(dst, id, 16)
}

// FormatTimeNS renders a Unix-nanosecond timestamp in the RFC3339Nano form
// used by the ts field, the CSV exporter, the CLI and the benchmark corpus.
func FormatTimeNS(ns int64) string {
	return time.Unix(0, ns).UTC().Format(time.RFC3339Nano)
}

// TrimLine removes trailing newlines and carriage returns. Lines produced by
// ReadLine carry at most one of each, but trimming all of them keeps callers
// that supply their own framing (for example a whole in-memory buffer) safe.
// The returned slice aliases line.
func TrimLine(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}

// ReadLine reads one newline-terminated line with a hard size cap. complete is
// false when EOF arrived before the newline (a partial line still being
// written). consumed is the number of bytes taken from the reader, including
// bytes of an oversized line that are not returned. The returned slice does
// not alias the reader buffer.
func ReadLine(r *bufio.Reader, max int) (line []byte, complete bool, consumed int, err error) {
	for {
		frag, err := r.ReadSlice('\n')
		consumed += len(frag)
		if len(line)+len(frag) > max {
			return nil, false, consumed, ErrLineTooLong
		}
		line = append(line, frag...)
		switch err {
		case nil:
			return line, true, consumed, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if len(line) == 0 {
				return nil, false, consumed, io.EOF
			}
			return line, false, consumed, nil
		default:
			return nil, false, consumed, err
		}
	}
}

// ReadRecord reads one line and always leaves the reader positioned after a
// newline (or at EOF). Unlike ReadLine, an oversized line is drained instead of
// being left for the caller: oversized is true, line is nil, complete is true
// and consumed counts every byte of the discarded record. A partial final line
// is returned with complete=false so incremental readers can leave it for the
// next pass.
//
// The bridge ingester, the tail follower and the index builder all need the
// drain-and-count behavior, so it lives here instead of in each caller.
func ReadRecord(r *bufio.Reader, max int) (line []byte, consumed int64, complete, oversized bool, err error) {
	var buf []byte
	for {
		frag, e := r.ReadSlice('\n')
		consumed += int64(len(frag))
		if len(buf)+len(frag) > max {
			// Drain the rest of this record, bounded by the caller's reader.
			for e == bufio.ErrBufferFull {
				frag, e = r.ReadSlice('\n')
				consumed += int64(len(frag))
			}
			switch e {
			case nil, io.EOF:
				return nil, consumed, true, true, nil
			default:
				return nil, consumed, false, true, e
			}
		}
		buf = append(buf, frag...)
		switch e {
		case nil:
			return buf, consumed, true, false, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if len(buf) == 0 {
				return nil, consumed, false, false, io.EOF
			}
			return buf, consumed, false, false, nil
		default:
			return nil, consumed, false, false, e
		}
	}
}
