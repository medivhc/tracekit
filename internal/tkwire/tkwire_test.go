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

func TestAppendIDMatchesFormatID(t *testing.T) {
	dst := []byte("prefix:")
	for _, id := range []uint64{0, 1, 0xab, 0xdeadbeef, ^uint64(0)} {
		got := string(AppendID(append([]byte(nil), dst...), id))
		want := "prefix:" + FormatID(id)
		if got != want {
			t.Fatalf("AppendID(%d) = %q, want %q", id, got, want)
		}
	}
	if got := FormatID(0); got != "0" {
		t.Fatalf("FormatID(0) = %q", got)
	}
}

func TestFormatTimeNS(t *testing.T) {
	cases := []struct {
		ns   int64
		want string
	}{
		{0, "1970-01-01T00:00:00Z"},
		{1, "1970-01-01T00:00:00.000000001Z"},
		{1700000000123456789, "2023-11-14T22:13:20.123456789Z"},
		{-1, "1969-12-31T23:59:59.999999999Z"},
	}
	for _, tc := range cases {
		if got := FormatTimeNS(tc.ns); got != tc.want {
			t.Fatalf("FormatTimeNS(%d) = %q, want %q", tc.ns, got, tc.want)
		}
	}
}

func TestReadRecordCompleteAndPartial(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("one\ntwo"), 64)
	line, consumed, complete, oversized, err := ReadRecord(r, MaxLineBytes)
	if err != nil || !complete || oversized || string(line) != "one\n" || consumed != 4 {
		t.Fatalf("first ReadRecord = %q/%d/%v/%v/%v", line, consumed, complete, oversized, err)
	}
	line, consumed, complete, oversized, err = ReadRecord(r, MaxLineBytes)
	if err != nil || complete || oversized || string(line) != "two" || consumed != 3 {
		t.Fatalf("partial ReadRecord = %q/%d/%v/%v/%v", line, consumed, complete, oversized, err)
	}
	if _, _, _, _, err := ReadRecord(r, MaxLineBytes); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadRecord at EOF = %v, want io.EOF", err)
	}
}

func TestReadRecordOversizedDrains(t *testing.T) {
	const max = 4
	r := bufio.NewReaderSize(strings.NewReader("abcdef\nok\n"), 64)
	line, consumed, complete, oversized, err := ReadRecord(r, max)
	if err != nil {
		t.Fatalf("ReadRecord: %v", err)
	}
	if line != nil || !complete || !oversized {
		t.Fatalf("oversized ReadRecord = %q/%v/%v, want nil/true/true", line, complete, oversized)
	}
	if consumed != 7 {
		t.Fatalf("oversized consumed = %d, want 7", consumed)
	}
	// The reader must be positioned after the oversized record.
	line, consumed, complete, oversized, err = ReadRecord(r, max)
	if err != nil || !complete || oversized || string(line) != "ok\n" || consumed != 3 {
		t.Fatalf("next ReadRecord = %q/%d/%v/%v/%v", line, consumed, complete, oversized, err)
	}
}

func TestReadRecordOversizedAtEOF(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("abcdef"), 64)
	line, consumed, complete, oversized, err := ReadRecord(r, 4)
	if err != nil {
		t.Fatalf("ReadRecord: %v", err)
	}
	if line != nil || !complete || !oversized || consumed != 6 {
		t.Fatalf("ReadRecord = %q/%d/%v/%v, want nil/6/true/true", line, consumed, complete, oversized)
	}
}

func TestReadRecordExactLimit(t *testing.T) {
	const line = "abc\n"
	r := bufio.NewReaderSize(strings.NewReader(line), 64)
	got, consumed, complete, oversized, err := ReadRecord(r, len(line))
	if err != nil || !complete || oversized || string(got) != line || consumed != int64(len(line)) {
		t.Fatalf("ReadRecord = %q/%d/%v/%v/%v", got, consumed, complete, oversized, err)
	}
}
