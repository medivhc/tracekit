package main

import "medivhc/tracekit/internal/diag"

// maxDiagValueBytes matches the core and tracekitx error-value budget. CLI
// flags that echo a caller-supplied value (event globs, levels, kv filters,
// relative durations) are clipped so a shell typo cannot turn one diagnostic
// into kilobytes of output. Paths are deliberately left whole: an error that
// cannot name the file is harder to act on.
const maxDiagValueBytes = diag.MaxValueBytes

// clipDiag shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiag(s string, n int) string { return diag.Clip(s, n) }

// quoteDiag renders s as a quoted string of at most maxDiagValueBytes bytes,
// marking a cut with "...". Short values match %q exactly.
func quoteDiag(s string) string { return diag.Quote(s) }
