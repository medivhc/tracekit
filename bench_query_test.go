package tracekit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const benchEventCount = 20000

// benchSegment writes benchEventCount realistic NDJSON events, one in ten at
// warn level, to a temporary segment.
func benchSegment(b *testing.B) (string, int64) {
	b.Helper()
	dir := b.TempDir()
	var buf strings.Builder
	for i := 0; i < benchEventCount; i++ {
		level := "info"
		if i%10 == 0 {
			level = "warn"
		}
		buf.WriteString(fmt.Sprintf(
			`{"v":1,"ts":"2026-12-12T00:00:00.000000000Z","ts_ns":%d,"level":%q,"trace":"0x1","span":"0x2","parent":"0","event":"bench.event","kv":{"queue":"inbound","len":%d,"sampled":false}}`,
			1000+i, level, i))
		buf.WriteByte('\n')
	}
	data := []byte(buf.String())
	if err := os.WriteFile(filepath.Join(dir, "tracekit-bench.ndjson"), data, 0o644); err != nil {
		b.Fatal(err)
	}
	return dir, int64(len(data))
}

func BenchmarkScan(b *testing.B) {
	dir, size := benchSegment(b)
	f := QueryFilter{Dir: dir}
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := Scan(f, func(Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != benchEventCount {
			b.Fatalf("events = %d", n)
		}
	}
}

func BenchmarkScanFiltered(b *testing.B) {
	dir, size := benchSegment(b)
	warn := LevelWarn
	f := QueryFilter{Dir: dir, MinLevel: &warn, Event: "bench.*"}
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := Scan(f, func(Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != benchEventCount/10 {
			b.Fatalf("matched = %d", n)
		}
	}
}

func BenchmarkQuery(b *testing.B) {
	dir, size := benchSegment(b)
	f := QueryFilter{Dir: dir}
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs, err := Query(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(evs) != benchEventCount {
			b.Fatalf("events = %d", len(evs))
		}
	}
}
