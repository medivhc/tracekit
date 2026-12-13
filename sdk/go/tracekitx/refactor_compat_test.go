package tracekitx_test

import (
	"strings"
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

// TestClipSharedBudget pins the exported Clip helper to the core budget rules:
// a cut never splits a UTF-8 rune, the result is unmarked, and a non-positive
// budget yields an empty string.
func TestClipSharedBudget(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"request-id-123", 10, "request-id"},
		{"abc", 8, "abc"},
		{"aé", 2, "a"},
		{"abc", 0, ""},
		{"abc", -1, ""},
	}
	for _, tc := range cases {
		if got := tracekitx.Clip(tc.in, tc.n); got != tc.want {
			t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
}

// TestInitFromEnvPrefixAndDisabledSpellings covers the configuration parsing
// moved into tkconfig: the prefix is trimmed/upper-cased and the disabled
// spellings are recognized case-insensitively.
func TestInitFromEnvPrefixAndDisabledSpellings(t *testing.T) {
	for _, raw := range []string{"off", "OFF", " 0 ", "false", "No", "disabled"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("W01CFG_TRACE", raw)
			rt, err := tracekitx.InitFromEnv("  w01cfg_ ", "w01")
			if err != nil {
				t.Fatalf("InitFromEnv: %v", err)
			}
			defer rt.Close()
			if rt.Enabled() {
				t.Fatal("disabled runtime reports Enabled")
			}
			if rt.Dir() != "" || rt.Service() != "" {
				t.Fatalf("disabled runtime dir/service = %q/%q, want empty", rt.Dir(), rt.Service())
			}
		})
	}
}

// TestInitFromEnvErrorNamesNormalizedPrefix ensures the prefix echoed in an
// invalid-config error is the normalized one the user can actually set.
func TestInitFromEnvErrorNamesNormalizedPrefix(t *testing.T) {
	t.Setenv("W01BAD_TRACE_LEVEL", strings.Repeat("x", 4096))
	_, err := tracekitx.InitFromEnv(" w01bad_ ", "w01")
	if err == nil {
		t.Fatal("InitFromEnv accepted an unknown level")
	}
	msg := err.Error()
	if !strings.Contains(msg, "W01BAD_TRACE_LEVEL") {
		t.Fatalf("error %q does not name W01BAD_TRACE_LEVEL", msg)
	}
	if len(msg) > 512 {
		t.Fatalf("error message is %d bytes, want a clipped value", len(msg))
	}
}
