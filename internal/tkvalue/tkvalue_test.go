package tkvalue

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNumberAcceptedTypes(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want float64
		ok   bool
	}{
		{"json number", json.Number("12.5"), 12.5, true},
		{"float64", float64(1.5), 1.5, true},
		{"float32", float32(2.5), 2.5, true},
		{"int", int(-3), -3, true},
		{"int8", int8(-4), -4, true},
		{"int16", int16(-5), -5, true},
		{"int32", int32(-6), -6, true},
		{"int64", int64(4), 4, true},
		{"uint", uint(5), 5, true},
		{"uint8", uint8(6), 6, true},
		{"uint16", uint16(7), 7, true},
		{"uint32", uint32(8), 8, true},
		{"uint64", uint64(9), 9, true},
		{"numeric string", "2.5", 2.5, true},
		{"duration string", "5ms", 5e6, true},
		{"bad string", "not-a-number", 0, false},
		{"bad json number", json.Number("nope"), 0, false},
		{"bool", true, 0, false},
		{"nil", nil, 0, false},
		{"nan", math.NaN(), 0, false},
		{"positive inf", math.Inf(1), 0, false},
		{"negative inf", math.Inf(-1), 0, false},
		{"slice", []int{1}, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Number(tc.in)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("Number(%#v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestParseNumber(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"5", 5, true},
		{"-1.25", -1.25, true},
		{"5ms", 5e6, true},
		{"1h30m", float64(90 * time.Minute), true},
		{"", 0, false},
		{"nope", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, ok := ParseNumber(tc.in)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("ParseNumber(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestNearestRank(t *testing.T) {
	twenty := make([]float64, 20)
	for i := range twenty {
		twenty[i] = float64(20 - i)
	}
	cases := []struct {
		name   string
		values []float64
		want   float64
	}{
		{"empty", nil, 0},
		{"single", []float64{7}, 7},
		{"unsorted", []float64{3, 1, 2}, 3},
		{"four values", []float64{4, 1, 3, 2}, 4},
		{"twenty values", twenty, 19},
		{"out of range percentile", []float64{1, 2}, 2},
		{"negative percentile clamps to first", []float64{3, 1, 2}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := 0.95
			if tc.name == "out of range percentile" {
				p = 2
			}
			if tc.name == "negative percentile clamps to first" {
				p = -1
			}
			if got := NearestRank(tc.values, p); got != tc.want {
				t.Fatalf("NearestRank(%v, %v) = %v, want %v", tc.values, p, got, tc.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nil", nil, "null"},
		{"true", true, "true"},
		{"false", false, "false"},
		{"plain", "plain", "plain"},
		{"space", "with space", `"with space"`},
		{"empty", "", `""`},
		{"quote", `a"b`, `"a\"b"`},
		{"json number keeps spelling", json.Number("12.50"), "12.50"},
		{"float", 1.5, "1.5"},
		{"float32", float32(2.5), "2.5"},
		{"int64", int64(42), "42"},
		{"uint64", uint64(9), "9"},
		{"fallback", []string{"a", "b"}, `["a","b"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Format(tc.in); got != tc.want {
				t.Fatalf("Format(%#v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestQuoteAmbiguous(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"path", "/a", "/a"},
		{"space", "a b", `"a b"`},
		{"empty", "", `""`},
		{"equals", "a=b", `"a=b"`},
		{"tab", "a\tb", `"a\tb"`},
		{"backslash", `a\b`, `"a\\b"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := QuoteAmbiguous(tc.in); got != tc.want {
				t.Fatalf("QuoteAmbiguous(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestClip(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"zero budget", "abc", 0, ""},
		{"negative budget", "abc", -1, ""},
		{"short", "abc", 8, "abc"},
		{"exact", "abc", 3, "abc"},
		{"cut", "abcdef", 3, "abc"},
		{"utf8 boundary", "aé", 2, "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Clip(tc.in, tc.n)
			if got != tc.want {
				t.Fatalf("Clip(%q, %d) = %q, want %q", tc.in, tc.n, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("Clip(%q, %d) produced invalid UTF-8: %q", tc.in, tc.n, got)
			}
		})
	}
}

func TestQuote(t *testing.T) {
	if got, want := Quote("warn"), `"warn"`; got != want {
		t.Fatalf("Quote(warn) = %s, want %s", got, want)
	}
	if got, want := Quote(""), `""`; got != want {
		t.Fatalf("Quote(empty) = %s, want %s", got, want)
	}
	long := strings.Repeat("x", MaxValueBytes*3)
	got := Quote(long)
	if len(got) > MaxValueBytes+2 {
		t.Fatalf("Quote(long) is %d bytes, want <= %d", len(got), MaxValueBytes+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("Quote(long) = %q does not mark the cut with ...", got)
	}
	// A cut inside a multibyte rune must not produce invalid UTF-8.
	multibyte := strings.Repeat("é", MaxValueBytes)
	got = Quote(multibyte)
	if !utf8.ValidString(got) {
		t.Fatalf("Quote produced invalid UTF-8: %q", got)
	}
}
