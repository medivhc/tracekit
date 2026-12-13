package tracekit_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"testing"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

// benchBaseline mirrors bench/baseline.json. The gate is shared by the Go hot
// path and the Python SDK key paths; each side reads its own section.
type benchBaseline struct {
	Schema    int                `json:"schema"`
	Version   string             `json:"version"`
	Threshold float64            `json:"threshold"`
	Go        map[string]float64 `json:"go"`
	Python    map[string]float64 `json:"python"`
}

func benchGateLimit(base, threshold float64) float64 {
	return base * (1 + threshold)
}

func benchGateRegressed(current, base, threshold float64) bool {
	return current > benchGateLimit(base, threshold)
}

// TestBenchGateThresholdMath keeps the comparator honest even when the
// environment-gated benchmark test is skipped by the normal suite.
func TestBenchGateThresholdMath(t *testing.T) {
	if got := benchGateLimit(100, 0.10); math.Abs(got-110) > 1e-9 {
		t.Fatalf("limit = %v, want 110", got)
	}
	cases := []struct {
		current float64
		want    bool
	}{
		{99, false},
		{100, false},
		{110, false}, // exactly 10% is still allowed
		{110.0001, true},
		{120, true},
	}
	for _, tc := range cases {
		if got := benchGateRegressed(tc.current, 100, 0.10); got != tc.want {
			t.Errorf("benchGateRegressed(%v, 100, 0.10) = %v, want %v",
				tc.current, got, tc.want)
		}
	}
}

// TestBenchRegressionGate blocks a merge when a hot-path metric is more than
// 10% slower than bench/baseline.json. It is opt-in so `go test ./...` stays
// deterministic on shared machines; CI runs it with TRACEKIT_BENCH_GATE=1.
func TestBenchRegressionGate(t *testing.T) {
	if os.Getenv("TRACEKIT_BENCH_GATE") != "1" {
		t.Skip("set TRACEKIT_BENCH_GATE=1 to run the >10% benchmark regression gate")
	}

	raw, err := os.ReadFile("bench/baseline.json")
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	var baseline benchBaseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	if baseline.Threshold <= 0 {
		t.Fatalf("baseline threshold = %v, want > 0", baseline.Threshold)
	}
	threshold := baseline.Threshold
	if override := os.Getenv("TRACEKIT_BENCH_GATE_THRESHOLD"); override != "" {
		value, err := strconv.ParseFloat(override, 64)
		if err != nil || value <= 0 {
			t.Fatalf("TRACEKIT_BENCH_GATE_THRESHOLD=%q is not a positive number", override)
		}
		threshold = value
	}

	cases := []struct {
		name   string
		metric string
		run    func(*testing.B)
	}{
		{"Emit", "emit_ns", benchGateEmit},
		{"EmitSpan", "emit_span_ns", benchGateEmitSpan},
		{"SDKEmit", "sdk_emit_ns", benchGateSDKEmit},
	}
	const rounds = 3
	for _, tc := range cases {
		base, ok := baseline.Go[tc.metric]
		if !ok || base <= 0 {
			t.Fatalf("baseline has no positive go.%s", tc.metric)
		}
		best := math.Inf(1)
		var allocs int64
		for i := 0; i < rounds; i++ {
			result := testing.Benchmark(tc.run)
			ns := float64(result.NsPerOp())
			if ns < best {
				best = ns
				allocs = result.AllocsPerOp()
			}
		}
		limit := benchGateLimit(base, threshold)
		t.Logf("%s: baseline %.2f ns/op, best %.2f ns/op, limit %.2f ns/op (%.0f%%)",
			tc.name, base, best, limit, threshold*100)
		if best > limit {
			t.Errorf("%s regressed: %.2f ns/op > %.2f ns/op (baseline %.2f + %.0f%%)",
				tc.name, best, limit, base, threshold*100)
		}
		if allocs != 0 {
			t.Errorf("%s allocates %d/op, want 0", tc.name, allocs)
		}
	}

	if baseline.Version == "" {
		t.Errorf("baseline.version is empty")
	}
	if baseline.Schema != 1 {
		t.Errorf("baseline.schema = %d, want 1", baseline.Schema)
	}
	fmt.Fprintf(os.Stderr, "bench-gate: baseline %s threshold %.0f%% ok\n",
		baseline.Version, threshold*100)
}

func benchGateEmit(b *testing.B) {
	tr, err := tracekit.Init(tracekit.Config{Capacity: 65536})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.Emit(tracekit.LevelInfo, "queue.enqueue",
			tracekit.Str("queue", "inbound"),
			tracekit.Int("len", int64(i)),
			tracekit.Bool("sampled", false),
		)
	}
}

func benchGateEmitSpan(b *testing.B) {
	tr, err := tracekit.Init(tracekit.Config{Capacity: 65536})
	if err != nil {
		b.Fatal(err)
	}
	defer tr.Close()
	span := tr.NewSpan(tracekit.Span{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.EmitSpan(span, tracekit.LevelDebug, "packet.drop",
			tracekit.Str("reason", "ecn"),
			tracekit.Uint("ifindex", 7),
			tracekit.Dur("age", 1500),
		)
	}
}

func benchGateSDKEmit(b *testing.B) {
	rt, err := tracekitx.Init(tracekitx.Config{Capacity: 65536, Service: "bench"})
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rt.EmitRoot(tracekitx.LevelInfo, "queue.enqueue",
			tracekitx.Str("queue", "inbound"),
			tracekitx.Int("len", int64(i)),
			tracekitx.Bool("sampled", false),
		)
	}
}
