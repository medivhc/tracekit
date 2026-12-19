package agg

import (
	"strconv"
	"testing"
)

// benchPercentileSink keeps NearestRank results observable so the benchmark
// measures the sort/lookup rather than a dead call.
var benchPercentileSink float64

// BenchmarkNearestRankPercentiles measures the shared percentile helper on a
// deterministic unsorted sample slice for each named percentile mode. The
// scratch slice is copied in place on every iteration (no allocation) so the
// result reflects sorting plus nearest-rank selection for p50/p90/p95/p99.
func BenchmarkNearestRankPercentiles(b *testing.B) {
	for _, size := range []int{2_000, 20_000} {
		base := make([]float64, size)
		for i := range base {
			// 7919 is coprime to both 2,000 and 20,000, producing a stable
			// non-sorted permutation spread over the value range.
			base[i] = float64((i * 7919) % size)
		}
		for _, mode := range []string{"p50", "p90", "p95", "p99"} {
			p, ok := Percentile(mode)
			if !ok {
				b.Fatalf("Percentile(%q) not found", mode)
			}
			b.Run(strconv.Itoa(size)+"/"+mode, func(b *testing.B) {
				scratch := make([]float64, size)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					copy(scratch, base)
					benchPercentileSink = NearestRank(scratch, p)
				}
			})
		}
	}
}
