package tracekit

import "medivhc/tracekit/internal/tkvalue"

// maxErrorValueBytes bounds how much of a user-supplied value an error message
// quotes. It mirrors tkvalue.MaxValueBytes so the core, the SDK and the CLI
// share one budget.
const maxErrorValueBytes = tkvalue.MaxValueBytes

// clipDiagnostic shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiagnostic(s string, n int) string {
	return tkvalue.Clip(s, n)
}

// quoteDiagnostic renders s as a Go-quoted string of at most
// maxErrorValueBytes bytes, marking a cut with "...". The implementation is
// shared with the SDK and CLI so all three layers clip identically.
func quoteDiagnostic(s string) string {
	return tkvalue.Quote(s)
}
