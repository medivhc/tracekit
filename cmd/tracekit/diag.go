package main

import "medivhc/tracekit/internal/tktext"

// maxDiagValueBytes is the CLI diagnostic clipping budget. It aliases
// tktext.MaxValueBytes so the CLI, the core library and tracekitx cannot drift
// apart.
const maxDiagValueBytes = tktext.MaxValueBytes

// clipDiag shortens s to at most n bytes without splitting a UTF-8 rune. The
// rule is shared with the core library and tracekitx through internal/tktext.
func clipDiag(s string, n int) string { return tktext.Clip(s, n) }

// quoteDiag renders s as a quoted string of at most tktext.MaxValueBytes bytes,
// marking a cut with "...". Short values match %q exactly. CLI flags that echo
// a caller-supplied value (event globs, levels, kv filters, relative durations)
// use it so a shell typo cannot turn one diagnostic into kilobytes of output;
// paths are deliberately left whole.
func quoteDiag(s string) string { return tktext.Quote(s) }
