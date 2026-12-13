package tracekit

import "strconv"

// maxErrorValueBytes bounds how much of a user-supplied value an error message
// quotes. Filesystem paths are intentionally not clipped: an error that cannot
// name the file is harder to act on than a long line. Everything else
// (formats, columns, levels, filter values, environment input) is clipped so a
// malformed megabyte-sized argument cannot turn one error into a megabyte of
// diagnostics.
const maxErrorValueBytes = 120

// clipDiagnostic shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiagnostic(s string, n int) string {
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

// quoteDiagnostic renders s as a Go-quoted string of at most
// maxErrorValueBytes bytes. Long values keep a "..." marker so the reader can
// tell that the displayed text is not the whole input.
func quoteDiagnostic(s string) string {
	if len(s) <= maxErrorValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(clipDiagnostic(s, maxErrorValueBytes-len(marker)) + marker)
}
