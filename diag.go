package tracekit

import "medivhc/tracekit/internal/diag"

// maxErrorValueBytes bounds how much of a user-supplied value an error message
// quotes. It is the same budget the CLI and Go SDK use; see internal/diag.
const maxErrorValueBytes = diag.MaxValueBytes

// clipDiagnostic shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiagnostic(s string, n int) string { return diag.Clip(s, n) }

// quoteDiagnostic renders s as a Go-quoted string of at most
// maxErrorValueBytes bytes. Long values keep a "..." marker so the reader can
// tell that the displayed text is not the whole input.
func quoteDiagnostic(s string) string { return diag.Quote(s) }
