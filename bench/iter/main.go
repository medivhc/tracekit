// Command iter runs the P17 fixed-workload ingest and query benchmarks and
// prints markdown tables for docs/benchmarks.md.
//
// The same deterministic corpus feeds both paths: emit→NDJSON, NDJSON→SQLite
// ingest, NDJSON Scan/Query, and SQLite Query. Numbers are medians after one
// warmup; absolute values are trend data, not CI thresholds.
//
//	go run ./bench/iter -count 5
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/bench/workload"
	"medivhc/tracekit/bridge"
)

// scenario.run reports the matched count and, when it is non-zero, the
// internally measured duration. Ingest scenarios exclude setup/verification;
// query scenarios return zero and are timed by measure.
type scenario struct {
	path string
	name string
	want int
	run  func(run int) (matched int, elapsed time.Duration, err error)
}

type result struct {
	path string
	name string
	want int
	wall time.Duration
}

func main() {
	dir := flag.String("dir", "", "working directory (default: temp dir)")
	events := flag.Int("events", workload.DefaultEvents, "fixed workload event count")
	count := flag.Int("count", 5, "measured runs per scenario (after one warmup)")
	keep := flag.Bool("keep", false, "keep generated data")
	flag.Parse()

	if *count < 1 {
		fmt.Fprintln(os.Stderr, "bench/iter: -count must be >= 1")
		os.Exit(2)
	}
	work := *dir
	if work == "" {
		tmp, err := os.MkdirTemp("", "tracekit-iter-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "bench/iter:", err)
			os.Exit(1)
		}
		work = tmp
		if !*keep {
			defer os.RemoveAll(work)
		}
	}
	if *keep {
		fmt.Fprintf(os.Stderr, "bench/iter: keeping data in %s\n", work)
	}

	spec, err := workload.WriteNDJSON(filepath.Join(work, "corpus"), *events, workload.DefaultSegmentBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench/iter: corpus:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "bench/iter: %d events, %d bytes, %d segments, sha256=%s\n",
		spec.Events, spec.Bytes, spec.Segments, spec.SHA256)

	emit := measure(scenario{
		path: "tracer", name: "emit+flush", want: spec.Events,
		run: func(run int) (int, time.Duration, error) {
			return emitCorpus(spec, filepath.Join(work, fmt.Sprintf("emit-%d", run+1)))
		},
	}, *count)

	ingest := measure(scenario{
		path: "bridge", name: "sqlite-sync", want: spec.Events,
		run: func(run int) (int, time.Duration, error) {
			return ingestCorpus(spec, filepath.Join(work, "bridge", fmt.Sprintf("ingest-%d.db", run+1)))
		},
	}, *count)

	ndjson := []result{
		measure(scenario{
			path: "ndjson", name: "scan-all", want: spec.Events,
			run: func(int) (int, time.Duration, error) {
				n := 0
				err := tracekit.Scan(tracekit.QueryFilter{Dir: spec.Dir}, func(tracekit.Event) error {
					n++
					return nil
				})
				return n, 0, err
			},
		}, *count),
		measure(scenario{
			path: "ndjson", name: "query-all", want: spec.Events,
			run: func(int) (int, time.Duration, error) {
				evs, err := tracekit.Query(tracekit.QueryFilter{Dir: spec.Dir})
				return len(evs), 0, err
			},
		}, *count),
		measure(scenario{
			path: "ndjson", name: "query-filtered", want: filteredCount(spec.Events),
			run: func(int) (int, time.Duration, error) {
				warn := tracekit.LevelWarn
				evs, err := tracekit.Query(tracekit.QueryFilter{
					Dir:      spec.Dir,
					MinLevel: &warn,
					Event:    "http.request",
				})
				return len(evs), 0, err
			},
		}, *count),
		measure(scenario{
			path: "ndjson", name: "query-limit100", want: 100,
			run: func(int) (int, time.Duration, error) {
				evs, err := tracekit.Query(tracekit.QueryFilter{Dir: spec.Dir, Limit: 100})
				return len(evs), 0, err
			},
		}, *count),
	}

	store, err := bridge.Open(filepath.Join(work, "bridge", "query.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "bench/iter: open bridge:", err)
		os.Exit(1)
	}
	if _, err := store.SyncDir(spec.Dir, bridge.SyncOptions{}); err != nil {
		fmt.Fprintln(os.Stderr, "bench/iter: seed bridge:", err)
		os.Exit(1)
	}
	defer store.Close()

	sql := []result{
		measure(scenario{
			path: "sqlite", name: "query-all", want: spec.Events,
			run: func(int) (int, time.Duration, error) {
				n, err := store.Query(tracekit.QueryFilter{}, func(bridge.Row) error { return nil })
				return n, 0, err
			},
		}, *count),
		measure(scenario{
			path: "sqlite", name: "query-filtered", want: filteredCount(spec.Events),
			run: func(int) (int, time.Duration, error) {
				warn := tracekit.LevelWarn
				n, err := store.Query(tracekit.QueryFilter{MinLevel: &warn, Event: "http.request"},
					func(bridge.Row) error { return nil })
				return n, 0, err
			},
		}, *count),
		measure(scenario{
			path: "sqlite", name: "query-limit100", want: 100,
			run: func(int) (int, time.Duration, error) {
				n, err := store.Query(tracekit.QueryFilter{Limit: 100}, func(bridge.Row) error { return nil })
				return n, 0, err
			},
		}, *count),
	}

	fmt.Println("## 固定负载集")
	fmt.Println()
	fmt.Println("| 项 | 值 |")
	fmt.Println("| --- | --- |")
	fmt.Printf("| 事件数 | %d |\n", spec.Events)
	fmt.Printf("| 字节数 | %d |\n", spec.Bytes)
	fmt.Printf("| 分段数 | %d（%d MiB/段） |\n", spec.Segments, workload.DefaultSegmentBytes>>20)
	fmt.Printf("| SHA-256 | `%s` |\n", spec.SHA256)
	fmt.Println()
	printIngest([]result{emit, ingest}, spec)
	printQuery(append(ndjson, sql...), spec)
	printCompare(ingest, ndjson, sql, spec)
}

func measure(sc scenario, count int) result {
	if n, _, err := sc.run(-1); err != nil || n != sc.want {
		fmt.Fprintf(os.Stderr, "bench/iter: warmup %s/%s: matched=%d want=%d err=%v\n",
			sc.path, sc.name, n, sc.want, err)
		os.Exit(1)
	}
	walls := make([]time.Duration, 0, count)
	for i := 0; i < count; i++ {
		start := time.Now()
		n, elapsed, err := sc.run(i)
		wall := time.Since(start)
		if elapsed > 0 {
			wall = elapsed
		}
		if err != nil || n != sc.want {
			fmt.Fprintf(os.Stderr, "bench/iter: %s/%s run %d: matched=%d want=%d err=%v\n",
				sc.path, sc.name, i, n, sc.want, err)
			os.Exit(1)
		}
		walls = append(walls, wall)
	}
	return result{path: sc.path, name: sc.name, want: sc.want, wall: median(walls)}
}

func emitCorpus(spec workload.Spec, dir string) (int, time.Duration, error) {
	tr, err := tracekit.Init(tracekit.Config{
		Capacity:      spec.Events + 1024,
		Dir:           dir,
		SegmentBytes:  1 << 30,
		FlushInterval: time.Hour,
	})
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	if n := workload.EmitAll(tr, spec.Events); n != spec.Events {
		tr.Close()
		return n, 0, fmt.Errorf("emitted %d, want %d", n, spec.Events)
	}
	flushErr := tr.Flush()
	closeErr := tr.Close()
	elapsed := time.Since(start)
	if flushErr != nil {
		return 0, elapsed, flushErr
	}
	if closeErr != nil {
		return 0, elapsed, closeErr
	}
	// Verification is intentionally outside the measured interval.
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		return 0, elapsed, err
	}
	return len(evs), elapsed, nil
}

