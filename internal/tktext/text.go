// Package tktext holds the small text helpers shared by the core library, the
// command-line tool and the Go SDK.
//
// Diagnostic quoting is security-relevant: an error message must bound how much
// caller-supplied input it echoes, and a clipped UTF-8 string must stay valid.
// Event/CSV rendering also needs one rule for when a bare value has to be
// quoted. Keeping a single implementation stops the three layers from drifting
// apart as their constants and error messages evolve.
package tktext

import (
	"strconv"
	"strings"
)

// DiagnosticLimit is the number of bytes an error message may echo from one
// user-supplied value. The core package, the CLI and the SDK all use it so a
// value accepted by one layer is reported the same way by the others.
const DiagnosticLimit = 120

// Clip shortens s to at most n bytes without splitting a UTF-8 rune when the
// cut lands inside one. The result is not marked; callers decide whether to add
// an ellipsis. n <= 0 yields "".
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

// Quote renders s as a Go-quoted string of at most limit bytes, marking a cut
// with "...". Short values match strconv.Quote exactly. A limit smaller than
// the marker still yields a quoted marker; callers pass a diagnostic budget
// such as DiagnosticLimit.
func Quote(s string, limit int) string {
	if len(s) <= limit {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(Clip(s, limit-len(marker)) + marker)
}

// BareOrQuoted keeps simple values bare (path=/a, queue=inbound) and quotes
// anything empty or containing whitespace, a quote, '=' or '\'. It is the
// shared rule for rendering kv values and group keys in human output, so a
// line stays parseable by eye and by shell tools.
func BareOrQuoted(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"'=\\") {
		return strconv.Quote(s)
	}
	return s
}
