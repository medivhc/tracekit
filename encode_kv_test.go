package tracekit

import (
	"strings"
	"testing"
)

func TestEncodedKVBytesMatchesEmit(t *testing.T) {
	small := []Field{Str("k", "v"), Int("n", 1)}
	size, fits := EncodedKVBytes(small)
	if !fits {
		t.Fatalf("small fields unexpectedly do not fit")
	}
	if want := len(`"k":"v","n":1`); size != want {
		t.Fatalf("size = %d, want %d", size, want)
	}

	tracer, err := Init(Config{Capacity: 8})
	if err != nil {
		t.Fatalf("init tracer: %v", err)
	}
	defer tracer.Close()

	tracer.Emit(LevelInfo, "test.small", small...)
	if got := tracer.Stats().Truncated; got != 0 {
		t.Fatalf("small event truncated = %d, want 0", got)
	}

	big := []Field{Str("blob", strings.Repeat("x", maxKVBytes))}
	size, fits = EncodedKVBytes(big)
	if fits {
		t.Fatalf("over-budget fields unexpectedly fit (size %d)", size)
	}
	tracer.Emit(LevelInfo, "test.big", big...)
	if got := tracer.Stats().Truncated; got != 1 {
		t.Fatalf("over-budget event truncated = %d, want 1", got)
	}
}
