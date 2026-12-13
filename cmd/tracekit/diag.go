package main

import "strconv"

// maxDiagValueBytes matches the core and tracekitx error-value budget. CLI
// flags that echo a caller-supplied value (event globs, levels, kv filters,
// relative durations) are clipped so a shell typo cannot turn one diagnostic
// into kilobytes of output. Paths are deliberately left whole: an error that
// cannot name the file is harder to act on.
const maxDiagValueBytes = 120

// clipDiag shortens s to at most n bytes without splitting a UTF-8 rune.
func clipDiag(s string, n int) string {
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

// quoteDiag renders s as a quoted string of at most maxDiagValueBytes bytes,
// marking a cut with "...". Short values match %q exactly.
func quoteDiag(s string) string {
	if len(s) <= maxDiagValueBytes {
		return strconv.Quote(s)
	}
	const marker = "..."
	return strconv.Quote(clipDiag(s, maxDiagValueBytes-len(marker)) + marker)
}
