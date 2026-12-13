package tracekit

import "medivhc/tracekit/internal/tktext"

// maxErrorValueBytes is the diagnostic clipping budget. It aliases
// tktext.MaxValueBytes so this package, the core library and the CLI cannot
// drift apart.
const maxErrorValueBytes = tktext.MaxValueBytes

// clipDiagnostic shortens s to at most n bytes without splitting a UTF-8 rune.
// The implementation lives in internal/tktext so the CLI and the Go SDK clip
// exactly the same way; this name stays for the call sites in this package.
func clipDiagnostic(s string, n int) string { return tktext.Clip(s, n) }

// quoteDiagnostic renders s as a Go-quoted string of at most
// tktext.MaxValueBytes bytes, marking a cut with "...". Callers pass
// user-supplied operands (formats, columns, levels, filter values) and keep
// filesystem paths whole.
func quoteDiagnostic(s string) string { return tktext.Quote(s) }
