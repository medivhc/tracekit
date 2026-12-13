package tracekit

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQuoteDiagnosticKeepsShortValuesExact(t *testing.T) {
	if got, want := quoteDiagnostic("zz"), `"zz"`; got != want {
		t.Fatalf("quoteDiagnostic(zz) = %s, want %s", got, want)
	}
	if got, want := quoteDiagnostic(""), `""`; got != want {
		t.Fatalf("quoteDiagnostic(empty) = %s, want %s", got, want)
	}
}

func TestQuoteDiagnosticClipsLongValues(t *testing.T) {
	long := strings.Repeat("x", maxErrorValueBytes*8)
	got := quoteDiagnostic(long)
	if len(got) > maxErrorValueBytes+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), maxErrorValueBytes+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("quoted value %q does not mark the cut with ...", got)
	}
	if n := strings.Count(got, "x"); n != maxErrorValueBytes-3 {
		t.Fatalf("quoted value kept %d bytes, want %d", n, maxErrorValueBytes-3)
	}
}

func TestQuoteDiagnosticDoesNotSplitRunes(t *testing.T) {
	// "é" is two bytes. Asking for an odd budget would split it; the helper
	// must back up to the rune boundary instead of emitting invalid UTF-8.
	long := strings.Repeat("é", 200)
	got := quoteDiagnostic(long)
	if !utf8.ValidString(got) {
		t.Fatalf("quoteDiagnostic produced invalid UTF-8: %q", got)
	}
	if len(got) > maxErrorValueBytes+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), maxErrorValueBytes+2)
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("quoted value %q does not mark the cut", got)
	}
}

func TestNormalizeExportFormatClipsUnknownValue(t *testing.T) {
	long := strings.Repeat("z", 4096)
	_, err := normalizeExportFormat(long)
	if err == nil {
		t.Fatal("normalizeExportFormat accepted an unknown format")
	}
	if msg := err.Error(); len(msg) > 300 {
		t.Fatalf("error is %d bytes, want a bounded message: %q", len(msg), msg)
	}
	if !strings.Contains(err.Error(), "...") {
		t.Fatalf("error %q does not mark the clipped value", err)
	}
}

func TestNormalizeCSVColumnsClipsUnknownColumn(t *testing.T) {
	long := strings.Repeat("c", 4096)
	_, err := normalizeCSVColumns([]string{long})
	if err == nil {
		t.Fatal("normalizeCSVColumns accepted an unknown column")
	}
	if msg := err.Error(); len(msg) > 300 {
		t.Fatalf("error is %d bytes, want a bounded message: %q", len(msg), msg)
	}
}
