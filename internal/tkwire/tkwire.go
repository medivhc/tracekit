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
	if id == 0 {
		return "0"
	}
	return "0x" + strconv.FormatUint(id, 16)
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

// DrainLine discards the remainder of an oversized line after ReadLine
// returned ErrLineTooLong, leaving the reader positioned at the start of the
// next line. EOF is treated as success: a writer may have stopped mid-line.
func DrainLine(r *bufio.Reader) error {
	for {
		_, err := r.ReadSlice('\n')
		switch {
		case err == nil:
			return nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return nil
		default:
			return err
		}
	}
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
