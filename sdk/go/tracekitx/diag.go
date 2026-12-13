package tracekitx

import "medivhc/tracekit/internal/tkdiag"

// maxErrorValueBytes matches the core package's error-value budget. Paths and
// other operands stay whole; only string inputs that are echoed because they
// were invalid are clipped.
const maxErrorValueBytes = tkdiag.MaxValueBytes

// errValue quotes a user-supplied value for an error message, clipping it to
// maxErrorValueBytes and marking the cut with "...". It keeps a malformed
// multi-megabyte environment variable from flooding logs.
func errValue(s string) string {
	return tkdiag.Quote(s)
}
