package tracekitx

import (
	"bytes"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestRuntimeExportDisplayFormats(t *testing.T) {
	rt, _ := aggFixture(t)
	defer rt.Close()
	for _, tc := range []struct {
		format string
		want   string
	}{
		{ExportText, "INFO"},
		{ExportTable, "TIME"},
		{ExportLogfmt, " event="},
	} {
		t.Run(tc.format, func(t *testing.T) {
			var out bytes.Buffer
			stats, err := rt.Export(&out, tracekit.QueryFilter{Event: "agg.*"},
				ExportOptions{Format: tc.format})
			if err != nil {
				t.Fatalf("Export: %v", err)
			}
			if stats.Written == 0 || stats.Written != stats.Matched {
				t.Fatalf("stats = %+v", stats)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("format %s output missing %q:\n%s", tc.format, tc.want, out.String())
			}
			if stats.Bytes != int64(out.Len()) {
				t.Fatalf("bytes = %d, wrote %d", stats.Bytes, out.Len())
			}
		})
	}
}
