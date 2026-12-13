// Package tkwire holds the low-level helpers that implement tracekit's
// newline-delimited JSON wire conventions. The library reader, the tail
// follower, the SQLite bridge and the benchmark corpus all consume the same
// files, so line framing and id rendering live here instead of being copied
// into each package.
package tkwire

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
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

// FormatValue renders a decoded kv value the way the event text and logfmt
// views do: bare for scalars, quoted only when ambiguous, compact JSON for
// composite values. It matches the Python SDK's group-key rendering.
func FormatValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return QuoteValue(x)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'g', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	default:
		if b, err := json.Marshal(x); err == nil {
			return string(b)
		}
		return fmt.Sprint(x)
	}
}

// QuoteValue keeps simple values bare (queue=inbound) and quotes anything
// containing whitespace or separators so the line stays parseable by eye and
// by shell tools.
func QuoteValue(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"'=\\") {
		return strconv.Quote(s)
	}
	return s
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
