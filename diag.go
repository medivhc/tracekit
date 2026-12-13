package tracekit

import "medivhc/tracekit/internal/tkdiag"

// maxErrorValueBytes bounds how much of a user-supplied value an error message
// quotes. Filesystem paths are intentionally not clipped: an error that cannot
// name the file is harder to act on than a long line. Everything else
// (formats, columns, levels, filter values, environment input) is clipped so a
// malformed megabyte-sized argument cannot turn one error into a megabyte of
// diagnostics.
const maxErrorValueBytes = tkdiag.MaxValueBytes

// clipDiagnostic shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiagnostic(s string, n int) string {
	return tkdiag.Clip(s, n)
}

// quoteDiagnostic renders s as a Go-quoted string of at most
// maxErrorValueBytes bytes. Long values keep a "..." marker so the reader can
// tell that the displayed text is not the whole input.
func quoteDiagnostic(s string) string {
	return tkdiag.Quote(s)
}
