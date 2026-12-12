package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The CLI query path is an offline diagnostic, so wall-clock numbers in
// docs/benchmarks.md are trend data, not CI gates. This test still catches the
// regressions that matter (accidental full-file buffering, dropping the
// --limit short-circuit, or a large allocation blow-up) without asserting the
// kind of tight absolute duration that flaps on shared CI machines:
//
//   - the full scan must be materially slower than an early-exiting --limit,
//   - per-event wall time must stay under a deliberately generous ceiling,
//   - per-event allocations must stay under a generous multiple of the
//     documented ~32 allocs/event baseline.
//
// The wall-clock ceiling is relaxed under -race via the `race` build tag.
const (
	perfEvents            = 20_000
	perfMaxAllocsPerEvent = 128.0 // measured ~47 here, docs baseline ~32; >2x headroom
)

// writePerfDataset produces deterministic segments with the same event mix as
// bench/cli: 60% HTTP, 20% queue and 20% database, with status/len/dur fields.
func writePerfDataset(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const perSegment = perfEvents / 2
	baseNS := int64(1_700_000_000_000_000_000)

	var b strings.Builder
	seg, inSeg := 0, 0
	flush := func() {
		name := filepath.Join(dir, fmt.Sprintf("tracekit-%020d-%06d.ndjson", baseNS, seg))
		if err := os.WriteFile(name, []byte(b.String()), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		b.Reset()
		seg++
		inSeg = 0
	}
	for i := 0; i < perfEvents; i++ {
		var event, kv string
		switch i % 5 {
		case 0, 1, 2: // 60% HTTP
			status := 200
			if i%50 == 0 {
				status = 500
			}
			event = "http.request"
			kv = fmt.Sprintf(`"status":%d,"dur":%d,"bytes":%d`,
				status, (i%23+1)*1_000_000, 512+i%4096)
		case 3: // 20% queue
			event = "queue.drop"
			kv = fmt.Sprintf(`"queue":"inbound","len":%d`, i%8192)
		default: // 20% database
			event = "db.query"
			kv = fmt.Sprintf(`"rows":%d,"dur":%d`, i%500, (i%11)*1_000_000)
		}
		b.WriteString(testLine(baseNS+int64(i)*1_000_000, "info", event, kv,
			uint64(1+i/4), uint64(2+i)))
		b.WriteByte('\n')
		inSeg++
		if inSeg == perSegment {
			flush()
		}
	}
	if b.Len() > 0 {
		flush()
	}
	return dir
}

// measureQuery returns the fastest of runs attempts plus the allocations of the
// final attempt. Taking the minimum filters scheduler/GC noise while still
// failing if the query path itself regresses.
func measureQuery(t *testing.T, args []string, runs int) (time.Duration, uint64) {
	t.Helper()
	var best time.Duration
	var allocs uint64
	for i := 0; i < runs; i++ {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		if err := runQuery(args, strings.NewReader(""), io.Discard, io.Discard); err != nil {
			t.Fatalf("runQuery(%v): %v", args, err)
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		if i == 0 || elapsed < best {
			best = elapsed
		}
		allocs = after.Mallocs - before.Mallocs
	}
	return best, allocs
}

func TestQueryCLIPerformanceRegression(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping CLI performance regression in -short mode")
	}
	dir := writePerfDataset(t)

	fullArgs := []string{"--dir", dir}
	full, fullAllocs := measureQuery(t, fullArgs, 3)

	limitArgs := []string{"--dir", dir, "--event", "queue.*", "--limit", "100"}
	limited, _ := measureQuery(t, limitArgs, 3)

	fullPerEvent := full / perfEvents
	allocsPerEvent := float64(fullAllocs) / float64(perfEvents)
	t.Logf("full scan: %v total, %v/event, %.1f allocs/event",
		full, fullPerEvent, allocsPerEvent)
	t.Logf("limit=100: %v total (full/limit = %.1fx)",
		limited, float64(full)/float64(limited))

	// The --limit path must stop early instead of decoding every event. The
	// dataset matches every fifth row, so a working short-circuit is ~40x
	// faster; 5x leaves ample room for decode/output noise.
	if limited*5 > full {
		t.Fatalf("--limit short-circuit regressed: full=%v limit100=%v (want limit100 <= full/5)",
			full, limited)
	}

	if fullPerEvent > perfPerEventBudget {
		t.Fatalf("full-scan wall time regressed: %v/event, budget %v (full=%v for %d events)",
			fullPerEvent, perfPerEventBudget, full, perfEvents)
	}
	if allocsPerEvent > perfMaxAllocsPerEvent {
		t.Fatalf("full-scan allocations regressed: %.1f allocs/event, budget %.1f (total %d)",
			allocsPerEvent, perfMaxAllocsPerEvent, fullAllocs)
	}
}
