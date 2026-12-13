package diag

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClip(t *testing.T) {
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{name: "empty", in: "", n: 8, want: ""},
		{name: "shorter than budget", in: "abc", n: 8, want: "abc"},
		{name: "exact budget", in: "abcd", n: 4, want: "abcd"},
		{name: "ascii cut", in: "abcdef", n: 3, want: "abc"},
		{name: "zero budget", in: "abc", n: 0, want: ""},
		{name: "negative budget", in: "abc", n: -1, want: ""},
		{name: "utf8 rune boundary", in: "ééé", n: 3, want: "é"},
		{name: "utf8 exact rune boundary", in: "ééé", n: 4, want: "éé"},
		{name: "invalid utf8 still byte bounded", in: "\xff\xff\xff", n: 2, want: "\xff\xff"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clip(tc.in, tc.n); got != tc.want {
				t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
		})
	}
}

func TestQuoteShortValuesExact(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "", want: `""`},
		{in: "zz", want: `"zz"`},
		{in: "a\tb", want: `"a\tb"`},
		{in: strings.Repeat("x", MaxValueBytes), want: strconv.Quote(strings.Repeat("x", MaxValueBytes))},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			if got := Quote(tc.in); got != tc.want {
				t.Fatalf("Quote(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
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
	// "é" is two bytes. An odd budget would split it; Quote must back up to the
	// rune boundary instead of emitting invalid UTF-8.
	long := strings.Repeat("é", 200)
	got := Quote(long)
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
