package tkwire

import (
	"bufio"
	"bytes"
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

func TestDrainLineLeavesNextLineIntact(t *testing.T) {
	// Keep the oversized line longer than bufio's minimum buffer so ReadLine
	// stops before consuming the whole line and DrainLine has work left.
	oversized := strings.Repeat("a", 20) + "\nnext\n"
	r := bufio.NewReaderSize(strings.NewReader(oversized), 4)
	if _, _, _, err := ReadLine(r, 4); !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("ReadLine error = %v, want ErrLineTooLong", err)
	}
	if err := DrainLine(r); err != nil {
		t.Fatalf("DrainLine: %v", err)
	}
	line, complete, _, err := ReadLine(r, MaxLineBytes)
	if err != nil || !complete || string(line) != "next\n" {
		t.Fatalf("line after drain = %q/%v/%v, want next/true/nil", line, complete, err)
	}
}

func TestDrainLineEOF(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("abc"), 64)
	if _, _, _, err := ReadLine(r, 2); !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("ReadLine error = %v, want ErrLineTooLong", err)
	}
	if err := DrainLine(r); err != nil {
		t.Fatalf("DrainLine at EOF = %v, want nil", err)
	}
}
