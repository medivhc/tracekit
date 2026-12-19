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
	reportScanMetrics(b, benchEventCount)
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
	reportScanMetrics(b, benchEventCount)
}

// BenchmarkScanHeaderReject measures the zero-hit header filter path: every
// line still gets full JSON validation and top-level parsing, but no event
// passes the header filter so kv is never attached (T-53).
func BenchmarkScanHeaderReject(b *testing.B) {
	dir, size := benchSegment(b)
	f := QueryFilter{Dir: dir, Event: "no.such.*"}
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := Scan(f, func(Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != 0 {
			b.Fatalf("matched = %d, want 0", n)
		}
	}
	reportScanMetrics(b, benchEventCount)
}

// BenchmarkScanFilteredKV measures the combined header+KV filter path: kv is
// attached only for the 10% warn events that pass the header filters, then
// checked by matchKV (T-53).
func BenchmarkScanFilteredKV(b *testing.B) {
	dir, size := benchSegment(b)
	warn := LevelWarn
	f := QueryFilter{
		Dir:      dir,
		MinLevel: &warn,
		Event:    "bench.*",
		KV:       []KVFilter{{Key: "queue", Value: "inbound"}},
	}
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := 0
		if err := Scan(f, func(Event) error { n++; return nil }); err != nil {
			b.Fatal(err)
		}
		if n != benchEventCount/10 {
			b.Fatalf("matched = %d, want %d", n, benchEventCount/10)
		}
	}
	reportScanMetrics(b, benchEventCount)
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
	reportScanMetrics(b, benchEventCount)
	reportQueryQPS(b)
}

// BenchmarkQueryLimit100 measures the common diagnostic query where the caller
// only needs the first 100 matches. It still pays for decoding until the limit
// is reached, but avoids retaining the full result set.
func BenchmarkQueryLimit100(b *testing.B) {
	dir, _ := benchSegment(b)
	f := QueryFilter{Dir: dir, Limit: 100}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		evs, err := Query(f)
		if err != nil {
			b.Fatal(err)
		}
		if len(evs) != 100 {
			b.Fatalf("events = %d", len(evs))
		}
	}
	reportQueryQPS(b)
}

// reportScanMetrics adds throughput alongside ns/op. Scan always inspects all
// events, so events/s is the right denominator for both filtered and unfiltered
// runs.
func reportScanMetrics(b *testing.B, events int) {
	secs := b.Elapsed().Seconds()
	if secs <= 0 {
		return
	}
	b.ReportMetric(float64(events*b.N)/secs, "events/s")
}

// reportQueryQPS adds whole-query throughput. Full scans also report events/s
// via reportScanMetrics; limited queries intentionally skip it because they do
// not inspect the whole segment.
func reportQueryQPS(b *testing.B) {
	secs := b.Elapsed().Seconds()
	if secs <= 0 {
		return
	}
	b.ReportMetric(float64(b.N)/secs, "queries/s")
}
