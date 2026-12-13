package tracekit

import (
	"strings"
	"testing"
)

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