func ingestCorpus(spec workload.Spec, db string) (int, time.Duration, error) {
	store, err := bridge.Open(db)
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	results, syncErr := store.SyncDir(spec.Dir, bridge.SyncOptions{})
	elapsed := time.Since(start)
	closeErr := store.Close()
	if syncErr != nil {
		return 0, elapsed, syncErr
	}
	if closeErr != nil {
		return 0, elapsed, closeErr
	}
	inserted := 0
	for _, res := range results {
		inserted += int(res.Inserted)
	}
	return inserted, elapsed, nil
}

func filteredCount(n int) int {
	warn := tracekit.LevelWarn
	count := 0
	for i := 0; i < n; i++ {
		s := workload.At(i)
		if s.Level >= warn && s.Event == "http.request" {
			count++
		}
	}
	return count
}

func median(values []time.Duration) time.Duration {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func printIngest(rows []result, spec workload.Spec) {
	fmt.Println("## ingest")
	fmt.Println()
	fmt.Println("| 路径 | 场景 | 事件数 | 中位耗时 | 吞吐 | ns/event |")
	fmt.Println("| --- | --- | ---: | ---: | ---: | ---: |")
	for _, r := range rows {
		eventsPerSec := float64(r.want) / r.wall.Seconds()
		mbPerSec := float64(spec.Bytes) / r.wall.Seconds() / 1e6
		fmt.Printf("| %s | %s | %d | %.1f ms | %.0f events/s（%.1f MB/s） | %.1f |\n",
			r.path, r.name, r.want, float64(r.wall)/float64(time.Millisecond),
			eventsPerSec, mbPerSec, float64(r.wall.Nanoseconds())/float64(r.want))
	}
	fmt.Println()
}

func printQuery(rows []result, spec workload.Spec) {
	fmt.Println("## query")
	fmt.Println()
	fmt.Println("| 路径 | 场景 | 输入事件 | 中位耗时 | 输入吞吐 | QPS |")
	fmt.Println("| --- | --- | ---: | ---: | ---: | ---: |")
	for _, r := range rows {
		if r.name == "query-limit100" {
			fmt.Printf("| %s | %s | %d | %.2f ms | — | %.1f |\n",
				r.path, r.name, spec.Events, float64(r.wall)/float64(time.Millisecond), 1/r.wall.Seconds())
			continue
		}
		fmt.Printf("| %s | %s | %d | %.2f ms | %.0f events/s | %.1f |\n",
			r.path, r.name, spec.Events, float64(r.wall)/float64(time.Millisecond),
			float64(spec.Events)/r.wall.Seconds(), 1/r.wall.Seconds())
	}
	fmt.Println()
}

func printCompare(ingest result, ndjson, sql []result, spec workload.Spec) {
	type row struct {
		metric string
		prev   float64
		cur    float64
		unit   string
	}
	rows := []row{
		{"ndjson Scan 每事件", 5.05e3, float64(ndjson[0].wall.Nanoseconds()) / float64(spec.Events), "ns"},
		{"ndjson Query 每事件", 4.5e3, float64(ndjson[1].wall.Nanoseconds()) / float64(spec.Events), "ns"},
		{"ndjson limit100", 0.635e6, float64(ndjson[3].wall.Nanoseconds()), "ns"},
		{"sqlite ingest", 35_000, float64(spec.Events) / ingest.wall.Seconds(), "events/s"},
		{"sqlite query 每事件", 4.3e3, float64(sql[0].wall.Nanoseconds()) / float64(spec.Events), "ns"},
		{"sqlite filtered 每事件", 0.6e3, float64(sql[1].wall.Nanoseconds()) / float64(spec.Events), "ns"},
	}
	fmt.Println("## 与上轮对比")
	fmt.Println()
	fmt.Println("上轮取 docs/benchmarks.md §2/§6 区间中值；本轮为固定负载集中位。")
	fmt.Println()
	fmt.Println("| 指标 | 上轮 | 本轮 | 变化 |")
	fmt.Println("| --- | ---: | ---: | ---: |")
	for _, r := range rows {
		delta := (r.cur - r.prev) / r.prev * 100
		fmt.Printf("| %s | %.1f %s | %.1f %s | %+.1f%% |\n",
			r.metric, r.prev, r.unit, r.cur, r.unit, delta)
	}
	fmt.Println()
	fmt.Println("时间类指标下降为改善；events/s 上升为改善。")
}
