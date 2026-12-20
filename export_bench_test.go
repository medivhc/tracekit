package tracekit

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"testing"
)

var benchExportFormats = []string{
	ExportJSONL, ExportJSONArray, ExportCSV,
	ExportText, ExportTable, ExportLogfmt,
}

// benchExportEvents decodes a small deterministic wire corpus that exercises
// every rendering branch: sorted/quoted kv, raw JSON number tokens, nested
// values, parent spans, truncation and long text wrapping.
func benchExportEvents(b *testing.B) []Event {
	b.Helper()
	lines := []string{
		`{"v":1,"ts":"2026-12-12T00:00:00.5Z","ts_ns":1797033600500000000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"http.request","kv":{"z":"last","a":"first","status":200,"note":"two words"}}`,
		`{"v":1,"ts":"2026-12-12T00:00:01Z","ts_ns":1797033601000000000,"level":"warn","trace":"0x3","span":"0x4","parent":"0x2","event":"queue.drop","kv":{"len":8,"reason":"overflow"}}`,
		`{"v":1,"ts":"2026-12-12T00:00:02.25Z","ts_ns":1797033602250000000,"level":"error","trace":"0xab","span":"0xcd","parent":"0xef","event":"raw.num","kv":{"a":1e6,"flag":true,"nested":{"b":2,"a":1},"odd key":"x=y","s":"a b"}}`,
		`{"v":1,"ts":"2026-12-12T00:00:03Z","ts_ns":1797033603000000000,"level":"debug","trace":"0x10","span":"0x20","parent":"0","event":"long.event.name.with.segments","trunc_kv":true,"kv":{"detail":"a long quoted value with spaces","empty":"","num":0.00001}}`,
	}
	events := make([]Event, len(lines))
	for i, line := range lines {
		ev, err := DecodeLine([]byte(line))
		if err != nil {
			b.Fatalf("DecodeLine corpus[%d]: %v", i, err)
		}
		events[i] = ev
	}
	return events
}

// validateExportFormat runs the complete streaming encoder lifecycle before
// timing, checks format-specific invariants and returns the exact output size.
func validateExportFormat(b *testing.B, format string, events []Event) int {
	b.Helper()
	var first []byte
	for attempt := 0; attempt < 2; attempt++ {
		var buf bytes.Buffer
		enc, err := NewEventEncoder(&buf, format, nil)
		if err != nil {
			b.Fatalf("NewEventEncoder(%s): %v", format, err)
		}
		for i := range events {
			if err := enc.Encode(&events[i]); err != nil {
				b.Fatalf("%s Encode corpus[%d]: %v", format, i, err)
			}
		}
		if err := enc.Close(); err != nil {
			b.Fatalf("%s Close: %v", format, err)
		}
		out := buf.Bytes()
		if len(out) == 0 {
			b.Fatalf("%s produced no output", format)
		}
		if attempt == 0 {
			first = append([]byte(nil), out...)
			continue
		}
		if !bytes.Equal(first, out) {
			b.Fatalf("%s output is not deterministic", format)
		}
	}

	switch format {
	case ExportJSONL:
		rows := bytes.Split(bytes.TrimSuffix(first, []byte("\n")), []byte("\n"))
		if len(rows) != len(events) {
			b.Fatalf("jsonl rows = %d, want %d", len(rows), len(events))
		}
		for i, row := range rows {
			if !json.Valid(row) {
				b.Fatalf("jsonl row %d is not valid JSON: %q", i, row)
			}
		}
	case ExportJSONArray:
		if first[0] != '[' || !bytes.HasSuffix(first, []byte("]\n")) || !json.Valid(first) {
			b.Fatalf("json-array output is not one terminated JSON array: %q", first)
		}
	case ExportCSV:
		rows, err := csv.NewReader(bytes.NewReader(first)).ReadAll()
		if err != nil {
			b.Fatalf("csv parse: %v", err)
		}
		if len(rows) != len(events)+1 {
			b.Fatalf("csv rows = %d, want %d", len(rows), len(events)+1)
		}
		for i, col := range EventCSVHeader {
			if rows[0][i] != col {
				b.Fatalf("csv header[%d] = %q, want %q", i, rows[0][i], col)
			}
		}
	case ExportText:
		if !bytes.Contains(first, []byte("trace=0x1 span=0x2")) ||
			!bytes.Contains(first, []byte("\n    a=first note=\"two words\" status=200 z=last\n")) ||
			!bytes.Contains(first, []byte(" truncated=true")) {
			b.Fatalf("text output missing expected rendering:\n%s", first)
		}
	case ExportTable:
		rows := bytes.Split(bytes.TrimSuffix(first, []byte("\n")), []byte("\n"))
		if len(rows) != len(events)+1 || !bytes.HasPrefix(rows[0], []byte("TIME")) {
			b.Fatalf("table output has %d rows and header %q", len(rows), rows[0])
		}
	case ExportLogfmt:
		rows := bytes.Split(bytes.TrimSuffix(first, []byte("\n")), []byte("\n"))
		if len(rows) != len(events) {
			b.Fatalf("logfmt rows = %d, want %d", len(rows), len(events))
		}
		for i, row := range rows {
			if !bytes.HasPrefix(row, []byte("ts=")) {
				b.Fatalf("logfmt row %d missing ts=: %q", i, row)
			}
		}
	default:
		b.Fatalf("unexpected format %q", format)
	}
	return len(first)
}

// BenchmarkEventEncoderFormats isolates one streaming EventEncoder.Encode per
// operation across all six formats. The corpus is validated (including a
// deterministic replay) before timing; scanning and file I/O are excluded, and
// the destination is io.Discard so only rendering/allocation cost is measured.
func BenchmarkEventEncoderFormats(b *testing.B) {
	events := benchExportEvents(b)
	for _, format := range benchExportFormats {
		b.Run(format, func(b *testing.B) {
			avgBytes := validateExportFormat(b, format, events) / len(events)
			enc, err := NewEventEncoder(io.Discard, format, nil)
			if err != nil {
				b.Fatalf("NewEventEncoder(%s): %v", format, err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(avgBytes))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := enc.Encode(&events[i%len(events)]); err != nil {
					b.Fatalf("%s Encode corpus[%d]: %v", format, i, err)
				}
			}
			b.StopTimer()
			if err := enc.Close(); err != nil {
				b.Fatalf("%s Close: %v", format, err)
			}
		})
	}
}
