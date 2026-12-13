// Package tkdiag holds the byte-budgeted clipping and quoting helpers shared
// by tracekit's diagnostics.
//
// The core package, the Go SDK and the CLI all embed caller-supplied values
// (environment variables, flags, filter operands) in error messages. Quoting
// them without a budget would let one malformed megabyte-sized argument flood
// logs, so every layer clips at the same limit and marks the cut with "...".
package tkdiag

import "strconv"

// MaxValueBytes bounds how much of a caller-supplied value an error message
// quotes. Filesystem paths are intentionally not clipped: an error that cannot
// name the file is harder to act on than a long line.
const MaxValueBytes = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune. The
// result is not marked; callers that echo the value add their own marker.
func Clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// Quote renders s as a Go-quoted string of at most MaxValueBytes bytes. Long
// values keep a "..." marker so the reader can tell that the displayed text is
// not the whole input. Short values match strconv.Quote exactly.
func Quote(s string) string {
	if len(s) <= MaxValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(Clip(s, MaxValueBytes-len(marker)) + marker)
}
