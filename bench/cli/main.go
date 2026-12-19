// Command cli benchmarks the tracekit query CLI end to end.
//
// It generates deterministic NDJSON datasets (default 10 MB and 100 MB),
// builds ./cmd/tracekit, then runs representative query shapes as subprocesses
// and reports wall time and, where the platform exposes it, peak RSS (wait4
// rusage on Linux, macOS and Android; n/a on Windows). Output is a markdown
// table meant to be pasted into docs/benchmarks.md.
//
//	go run ./bench/cli -dir /tmp/tracekit-bench -count 3
//	go run ./bench/cli -dir /tmp/tracekit-bridge-bench -suite bridge -count 3
//	go run ./bench/cli -dir /tmp/tracekit-stats-bench -suite stats -count 3
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const segmentBytes = 16 << 20

type dataset struct {
	dir      string
	bytes    int64
	events   int
	segments int
}

// baseTime is fixed so generated data and per-line decisions are reproducible.
var baseTime = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

func generateDataset(dir string, target, segLimit int64) (dataset, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dataset{}, err
	}
	// Reusing -dir with -keep must not mix old segments into a smaller dataset.
	// Only remove this tool's own files (fixed timestamp prefix), never other
	// tracekit segments that may live in the same directory.
	prefix := fmt.Sprintf("tracekit-%020d-", baseTime.Unix())
	old, err := filepath.Glob(filepath.Join(dir, prefix+"*.ndjson"))
	if err != nil {
		return dataset{}, err
	}
	for _, name := range old {
		if err := os.Remove(name); err != nil {
			return dataset{}, err
		}
	}
	ds := dataset{dir: dir}
	var (
		file     *os.File
		w        *bufio.Writer
		segBytes int64
	)
	open := func() error {
		name := prefix + fmt.Sprintf("%06d.ndjson", ds.segments)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		file, w = f, bufio.NewWriterSize(f, 256<<10)
		segBytes = 0
		ds.segments++
		return nil
	}
	if err := open(); err != nil {
		return ds, err
	}
	for ds.bytes < target {
		line := buildLine(ds.events)
		if _, err := w.WriteString(line); err != nil {
			return ds, err
		}
		n := int64(len(line))
		ds.bytes += n
		segBytes += n
		ds.events++
		if segLimit > 0 && segBytes >= segLimit {
			if err := w.Flush(); err != nil {
				return ds, err
			}
			if err := file.Close(); err != nil {
				return ds, err
			}
			if err := open(); err != nil {
				return ds, err
			}
		}
	}
	if err := w.Flush(); err != nil {
		return ds, err
	}
	if err := file.Close(); err != nil {
		return ds, err
	}
	return ds, nil
}

// buildLine renders one event. The mix is roughly 60% HTTP, 20% queue and 20%
// database so glob, level, numeric-kv and limit paths all have hits.
func buildLine(i int) string {
	tsNS := baseTime.Add(time.Duration(i) * time.Millisecond).UnixNano()
	level := "info"
	switch {
	case i%50 == 0:
		level = "error"
	case i%10 == 0:
		level = "warn"
	case i%13 == 0:
		level = "debug"
	}
	trace := uint64(0x1000000 + i/4)
	span := uint64(0x2000000 + i)
	parent := "0"
	if i%4 != 0 {
		parent = fmt.Sprintf("0x%x", span-1)
	}

	var event, kv string
	switch {
	case i%5 < 3: // 60% HTTP
		status := 200
		switch {
		case i%50 == 0:
			status = 500
		case i%17 == 0:
			status = 404
		}
		event = "http.request"
		kv = fmt.Sprintf(`"method":"GET","path":"/api/v1/items/%d","status":%d,"dur":%d,"bytes":%d,"peer":"10.0.%d.%d"`,
			i%1000, status, int64(i%23+1)*int64(time.Millisecond), 512+i%4096, i%250, (i/250)%250)
	case i%5 == 3: // 20% queue
		queue := "inbound"
		if i%2 == 0 {
			queue = "outbound"
		}
		event = "queue.drop"
		kv = fmt.Sprintf(`"queue":%q,"len":%d,"reason":"backpressure","dur":%d`,
			queue, i%8192, int64(i%7)*int64(time.Millisecond))
	default: // 20% database
		event = "db.query"
		kv = fmt.Sprintf(`"op":"select","table":"items","rows":%d,"dur":%d,"ok":%t`,
			i%500, int64(i%11)*int64(time.Millisecond), i%97 != 0)
	}
	return fmt.Sprintf(
		`{"v":1,"ts":%q,"ts_ns":%d,"level":%q,"trace":"0x%x","span":"0x%x","parent":%q,"event":%q,"kv":{%s}}`+"\n",
		time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano), tsNS, level, trace, span, parent, event, kv)
}

