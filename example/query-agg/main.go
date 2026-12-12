// Command query-agg is the runnable companion to the aggregation and export
// section of docs/query-cli-guide.md and docs/aggregation-export-tutorial.md.
//
// It writes a deterministic NDJSON dataset with three event families, numeric
// dur/bytes fields and mixed levels, then prints the query commands that show
// count/group-by aggregation plus CSV/JSON export:
//
//	go run ./example/query-agg -dir ./traces-agg
//	go run ./cmd/tracekit query --dir ./traces-agg --agg count \
//	  --group-by event --top 5 --format text
//
// Events are emitted through the core API with deterministic trace/span ids,
// so --group-by trace/span works without emitting span lifecycle events.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"medivhc/tracekit"
)

const defaultEvents = 200

type summary struct {
	Dir    string
	Events int
	Bytes  int64
}

func main() {
	dir := flag.String("dir", "./traces-agg", "NDJSON segment directory")
	events := flag.Int("events", defaultEvents, "number of events to generate")
	flag.Parse()
	if *events < 1 {
		fmt.Fprintln(os.Stderr, "query-agg: -events must be >= 1")
		os.Exit(2)
	}
	s, err := run(*dir, *events)
	if err != nil {
		fmt.Fprintf(os.Stderr, "query-agg: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("dir=%s events=%d bytes=%d\n", s.Dir, s.Events, s.Bytes)
	fmt.Println()
	fmt.Println("next:")
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --agg count --group-by event --top 5 --format text\n", s.Dir)
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --agg sum --agg-field bytes --group-by event --format csv\n", s.Dir)
	fmt.Printf("  go run ./cmd/tracekit query --dir %s --format json-array --limit 2\n", s.Dir)
}

// run writes events with a fixed shape so README examples and tests can assert
// exact group counts. It never starts a server.
func run(dir string, events int) (summary, error) {
	tr, err := tracekit.Init(tracekit.Config{
		Dir:           dir,
		Capacity:      1 << 10,
		SegmentBytes:  1 << 20,
		FlushInterval: 5 * time.Millisecond,
	})
	if err != nil {
		return summary{}, err
	}
	for i := 0; i < events; i++ {
		emitOne(tr, i)
	}
	if err := tr.Close(); err != nil {
		return summary{}, err
	}
	written, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		return summary{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return summary{}, err
	}
	var size int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".ndjson") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return summary{}, err
		}
		size += info.Size()
	}
	return summary{Dir: dir, Events: len(written), Bytes: size}, nil
}

// emitOne writes one event in a repeating 5-way mix:
//
//	i%5 < 3  http.request.end (status/dur/bytes)
//	i%5 == 3 queue.enqueue     (queue/len/bytes/dur)
//	otherwise db.query         (table/rows/bytes/dur/ok)
//
// Levels are independently mixed so --group-by level has several groups.
func emitOne(tr *tracekit.Tracer, i int) {
	// Ten events per trace; parent stays zero so the root span is easy to spot.
	span := tracekit.Span{
		TraceID: 0x1000 + uint64(i/10),
		ID:      0x2000 + uint64(i),
	}
	level := tracekit.LevelInfo
	switch {
	case i%50 == 0:
		level = tracekit.LevelError
	case i%10 == 0:
		level = tracekit.LevelWarn
	case i%13 == 0:
		level = tracekit.LevelDebug
	}

	switch {
	case i%5 < 3:
		status := 200
		switch {
		case i%50 == 0:
			status = 500
		case i%17 == 0:
			status = 404
		}
		method := "GET"
		if i%2 == 0 {
			method = "POST"
		}
		tr.EmitSpan(span, level, "http.request.end",
			tracekit.Str("method", method),
			tracekit.Str("path", fmt.Sprintf("/api/v1/items/%d", i%10)),
			tracekit.Int("status", int64(status)),
			tracekit.Dur("dur", time.Duration(i%23+1)*time.Millisecond),
			tracekit.Int("bytes", int64(512+i%4096)))
	case i%5 == 3:
		queue := "inbound"
		if i%2 == 0 {
			queue = "outbound"
		}
		tr.EmitSpan(span, level, "queue.enqueue",
			tracekit.Str("queue", queue),
			tracekit.Int("len", int64(i%8192)),
			tracekit.Int("bytes", int64(i%8192)),
			tracekit.Dur("dur", time.Duration(i%7)*time.Millisecond))
	default:
		table := "items"
		if i%2 == 0 {
			table = "orders"
		}
		tr.EmitSpan(span, level, "db.query",
			tracekit.Str("table", table),
			tracekit.Int("rows", int64(i%500)),
			tracekit.Int("bytes", int64((i%500)*128)),
			tracekit.Dur("dur", time.Duration(i%11)*time.Millisecond),
			tracekit.Bool("ok", i%97 != 0))
	}
}
