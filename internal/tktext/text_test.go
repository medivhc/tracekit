package tktext

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClip(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"zero budget", "abc", 0, ""},
		{"negative budget", "abc", -1, ""},
		{"short", "abc", 3, "abc"},
		{"longer budget", "abc", 10, "abc"},
		{"ascii cut", "abcdef", 3, "abc"},
		{"rune boundary", "ééé", 3, "é"},
		{"cut inside rune", "aé", 2, "a"},
		{"cut at first byte of rune", "é", 1, ""},
		{"empty", "", 4, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clip(tc.in, tc.n); got != tc.want {
				t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
		})
	}
}

func TestQuoteKeepsShortValuesExact(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"zz", `"zz"`},
		{"", `""`},
		{"a\nb", strconv.Quote("a\nb")},
		{`a"b`, `"a\"b"`},
	}
	for _, tc := range cases {
		if got := Quote(tc.in); got != tc.want {
			t.Fatalf("Quote(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestQuoteClipsLongValues(t *testing.T) {
	long := strings.Repeat("x", DiagnosticLimit*8)
	got := Quote(long)
	if len(got) > DiagnosticLimit+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), DiagnosticLimit+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("quoted value %q does not mark the cut with ...", got)
	}
	if n := strings.Count(got, "x"); n != DiagnosticLimit-3 {
		t.Fatalf("quoted value kept %d bytes, want %d", n, DiagnosticLimit-3)
	}
}

func TestQuoteDoesNotSplitRunes(t *testing.T) {
	// "é" is two bytes. Asking for an odd budget would split it; the helper
	// must back up to the rune boundary instead of emitting invalid UTF-8.
	long := strings.Repeat("é", 200)
	got := Quote(long)
	if !utf8.ValidString(got) {
		t.Fatalf("Quote produced invalid UTF-8: %q", got)
	}
	if len(got) > DiagnosticLimit+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), DiagnosticLimit+2)
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("quoted value %q does not mark the cut", got)
	}
}

func TestBareOrQuoted(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"inbound", "inbound"},
		{"/var/log/app.ndjson", "/var/log/app.ndjson"},
		{"", `""`},
		{"two words", `"two words"`},
		{"a=b", `"a=b"`},
		{`a\b`, `"a\\b"`},
		{`a"b`, `"a\"b"`},
		{"a\tb", `"a\tb"`},
		{"a'b", `"a'b"`},
	}
	for _, tc := range cases {
		if got := BareOrQuoted(tc.in); got != tc.want {
			t.Errorf("BareOrQuoted(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
