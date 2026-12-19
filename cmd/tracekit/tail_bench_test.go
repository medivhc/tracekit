package main

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkReadTailFingerprint measures the O(1) tail fingerprint read used by
// `tail` to detect same-inode copytruncate rewrites that regrow past the old
// offset (T-54). The cost should stay flat as the segment grows because only
// the 64 bytes before the offset are read.
func BenchmarkReadTailFingerprint(b *testing.B) {
	for _, tc := range []struct {
		name string
		size int64
	}{
		{"4KiB", 4 << 10},
		{"16MiB", 16 << 20},
	} {
		b.Run(tc.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "tracekit-1.ndjson")
			f, err := os.Create(path)
			if err != nil {
				b.Fatal(err)
			}
			if err := f.Truncate(tc.size); err != nil {
				f.Close()
				b.Fatal(err)
			}
			// Put non-zero bytes immediately before the offset so reads do not
			// depend on sparse-file zero-page behavior.
			marker := make([]byte, tailFingerprintBytes)
			for i := range marker {
				marker[i] = byte('a' + i%26)
			}
			if _, err := f.WriteAt(marker, tc.size-int64(len(marker))); err != nil {
				f.Close()
				b.Fatal(err)
			}
			if err := f.Close(); err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sig, err := readTailFingerprint(path, tc.size)
				if err != nil {
					b.Fatal(err)
				}
				if len(sig) != tailFingerprintBytes {
					b.Fatalf("fingerprint length = %d, want %d", len(sig), tailFingerprintBytes)
				}
			}
		})
	}
}
