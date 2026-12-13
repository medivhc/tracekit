// Package diag holds the diagnostic-text budget shared by the core library,
// the CLI and the Go SDK. Error messages echo caller-supplied values (levels,
// formats, environment input); these helpers bound that echo so a malformed
// megabyte-sized value cannot turn one error into megabytes of diagnostics.
package diag

import "strconv"

// MaxValueBytes bounds how much of a user-supplied value an error message
// quotes. Filesystem paths are intentionally not clipped: an error that cannot
// name the file is harder to act on than a long line. Everything else
// (formats, columns, levels, filter values, environment input) is clipped.
const MaxValueBytes = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune when the
// cut lands inside one. The result is not marked; callers use it for
// diagnostic fields such as paths and error text.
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
// not the whole input.
func Quote(s string) string {
	if len(s) <= MaxValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(Clip(s, MaxValueBytes-len(marker)) + marker)
}
