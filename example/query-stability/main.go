// Command query-stability generates a tiny, byte-for-byte deterministic
// dataset for checking that tracekit query output is stable across repeated
// runs.
//
// Two segments are written in reverse lexical order on purpose: the CLI scans
// files in sorted path order, not in creation order. Equal aggregate values and
// counts make the tie-break rule (group key ascending) visible, and one queue
// event omits dur so skipped samples are part of the output.
//
//	go run ./example/query-stability -dir ./traces-stability
//	go run ./cmd/tracekit query --dir ./traces-stability --limit 3 --format logfmt
//
// The example only writes data; the queries and expected output live in
// docs/query-output-stability.md and example/query-stability/README.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit"
)

const (
	defaultDir = "./traces-stability"

	segmentA = "segment-01.ndjson"
	segmentB = "segment-02.ndjson"

	eventCount = 6
)

// baseTime is fixed so repeated generations produce identical bytes. Do not
// replace it with time.Now(): golden output and stdin comparisons rely on it.
var baseTime = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

type summary struct {
	Dir      string
	Events   int
	Segments int
	Bytes    int64
}

func main() {
	dir := flag.String("dir", defaultDir, "NDJSON segment directory")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "query-stability: unexpected arguments %q\n", flag.Args())
		os.Exit(2)
	}
	s, err := run(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "query-stability: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("dir=%s events=%d segments=%d bytes=%d\n",
		s.Dir, s.Events, s.Segments, s.Bytes)
	fmt.Printf("scan order: %s, %s (lexical, creation order ignored)\n", segmentA, segmentB)
	fmt.Println()
	fmt.Println("next:")
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --limit 3 --format logfmt\n", s.Dir)
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --event 'http.*' --agg sum --agg-field bytes --group-by kv:path --format text\n", s.Dir)
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --agg p95 --agg-field dur --group-by event --format jsonl\n", s.Dir)
}

// run writes the two segments and returns their combined size. Existing
// segment-*.ndjson files are replaced, so rerunning the example does not
// accumulate duplicate events. Other files in dir are left alone.
func run(dir string) (summary, error) {
	if dir == "" {
		return summary{}, fmt.Errorf("empty -dir")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return summary{}, err
	}
	old, err := filepath.Glob(filepath.Join(dir, "segment-*.ndjson"))
	if err != nil {
		return summary{}, err
	}
	for _, name := range old {
		if err := os.Remove(name); err != nil {
			return summary{}, err
		}
	}

	// Write segment-02 first: a correct implementation still reads segment-01
	// first because collectFiles sorts paths lexically.
	b, err := writeSegment(dir, segmentB, []tracekit.Event{
		event(5, tracekit.LevelInfo, "db.query", 0x106, map[string]any{
			"table": "items", "rows": 10, "bytes": 512, "dur": int64(3_000_000),
		}),
	})
	if err != nil {
		return summary{}, err
	}
	a, err := writeSegment(dir, segmentA, []tracekit.Event{
		// Three equal sums prove the value-desc/group-asc tie-break. Insertion
		// order differs between the maps so JSON key sorting is exercised too.
		event(0, tracekit.LevelInfo, "http.request.end", 0x101, map[string]any{
			"status": 200, "path": "/alpha", "bytes": 100, "dur": int64(1_000_000),
		}),
		event(1, tracekit.LevelInfo, "http.request.end", 0x102, map[string]any{
			"path": "/beta", "dur": int64(1_000_000), "bytes": 100, "status": 200,
		}),
		event(2, tracekit.LevelInfo, "http.request.end", 0x103, map[string]any{
			"bytes": 100, "status": 200, "dur": int64(1_000_000), "path": "/gamma",
		}),
		event(3, tracekit.LevelInfo, "queue.enqueue", 0x104, map[string]any{
			"queue": "inbound", "len": 64, "bytes": 256, "dur": int64(2_000_000),
		}),
		// Missing dur: p95 reports skipped=1 instead of treating it as zero.
		event(4, tracekit.LevelWarn, "queue.enqueue", 0x105, map[string]any{
			"queue": "outbound", "len": 8, "bytes": 32,
		}),
	})
	if err != nil {
		return summary{}, err
	}
	return summary{
		Dir:      filepath.Clean(dir),
		Events:   eventCount,
		Segments: 2,
		Bytes:    a + b,
	}, nil
}

func event(i int, level tracekit.Level, name string, span uint64, kv map[string]any) tracekit.Event {
	return tracekit.Event{
		Version:  1,
		TimeNS:   baseTime.Add(time.Duration(i) * time.Millisecond).UnixNano(),
		Level:    level,
		TraceID:  0x100,
		SpanID:   span,
		ParentID: 0,
		Name:     name,
		KV:       kv,
	}
}

func writeSegment(dir, name string, events []tracekit.Event) (int64, error) {
	buf := make([]byte, 0, 512)
	for _, ev := range events {
		line, err := ev.MarshalJSON()
		if err != nil {
			return 0, fmt.Errorf("encode %s: %w", ev.Name, err)
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf, 0o644); err != nil {
		return 0, err
	}
	return int64(len(buf)), nil
}