type scenario struct {
	name  string
	flags []string
	stdin bool
}

func scenarios(since string) []scenario {
	return []scenario{
		{name: "all", flags: []string{"--dir", "%DIR%"}},
		{name: "event-glob", flags: []string{"--dir", "%DIR%", "--event", "http.*"}},
		{name: "level>=warn", flags: []string{"--dir", "%DIR%", "--level", "warn"}},
		{name: "kv-status>=500", flags: []string{"--dir", "%DIR%", "--kv", "status>=500"}},
		{name: "combined", flags: []string{"--dir", "%DIR%", "--event", "http.*", "--kv", "status>=500"}},
		{name: "time-window", flags: []string{"--dir", "%DIR%", "--since", since}},
		{name: "limit-100", flags: []string{"--dir", "%DIR%", "--event", "queue.*", "--limit", "100"}},
		{name: "text-1000", flags: []string{"--dir", "%DIR%", "--event", "http.*", "--limit", "1000", "--format", "text"}},
		{name: "agg-p95-dur", flags: []string{"--dir", "%DIR%", "--event", "http.*", "--agg", "p95", "--agg-field", "dur"}},
		// t17 aggregation/export shapes. Count scans every event; group-by adds
		// a map per dimension; csv/json-array exercise the export encoders.
		{name: "agg-count", flags: []string{"--dir", "%DIR%", "--agg", "count"}},
		{name: "agg-count-by-event-top10", flags: []string{"--dir", "%DIR%", "--agg", "count", "--group-by", "event", "--top", "10"}},
		{name: "agg-sum-bytes-by-event", flags: []string{"--dir", "%DIR%", "--agg", "sum", "--agg-field", "bytes", "--group-by", "event"}},
		{name: "agg-p95-dur-by-status", flags: []string{"--dir", "%DIR%", "--agg", "p95", "--agg-field", "dur", "--group-by", "kv:status", "--top", "10"}},
		{name: "format-csv", flags: []string{"--dir", "%DIR%", "--format", "csv"}},
		{name: "format-json-array", flags: []string{"--dir", "%DIR%", "--format", "json-array"}},
		{name: "stdin-glob", flags: []string{"-", "--event", "http.*"}, stdin: true},
	}
}

// statsScenarios pairs plain `tracekit stats` shapes with `--index auto`
// variants over the same dataset. recentSince starts at 95% of the timeline so
// multi-segment corpora can skip all but the last segment via the segment
// index, while single-segment corpora still exercise the indexed decoding path.
func statsScenarios(recentSince string) []scenario {
	return []scenario{
		{name: "all", flags: []string{"--dir", "%DIR%"}},
		{name: "all --index auto", flags: []string{"--dir", "%DIR%", "--index", "auto"}},
		{name: "event-glob", flags: []string{"--dir", "%DIR%", "--event", "http.*"}},
		{name: "event-glob --index auto", flags: []string{"--dir", "%DIR%", "--event", "http.*", "--index", "auto"}},
		{name: "by-event-json", flags: []string{"--dir", "%DIR%", "--by", "event", "--json"}},
		{name: "by-event-json --index auto", flags: []string{"--dir", "%DIR%", "--by", "event", "--json", "--index", "auto"}},
		{name: "recent-window", flags: []string{"--dir", "%DIR%", "--since", recentSince}},
		{name: "recent-window --index auto", flags: []string{"--dir", "%DIR%", "--since", recentSince, "--index", "auto"}},
	}
}

