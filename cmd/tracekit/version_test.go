package main

import (
	"bytes"
	"io"
	"testing"

	"medivhc/tracekit"
)

func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	if err := runVersion(nil, &out, io.Discard); err != nil {
		t.Fatalf("runVersion: %v", err)
	}
	want := "tracekit " + tracekit.Version + "\n"
	if out.String() != want {
		t.Fatalf("version output = %q, want %q", out.String(), want)
	}
	if err := runVersion([]string{"extra"}, io.Discard, io.Discard); err == nil {
		t.Fatal("runVersion with args = nil error, want error")
	}
}
