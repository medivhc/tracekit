package tracekitx

import "strconv"

// maxErrorValueBytes matches the core package's error-value budget. Paths and
// other operands stay whole; only string inputs that are echoed because they
// were invalid are clipped.
const maxErrorValueBytes = 120

// errValue quotes a user-supplied value for an error message, clipping it to
// maxErrorValueBytes and marking the cut with "...". It keeps a malformed
// multi-megabyte environment variable from flooding logs.
func errValue(s string) string {
	if len(s) <= maxErrorValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(Clip(s, maxErrorValueBytes-len(marker)) + marker)
}
