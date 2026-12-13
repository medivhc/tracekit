package tkwire

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestFormatID(t *testing.T) {
	cases := []struct {
		id   uint64
		want string
	}{
		{0, "0"},
		{1, "0x1"},
		{0xab, "0xab"},
		{0xdeadbeef, "0xdeadbeef"},
		{^uint64(0), "0xffffffffffffffff"},
	}
	for _, tc := range cases {
		if got := FormatID(tc.id); got != tc.want {
			t.Errorf("FormatID(%d) = %q, want %q", tc.id, got, tc.want)
		}
	}
}

func TestFormatValue(t *testing.T) {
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
		{"json number", json.Number("12.50"), "12.50"},
		{"float", 1.5, "1.5"},
		{"float32", float32(2.5), "2.5"},
		{"int64", int64(42), "42"},
		{"uint64", uint64(9), "9"},
		{"fallback", []string{"a", "b"}, `["a","b"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatValue(tc.in); got != tc.want {
				t.Fatalf("FormatValue(%#v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestQuoteValue(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/a", "/a"},
		{"a b", `"a b"`},
		{"", `""`},
		{"a=b", `"a=b"`},
		{"a\tb", `"a\tb"`},
	}
	for _, tc := range cases {
		if got := QuoteValue(tc.in); got != tc.want {
			t.Fatalf("QuoteValue(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTrimLine(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "abc", "abc"},
		{"lf", "abc\n", "abc"},
		{"crlf", "abc\r\n", "abc"},
		{"repeated", "abc\r\n\r\n", "abc"},
		{"empty", "", ""},
		{"newlines only", "\r\n\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := []byte(tc.in)
			got := TrimLine(in)
			if string(got) != tc.want {
				t.Fatalf("TrimLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
			// The result must alias the input buffer rather than copy.
			if len(got) > 0 && &got[0] != &in[0] {
				t.Fatal("TrimLine returned a copy, want an alias")
			}
		})
	}
}

func TestReadLineComplete(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("one\ntwo\n"), 64)
	for _, want := range []string{"one\n", "two\n"} {
		line, complete, consumed, err := ReadLine(r, MaxLineBytes)
		if err != nil {
			t.Fatalf("ReadLine: %v", err)
		}
		if !complete {
			t.Fatalf("ReadLine complete = false, want true for %q", want)
		}
		if string(line) != want {
			t.Fatalf("ReadLine = %q, want %q", line, want)
		}
		if consumed != len(want) {
			t.Fatalf("ReadLine consumed = %d, want %d", consumed, len(want))
		}
	}
	if _, _, _, err := ReadLine(r, MaxLineBytes); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadLine at EOF = %v, want io.EOF", err)
	}
}

func TestReadLinePartialEOF(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("tail"), 64)
	line, complete, consumed, err := ReadLine(r, MaxLineBytes)
	if err != nil {
		t.Fatalf("ReadLine: %v", err)
	}
	if complete {
		t.Fatal("ReadLine complete = true, want false for partial final line")
	}
	if string(line) != "tail" {
		t.Fatalf("ReadLine = %q, want tail", line)
	}
	if consumed != 4 {
		t.Fatalf("ReadLine consumed = %d, want 4", consumed)
	}
}

func TestReadLineReassemblesBufferFull(t *testing.T) {
	const want = "abcdefghij\n"
	r := bufio.NewReaderSize(strings.NewReader(want), 4)
	line, complete, consumed, err := ReadLine(r, MaxLineBytes)
	if err != nil {
		t.Fatalf("ReadLine: %v", err)
	}
	if !complete {
		t.Fatal("ReadLine complete = false, want true")
	}
	if string(line) != want {
		t.Fatalf("ReadLine = %q, want %q", line, want)
	}
	if consumed != len(want) {
		t.Fatalf("ReadLine consumed = %d, want %d", consumed, len(want))
	}
}

func TestReadLineTooLong(t *testing.T) {
	const max = 4
	r := bufio.NewReaderSize(strings.NewReader("abcdef\n"), 64)
	line, complete, consumed, err := ReadLine(r, max)
	if !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("ReadLine error = %v, want ErrLineTooLong", err)
	}
	if line != nil || complete {
		t.Fatalf("ReadLine line/complete = %q/%v, want nil/false", line, complete)
	}
	if consumed != 7 {
		t.Fatalf("ReadLine consumed = %d, want 7", consumed)
	}
}

func TestReadLineExactLimit(t *testing.T) {
	const line = "abc\n"
	r := bufio.NewReaderSize(bytes.NewBufferString(line), 64)
	got, complete, _, err := ReadLine(r, len(line))
	if err != nil || !complete || string(got) != line {
		t.Fatalf("ReadLine = %q/%v/%v, want %q/true/nil", got, complete, err, line)
	}
}