// bridgeScenarios mirrors the query scenarios against an existing SQLite
// bridge database. --stats variants cover the T-49 counter output without
// changing stdout; the raw cases exercise the alternate output path; the
// format-* cases cover the T-51 formatters shared with `tracekit query`.
func bridgeScenarios(since string) []scenario {
	return []scenario{
		{name: "all", flags: []string{"--db", "%DB%"}},
		{name: "all --stats", flags: []string{"--db", "%DB%", "--stats"}},
		{name: "event-glob", flags: []string{"--db", "%DB%", "--event", "http.*"}},
		{name: "level>=warn", flags: []string{"--db", "%DB%", "--level", "warn"}},
		{name: "kv-status>=500", flags: []string{"--db", "%DB%", "--kv", "status>=500"}},
		{name: "combined", flags: []string{"--db", "%DB%", "--event", "http.*", "--kv", "status>=500"}},
		{name: "time-window", flags: []string{"--db", "%DB%", "--since", since}},
		{name: "limit-100", flags: []string{"--db", "%DB%", "--event", "queue.*", "--limit", "100"}},
		{name: "limit-100 --stats", flags: []string{"--db", "%DB%", "--event", "queue.*", "--limit", "100", "--stats"}},
		{name: "raw-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--raw"}},
		{name: "raw-1000 --stats", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--raw", "--stats"}},
		{name: "format-json-array-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "json-array"}},
		{name: "format-csv-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "csv"}},
		{name: "format-text-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "text"}},
		{name: "format-table-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "table"}},
		{name: "format-logfmt-1000", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "logfmt"}},
		{name: "format-table-1000 --stats", flags: []string{"--db", "%DB%", "--event", "http.*", "--limit", "1000", "--format", "table", "--stats"}},
	}
}

func expandFlags(flags []string, dir, db string) []string {
	args := make([]string, 0, len(flags))
	for _, f := range flags {
		f = strings.ReplaceAll(f, "%DIR%", dir)
		f = strings.ReplaceAll(f, "%DB%", db)
		args = append(args, f)
	}
	return args
}

type measurement struct {
	wall  time.Duration
	rss   int64 // KiB
	rssOK bool
}

type row struct {
	size     string
	scenario string
	events   int
	wall     time.Duration
	rss      int64
	rssOK    bool
}

func runOnce(bin string, args []string, stdinFiles []string) (measurement, error) {
	cmd := exec.Command(bin, args...)
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return measurement{}, err
	}
	defer devNull.Close()
	// Use /dev/null rather than io.Discard: a non-*os.File would make os/exec
	// copy every output byte through a pipe, inflating output-heavy timings.
	cmd.Stdout = devNull
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if len(stdinFiles) > 0 {
		readers := make([]io.Reader, 0, len(stdinFiles))
		closers := make([]*os.File, 0, len(stdinFiles))
		for _, name := range stdinFiles {
			f, err := os.Open(name)
			if err != nil {
				return measurement{}, err
			}
			closers = append(closers, f)
			readers = append(readers, f)
		}
		cmd.Stdin = io.MultiReader(readers...)
		defer func() {
			for _, f := range closers {
				f.Close()
			}
		}()
	}
	start := time.Now()
	err = cmd.Run()
	wall := time.Since(start)
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return measurement{}, err
		}
		return measurement{}, fmt.Errorf("exit: %v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	rss, ok := processPeakRSSKB(cmd.ProcessState)
	return measurement{wall: wall, rss: rss, rssOK: ok}, nil
}

func median(values []time.Duration) time.Duration {
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func medianInt64(values []int64) int64 {
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func seedSegmentIndex(bin, dir string) error {
	cmd := exec.Command(bin, "index", "--dir", dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("index %s: %v (%s)", dir, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func seedBridgeDB(bin, db, dir string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(db + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	cmd := exec.Command(bin, "bridge", "sync", "--db", db, "--dir", dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("seed %s: %v (%s)", db, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func measureScenarios(bin, sizeLabel string, ds dataset, files, command []string, scenarios []scenario, db string, count int) ([]row, error) {
	rows := make([]row, 0, len(scenarios))
	for _, sc := range scenarios {
		args := make([]string, 0, len(command)+len(sc.flags))
		args = append(args, command...)
		args = append(args, expandFlags(sc.flags, ds.dir, db)...)
		var stdinFiles []string
		if sc.stdin {
			stdinFiles = files
		}
		if _, err := runOnce(bin, args, stdinFiles); err != nil {
			return nil, fmt.Errorf("warmup %s/%s: %v", sizeLabel, sc.name, err)
		}
		wall := make([]time.Duration, 0, count)
		rss := make([]int64, 0, count)
		rssOK := true
		for i := 0; i < count; i++ {
			m, err := runOnce(bin, args, stdinFiles)
			if err != nil {
				return nil, fmt.Errorf("%s/%s: %v", sizeLabel, sc.name, err)
			}
			wall = append(wall, m.wall)
			rss = append(rss, m.rss)
			rssOK = rssOK && m.rssOK
		}
		rows = append(rows, row{
			size: sizeLabel, scenario: sc.name, events: ds.events,
			wall: median(wall), rss: medianInt64(rss), rssOK: rssOK,
		})
	}
	return rows, nil
}

func printRows(rows []row) {
	fmt.Println("| 数据集 | 场景 | 事件数 | 中位耗时 | 峰值 RSS | 输入吞吐 |")
	fmt.Println("| --- | --- | --- | --- | --- | --- |")
	for _, r := range rows {
		inputMB := 10.0
		if r.size == "100 MB" {
			inputMB = 100.0
		}
		mbps := inputMB / r.wall.Seconds()
		rss := "n/a"
		if r.rssOK {
			rss = fmt.Sprintf("%.0f MB", float64(r.rss)/1024)
		}
		fmt.Printf("| %s | %s | %d | %.0f ms | %s | %.0f MB/s |\n",
			r.size, r.scenario, r.events, float64(r.wall)/float64(time.Millisecond),
			rss, mbps)
	}
}

func main() {
	dir := flag.String("dir", "", "working directory for data/binary (default: temp dir)")
	count := flag.Int("count", 3, "measured runs per scenario (after one warmup)")
	root := flag.String("root", ".", "tracekit repository root")
	suite := flag.String("suite", "query", "benchmark suite: query|bridge|stats|all")
	keep := flag.Bool("keep", false, "keep generated data and binary")
	flag.Parse()

	if *count < 1 {
		fmt.Fprintln(os.Stderr, "bench/cli: -count must be >= 1")
		os.Exit(2)
	}
	if *suite != "query" && *suite != "bridge" && *suite != "stats" && *suite != "all" {
		fmt.Fprintf(os.Stderr, "bench/cli: -suite must be query, bridge, stats or all, got %q\n", *suite)
		os.Exit(2)
	}
	if _, err := os.Stat(filepath.Join(*root, "go.mod")); err != nil {
		fmt.Fprintf(os.Stderr, "bench/cli: %s does not look like the repo root (go.mod: %v)\n", *root, err)
		os.Exit(2)
	}
	work := *dir
	if work == "" {
		tmp, err := os.MkdirTemp("", "tracekit-bench-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "bench/cli:", err)
			os.Exit(1)
		}
		work = tmp
		if !*keep {
			defer os.RemoveAll(work)
		}
	}
	if *keep {
		fmt.Fprintf(os.Stderr, "bench/cli: keeping data in %s\n", work)
	}

	bin := filepath.Join(work, "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/tracekit")
	build.Dir = *root
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "bench/cli: go build:", err)
		os.Exit(1)
	}

	type sized struct {
		label  string
		target int64
	}
	sizes := []sized{{"10 MB", 10_000_000}, {"100 MB", 100_000_000}}
	var queryRows, bridgeRows, statsRows []row

	for _, size := range sizes {
		dir := filepath.Join(work, strings.ReplaceAll(size.label, " ", ""))
		ds, err := generateDataset(dir, size.target, segmentBytes)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bench/cli: generate:", err)
			os.Exit(1)
		}
		// Events are 1ms apart, so starting 1/20 of the span in keeps the last
		// ~95% for both dataset sizes (a fixed offset would differ per size).
		since := baseTime.Add(time.Duration(ds.events) * time.Millisecond / 20).
			UTC().Format(time.RFC3339Nano)
		recentSince := baseTime.Add(time.Duration(ds.events) * time.Millisecond * 95 / 100).
			UTC().Format(time.RFC3339Nano)
		files, err := filepath.Glob(filepath.Join(ds.dir, "*.ndjson"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "bench/cli: glob:", err)
			os.Exit(1)
		}
		sort.Strings(files)
		fmt.Fprintf(os.Stderr, "bench/cli: %s: %d events, %d segments, %.1f MB\n",
			size.label, ds.events, ds.segments, float64(ds.bytes)/1e6)

		if *suite == "query" || *suite == "all" {
			rows, err := measureScenarios(bin, size.label, ds, files,
				[]string{"query"}, scenarios(since), "", *count)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bench/cli:", err)
				os.Exit(1)
			}
			queryRows = append(queryRows, rows...)
		}
		if *suite == "bridge" || *suite == "all" {
			db := filepath.Join(work, "bridge-"+strings.ReplaceAll(size.label, " ", "")+".db")
			if err := seedBridgeDB(bin, db, ds.dir); err != nil {
				fmt.Fprintln(os.Stderr, "bench/cli: seed bridge:", err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "bench/cli: bridge %s seeded in %s\n", size.label, db)
			rows, err := measureScenarios(bin, size.label, ds, nil,
				[]string{"bridge", "query"}, bridgeScenarios(since), db, *count)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bench/cli:", err)
				os.Exit(1)
			}
			bridgeRows = append(bridgeRows, rows...)
		}
		if *suite == "stats" || *suite == "all" {
			if err := seedSegmentIndex(bin, ds.dir); err != nil {
				fmt.Fprintln(os.Stderr, "bench/cli: seed stats index:", err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "bench/cli: stats %s index built in %s\n", size.label, ds.dir)
			rows, err := measureScenarios(bin, size.label, ds, nil,
				[]string{"stats"}, statsScenarios(recentSince), "", *count)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bench/cli:", err)
				os.Exit(1)
			}
			statsRows = append(statsRows, rows...)
		}
	}

	printed := false
	for _, group := range [][]row{queryRows, bridgeRows, statsRows} {
		if len(group) == 0 {
			continue
		}
		if printed {
			fmt.Println()
		}
		printRows(group)
		printed = true
	}
}
