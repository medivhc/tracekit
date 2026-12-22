package tracekitx

import (
	"bytes"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// TestT71RuntimeExportFormatNormalization ensures the Go SDK wrapper accepts
// the same trimmed, case-insensitive format names as the CLI and Python SDK.
func TestT71RuntimeExportFormatNormalization(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()
	f := tracekit.QueryFilter{Event: "agg.*"}

	for _, tc := range []struct {
		canonical string
		variant   string
	}{
		{ExportJSONL, "  JSON  "},
		{ExportJSONArray, " Json-Arr "},
		{ExportCSV, " CSV "},
		{ExportText, "\tText\n"},
		{ExportTable, " TABLE "},
		{ExportLogfmt, "logFMT"},
		{ExportJSONL, " NDJSON "},
	} {
		var want, got bytes.Buffer
		if _, err := rt.Export(&want, f, ExportOptions{Format: tc.canonical}); err != nil {
			t.Fatalf("Runtime.Export %s: %v", tc.canonical, err)
		}
		stats, err := rt.Export(&got, f, ExportOptions{Format: tc.variant})
		if err != nil {
			t.Fatalf("Runtime.Export variant %q: %v", tc.variant, err)
		}
		if got.String() != want.String() {
			t.Fatalf("Runtime.Export %q differs from %s:\n%s\nwant:\n%s",
				tc.variant, tc.canonical, got.String(), want.String())
		}
		if stats.Written == 0 || stats.Bytes != int64(got.Len()) {
			t.Fatalf("Runtime.Export %q stats = %+v, bytes=%d", tc.variant, stats, got.Len())
		}
	}

	if _, err := rt.ExportFile(t.TempDir()+"/bad.out", f, ExportOptions{Format: " yaml "}); err == nil ||
		!strings.Contains(err.Error(), "tracekitx: export:") ||
		!strings.Contains(err.Error(), `unknown format " yaml "`) {
		t.Fatalf("Runtime.ExportFile unknown format error = %v", err)
	}
}
