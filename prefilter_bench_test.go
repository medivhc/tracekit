package tracekit

import "testing"

// benchRejectHeaderSink keeps rejectHeaderLine results observable so the
// benchmark measures parsing/validation instead of a dead call.
var benchRejectHeaderSink bool

// BenchmarkRejectHeaderLine isolates the conservative prefilter helper on one
// canonical NDJSON line. The reject cases include the full json.Valid check;
// match and fallback cases return false before validation or decoding.
func BenchmarkRejectHeaderLine(b *testing.B) {
	line := []byte(`{"v":1,"ts":"2026-12-12T00:00:00.000000000Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"bench.event","kv":{"queue":"inbound","len":7,"sampled":false}}`)
	escaped := []byte(`{"v":1,"ts_ns":1000,"level":"info","event":"bench\u002eevent","kv":{}}`)
	folded := []byte(`{"Event":"bench.event","ts_ns":1000,"level":"info"}`)
	warn := LevelWarn
	cases := []struct {
		name   string
		raw    []byte
		filter QueryFilter
		want   bool
	}{
		{"canonical/reject-event", line, QueryFilter{Event: "no.such.*"}, true},
		{"canonical/reject-level", line, QueryFilter{MinLevel: &warn}, true},
		{"canonical/match-event", line, QueryFilter{Event: "bench.*"}, false},
		{"fallback/escaped-value", escaped, QueryFilter{Event: "no.such.*"}, false},
		{"fallback/folded-key", folded, QueryFilter{Event: "no.such.*"}, false},
		{"fallback/complex-glob", line, QueryFilter{Event: "bench.?vent"}, false},
	}
	for _, tc := range cases {
		tc := tc
		b.Run(tc.name, func(b *testing.B) {
			f := tc.filter
			if got := rejectHeaderLine(tc.raw, &f); got != tc.want {
				b.Fatalf("rejectHeaderLine = %v, want %v", got, tc.want)
			}
			b.SetBytes(int64(len(tc.raw)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchRejectHeaderSink = rejectHeaderLine(tc.raw, &f)
			}
		})
	}
}
