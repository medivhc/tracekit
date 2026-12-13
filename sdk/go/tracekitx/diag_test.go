package tracekitx

import (
	"errors"
	"strings"
	"testing"
)

func TestErrValueKeepsShortValuesExact(t *testing.T) {
	if got, want := errValue("loud"), `"loud"`; got != want {
		t.Fatalf("errValue(loud) = %s, want %s", got, want)
	}
}

func TestErrValueClipsLongValues(t *testing.T) {
	long := strings.Repeat("v", 4096)
	got := errValue(long)
	if len(got) > maxErrorValueBytes+2 {
		t.Fatalf("errValue is %d bytes, want <= %d", len(got), maxErrorValueBytes+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("errValue %q does not mark the cut with ...", got)
	}
}

func TestInitFromEnvClipsLongLevel(t *testing.T) {
	const prefix = "T41"
	t.Setenv(prefix+"_TRACE_LEVEL", strings.Repeat("x", 4096))
	_, err := InitFromEnv(prefix, "t41")
	if err == nil {
		t.Fatal("InitFromEnv accepted an unknown level")
	}
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("error %v does not wrap ErrInvalidConfig", err)
	}
	if msg := err.Error(); len(msg) > 300 {
		t.Fatalf("error is %d bytes, want a bounded message: %q", len(msg), msg)
	}
	if !strings.Contains(err.Error(), "...") {
		t.Fatalf("error %q does not mark the clipped value", err)
	}
}

func TestAggErrorsClipLongValues(t *testing.T) {
	long := strings.Repeat("m", 4096)
	if err := validateAggMode(long); err == nil {
		t.Fatal("validateAggMode accepted an unknown mode")
	} else if msg := err.Error(); len(msg) > 300 || !strings.Contains(msg, "...") {
		t.Fatalf("agg error = %q, want a bounded message with ...", msg)
	}
	if _, err := normalizeGroupBy(long); err == nil {
		t.Fatal("normalizeGroupBy accepted an unknown group_by")
	} else if msg := err.Error(); len(msg) > 300 || !strings.Contains(msg, "...") {
		t.Fatalf("group_by error = %q, want a bounded message with ...", msg)
	}
}
