package tkdiag

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQuoteKeepsShortValuesExact(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"zz", `"zz"`},
		{"with space", `"with space"`},
		{`a"b`, `"a\"b"`},
	}
	for _, tc := range cases {
		if got := Quote(tc.in); got != tc.want {
			t.Fatalf("Quote(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestQuoteClipsLongValues(t *testing.T) {
	long := strings.Repeat("x", MaxValueBytes*8)
	got := Quote(long)
	if len(got) > MaxValueBytes+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), MaxValueBytes+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("quoted value %q does not mark the cut with ...", got)
	}
	if n := strings.Count(got, "x"); n != MaxValueBytes-3 {
		t.Fatalf("quoted value kept %d bytes, want %d", n, MaxValueBytes-3)
	}
}

func TestQuoteDoesNotSplitRunes(t *testing.T) {
	// "é" is two bytes; clipping at an odd budget must back up to the rune
	// boundary instead of emitting invalid UTF-8.
	got := Quote(strings.Repeat("é", 200))
	if !utf8.ValidString(got) {
		t.Fatalf("Quote produced invalid UTF-8: %q", got)
	}
	if len(got) > MaxValueBytes+2 {
		t.Fatalf("quoted value is %d bytes, want <= %d", len(got), MaxValueBytes+2)
	}
	if !strings.Contains(got, "...") {
		t.Fatalf("quoted value %q does not mark the cut", got)
	}
}

func TestClipBoundaries(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"zero", "hello", 0, ""},
		{"negative", "hello", -1, ""},
		{"shorter", "hello", 10, "hello"},
		{"exact", "hello", 5, "hello"},
		{"ascii", "hello", 3, "hel"},
		{"rune boundary", "héllo", 2, "h"},
		{"rune fits", "héllo", 3, "hé"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clip(tc.in, tc.n); got != tc.want {
				t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
		})
	}
}
