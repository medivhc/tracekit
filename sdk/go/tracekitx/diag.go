package tracekitx

import "medivhc/tracekit/internal/tktext"

// maxErrorValueBytes is the diagnostics budget for values echoed back to the
// caller. It aliases tktext.MaxValueBytes so this package, the core library and
// the CLI share one clipping rule.
const maxErrorValueBytes = tktext.MaxValueBytes

// errValue quotes a user-supplied value for an error message, clipping it to
// tktext.MaxValueBytes and marking the cut with "...". It keeps a malformed
// multi-megabyte environment variable from flooding logs. The clipping and
// quoting rules are shared with the core library and the CLI through
// internal/tktext so all three render the same operand the same way.
func errValue(s string) string { return tktext.Quote(s) }
