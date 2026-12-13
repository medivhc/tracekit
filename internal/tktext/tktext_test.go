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
		{"negative budget", "abc", -3, ""},
		{"fits exactly", "abc", 3, "abc"},
		{"budget above length", "abc", 10, "abc"},
		{"ascii cut", "abcdef", 4, "abcd"},
		{"multibyte boundary", "héllo", 2, "h"},            // 2 lands inside é (c3 a9)
		{"multibyte kept", "héllo", 3, "hé"},               // 3 is a rune boundary
		{"all multibyte", strings.Repeat("é", 5), 5, "éé"}, // 5 -> 4 -> 2 runes
		{"empty", "", 10, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clip(tc.in, tc.n); got != tc.want {
				t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
			if !utf8.ValidString(Clip(tc.in, tc.n)) {
				t.Fatalf("Clip(%q, %d) split a UTF-8 rune", tc.in, tc.n)
			}
		})
	}
}

func TestQuoteShortValuesMatchGoQuoting(t *testing.T) {
	for _, s := range []string{"", "info", "a b", `a"b`, "line\nbreak", "héllo"} {
		if got, want := Quote(s), strconv.Quote(s); got != want {
			t.Fatalf("Quote(%q) = %s, want %s", s, got, want)
		}
	}
}

func TestQuoteClipsToBudgetAndMarksCut(t *testing.T) {
	long := strings.Repeat("x", MaxValueBytes*2)
	got := Quote(long)

	unquoted, err := strconv.Unquote(got)
	if err != nil {
		t.Fatalf("Quote produced non-Go-quoted text %s: %v", got, err)
	}
	if !strings.HasSuffix(unquoted, "...") {
		t.Fatalf("Quote cut is not marked: %q", unquoted)
	}
	if len(unquoted) != MaxValueBytes {
		t.Fatalf("Quote kept %d bytes, want %d", len(unquoted), MaxValueBytes)
	}
	if !strings.HasPrefix(long, strings.TrimSuffix(unquoted, "...")) {
		t.Fatalf("Quote content %q is not a prefix of the input", unquoted)
	}
}

func TestQuoteRespectsUTF8RuneBoundary(t *testing.T) {
	long := strings.Repeat("é", MaxValueBytes) // 2 bytes per rune: a cut can split one
	unquoted, err := strconv.Unquote(Quote(long))
	if err != nil {
		t.Fatalf("Quote error: %v", err)
	}
	if !utf8.ValidString(unquoted) {
		t.Fatalf("Quote split a UTF-8 rune: %q", unquoted)
	}
	if !strings.HasSuffix(unquoted, "...") {
		t.Fatalf("Quote cut is not marked: %q", unquoted)
	}
	if len(unquoted) > MaxValueBytes {
		t.Fatalf("Quote kept %d bytes, budget %d", len(unquoted), MaxValueBytes)
	}
}

func TestQuoteIfAmbiguous(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"inbound", "inbound"},
		{"queue", "queue"},
		{"queue.enqueue", "queue.enqueue"},
		{"0x1f", "0x1f"},
		{"", `""`},
		{"a b", `"a b"`},
		{"path=/a/b", `"path=/a/b"`},
		{"a=b", `"a=b"`},
		{"a\"b", `"a\"b"`},
		{"a'b", `"a'b"`},
		{"a\\b", `"a\\b"`},
		{"a\tb", `"a\tb"`},
	}
	for _, tc := range cases {
		if got := QuoteIfAmbiguous(tc.in); got != tc.want {
			t.Fatalf("QuoteIfAmbiguous(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
