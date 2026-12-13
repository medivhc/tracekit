// Package diag contains the small text helpers that keep diagnostics bounded.
// The core library, the CLI and the Go SDK all echo caller-supplied values in
// error messages, so they share one clipping/quoting policy instead of keeping
// byte-identical copies in each package.
package diag

import "strconv"

// MaxValueBytes bounds how much of a caller-supplied value a diagnostic quotes.
// Filesystem paths are intentionally not clipped: an error that cannot name the
// file is harder to act on than a long line. Everything else (formats, levels,
// filter values, environment input) is clipped so a malformed megabyte-sized
// argument cannot turn one error into a megabyte of diagnostics.
const MaxValueBytes = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune when the
// cut lands inside one. A non-positive n yields "".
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
