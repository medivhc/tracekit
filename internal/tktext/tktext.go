// Package tktext holds the small text helpers shared by the core library, the
// CLI and the Go SDK: UTF-8-safe byte clipping plus the quoting rules used for
// diagnostic operands and key=value tokens.
//
// The helpers live here so one rule cannot drift into three subtly different
// ones. Before this package existed the core library, cmd/tracekit and
// sdk/go/tracekitx each carried their own copy of the same truncation and
// quoting code, including the 120-byte diagnostic budget.
package tktext

import (
	"strconv"
	"strings"
)

// MaxValueBytes bounds how much of a user-supplied value a diagnostic message
// echoes. Filesystem paths are intentionally exempt at the call sites: an error
// that cannot name the file is harder to act on than a long line. Everything
// else (formats, columns, levels, filter values, environment input) is clipped
// so a malformed megabyte-sized argument cannot turn one error into a megabyte
// of diagnostics.
const MaxValueBytes = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune when the
// cut lands inside one. It does not mark the cut; use Quote for values echoed
// back to the user.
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

// QuoteIfAmbiguous keeps simple values bare (path=/a, queue=inbound) and quotes
// anything that would need escaping inside a key=value token.
func QuoteIfAmbiguous(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"'=\\") {
		return strconv.Quote(s)
	}
	return s
}
