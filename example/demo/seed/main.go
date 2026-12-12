// Command seed writes a deterministic, realistic NDJSON dataset for the
// tracekit demo and query tool. It does not need a running service:
//
//	go run ./example/demo/seed -dir ./traces -events 2000
//	go run ./cmd/tracekit query --dir ./traces --last 30m --level warn --format text
//
// Every request produces one trace with HTTP, cache, database, external-call
// and queue stages. The mix deliberately includes slow calls, queue drops and
// 5xx responses so glob, level, numeric-kv and trace queries all have hits.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit"
)

const (
	defaultEvents       = 2000
	defaultSegmentBytes = 256 << 10
	maxEvents           = 1_000_000

	traceIDBase = uint64(0x9f00000000000000)
	spanIDBase  = uint64(0x5a00000000000000)
)

type options struct {
	Dir          string
	Events       int
	Window       time.Duration
	SegmentBytes int64
	Seed         int64
	Now          time.Time
}

type summary struct {
	Dir      string
	Events   int
	Traces   int
	Segments int
	Bytes    int64
	First    time.Time
	Last     time.Time
}

func main() {
	var o options
	flag.StringVar(&o.Dir, "dir", "./traces", "NDJSON segment directory")
	flag.IntVar(&o.Events, "events", defaultEvents, "approximate number of events to generate")
	flag.DurationVar(&o.Window, "window", 15*time.Minute, "spread events across the last window")
	flag.Int64Var(&o.SegmentBytes, "segment-bytes", defaultSegmentBytes, "roll to a new segment after roughly this many bytes")
	flag.Int64Var(&o.Seed, "seed", 7, "deterministic random seed")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintf(os.Stderr, "tracekit demo seed: unexpected arguments %q\n", flag.Args())
		os.Exit(2)
	}

	sum, err := generate(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tracekit demo seed:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d events / %d traces in %d segment(s), %.1f KiB -> %s\n",
		sum.Events, sum.Traces, sum.Segments, float64(sum.Bytes)/(1<<10), sum.Dir)
	if !sum.First.IsZero() {
		fmt.Printf("time range: %s .. %s (UTC)\n",
			sum.First.Format(time.RFC3339), sum.Last.Format(time.RFC3339))
	}
	fmt.Printf("\nnext:\n  go run ./cmd/tracekit query --dir %q --last 30m --level warn --format text\n", o.Dir)
}

// generate writes the dataset and returns what was produced. Events are spread
// over [Now-Window, Now] and split across tracekit-*.ndjson segments. Existing
// files are never deleted: rerunning into the same directory accumulates data,
// which is useful for testing rotation but means demos should use a fresh dir.
func generate(o options) (summary, error) {
	if o.Dir == "" {
		return summary{}, errors.New("empty -dir")
	}
	if o.Events <= 0 {
		return summary{}, fmt.Errorf("-events must be positive, got %d", o.Events)
	}
	if o.Events > maxEvents {
		return summary{}, fmt.Errorf("-events %d exceeds the %d event safety limit", o.Events, maxEvents)
	}
	if o.Window <= 0 {
		return summary{}, fmt.Errorf("-window must be positive, got %s", o.Window)
	}
	if o.SegmentBytes <= 0 {
		return summary{}, fmt.Errorf("-segment-bytes must be positive, got %d", o.SegmentBytes)
	}
	if o.Now.IsZero() {
		o.Now = time.Now().UTC()
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return summary{}, err
	}

	g := &generator{
		o:   o,
		rng: rand.New(rand.NewSource(o.Seed)),
	}
	g.summary.Dir = filepath.Clean(o.Dir)
	if err := g.run(); err != nil {
		_ = g.close()
		return summary{}, err
	}
	if err := g.close(); err != nil {
		return summary{}, err
	}
	return g.summary, nil
}

type generator struct {
	o       options
	rng     *rand.Rand
	summary summary

	file     *os.File
	w        *bufio.Writer
	segBytes int64
}

func (g *generator) run() error {
	now := g.o.Now
	start := now.Add(-g.o.Window)
	// A request emits 7-8 events; dividing by seven makes the final count land
	// close to -events while still spreading requests across most of the window.
	requests := g.o.Events / 7
	if requests < 1 {
		requests = 1
	}
	// Leave a little room for the final request's child events so the dataset
	// never claims a timestamp after "now".
	span := g.o.Window - 100*time.Millisecond
	if span < g.o.Window/2 {
		span = g.o.Window / 2
	}
	step := span / time.Duration(requests)
	if step <= 0 {
		step = time.Nanosecond
	}
	for req := 0; g.summary.Events < g.o.Events; req++ {
		if req > requests*4+8 {
			return errors.New("event budget did not converge")
		}
		if err := g.request(start.Add(step*time.Duration(req)), req); err != nil {
			return err
		}
	}
	return nil
}

// request emits one trace. Timestamps advance monotonically within the trace so
// `--trace` output reads like a real request even though events are not sorted
// globally after a restart.
func (g *generator) request(start time.Time, index int) error {
	rng := g.rng
	traceID := traceIDBase + uint64(index) + 1
	root := spanIDBase + uint64(index)*16 + 1
	child := uint64(0)
	nextSpan := func() uint64 {
		child++
		return root + child
	}

	svc := serviceNames[rng.Intn(len(serviceNames))]
	method := methods[rng.Intn(len(methods))]
	path := fmt.Sprintf("/api/v1/items/%d", 100+rng.Intn(900))
	peer := fmt.Sprintf("10.%d.%d.%d", rng.Intn(8), rng.Intn(250), 1+rng.Intn(250))
	g.summary.Traces++

	if err := g.emit(start, tracekit.LevelDebug, traceID, root, 0, "http.request.start", map[string]any{
		"svc": svc, "method": method, "path": path, "peer": peer,
	}); err != nil {
		return err
	}
	cur := start

	cacheDur := between(rng, 200*time.Microsecond, 4*time.Millisecond)
	cur = cur.Add(cacheDur)
	hit := rng.Intn(100) < 40
	if err := g.emit(cur, tracekit.LevelDebug, traceID, nextSpan(), root, "cache.get", map[string]any{
		"svc": svc, "key": fmt.Sprintf("item:%d", 100+rng.Intn(900)),
		"hit": hit, "dur": cacheDur,
	}); err != nil {
		return err
	}

	dbDur := between(rng, time.Millisecond, 12*time.Millisecond)
	cur = cur.Add(dbDur)
	dbErr := rng.Intn(100) < 3
	dbLevel := tracekit.LevelInfo
	dbKV := map[string]any{
		"svc": svc, "op": "select", "table": "items",
		"rows": 1 + rng.Intn(50), "ok": !dbErr, "dur": dbDur,
	}
	if dbErr {
		dbLevel = tracekit.LevelError
		dbKV["rows"] = 0
		dbKV["err"] = "deadlock"
	}
	if err := g.emit(cur, dbLevel, traceID, nextSpan(), root, "db.query", dbKV); err != nil {
		return err
	}

	extDur := between(rng, time.Millisecond, 20*time.Millisecond)
	cur = cur.Add(extDur)
	extErr := rng.Intn(100) < 2
	extLevel := tracekit.LevelInfo
	extKV := map[string]any{
		"svc": svc, "target": externalTargets[rng.Intn(len(externalTargets))],
		"ok": !extErr, "dur": extDur,
	}
	if extErr {
		extLevel = tracekit.LevelError
		extKV["err"] = "timeout"
	}
	if err := g.emit(cur, extLevel, traceID, nextSpan(), root, "ext.call", extKV); err != nil {
		return err
	}

	queue := queues[rng.Intn(len(queues))]
	queueLen := rng.Intn(8192)
	queueDur := between(rng, 50*time.Microsecond, time.Millisecond)
	cur = cur.Add(queueDur)
	if err := g.emit(cur, tracekit.LevelInfo, traceID, nextSpan(), root, "queue.enqueue", map[string]any{
		"svc": svc, "queue": queue, "len": queueLen, "dur": queueDur,
	}); err != nil {
		return err
	}
	if rng.Intn(100) < 12 {
		dropDur := between(rng, 20*time.Microsecond, 500*time.Microsecond)
		cur = cur.Add(dropDur)
		reason := dropReasons[rng.Intn(len(dropReasons))]
		if err := g.emit(cur, tracekit.LevelWarn, traceID, nextSpan(), root, "queue.drop", map[string]any{
			"svc": svc, "queue": queue, "len": queueLen,
			"reason": reason, "dur": dropDur,
		}); err != nil {
			return err
		}
		if rng.Intn(2) == 0 {
			retryDur := between(rng, time.Millisecond, 5*time.Millisecond)
			cur = cur.Add(retryDur)
			if err := g.emit(cur, tracekit.LevelWarn, traceID, nextSpan(), root, "queue.retry", map[string]any{
				"svc": svc, "queue": queue, "attempt": 1 + rng.Intn(3), "dur": retryDur,
			}); err != nil {
				return err
			}
		}
	} else {
		dequeueDur := between(rng, 100*time.Microsecond, 2*time.Millisecond)
		cur = cur.Add(dequeueDur)
		if err := g.emit(cur, tracekit.LevelInfo, traceID, nextSpan(), root, "queue.dequeue", map[string]any{
			"svc": svc, "queue": queue, "len": queueLen, "dur": dequeueDur,
		}); err != nil {
			return err
		}
	}

	status, doneLevel, errText := 200, tracekit.LevelInfo, ""
	switch {
	case dbErr || extErr || rng.Intn(200) == 0:
		status, doneLevel, errText = 500, tracekit.LevelError, "upstream_failed"
	case rng.Intn(100) < 4:
		status, doneLevel = 404, tracekit.LevelWarn
	}
	doneDur := between(rng, time.Millisecond, 5*time.Millisecond)
	cur = cur.Add(doneDur)
	doneKV := map[string]any{
		"svc": svc, "method": method, "path": path, "status": status,
		"dur": cur.Sub(start), "bytes": 200 + rng.Intn(8000),
		"peer": peer, "ok": status < 400,
	}
	if errText != "" {
		doneKV["err"] = errText
	}
	return g.emit(cur, doneLevel, traceID, root, 0, "http.request.done", doneKV)
}

func (g *generator) emit(ts time.Time, level tracekit.Level, trace, span, parent uint64, name string, kv map[string]any) error {
	ev := tracekit.Event{
		Version:  1,
		TimeNS:   ts.UnixNano(),
		Level:    level,
		TraceID:  trace,
		SpanID:   span,
		ParentID: parent,
		Name:     name,
		KV:       kv,
	}
	line, err := ev.MarshalJSON()
	if err != nil {
		return fmt.Errorf("encode %s: %w", name, err)
	}
	if g.file == nil {
		if err := g.openSegment(ev.TimeNS); err != nil {
			return err
		}
	}
	if _, err := g.w.Write(line); err != nil {
		return err
	}
	if err := g.w.WriteByte('\n'); err != nil {
		return err
	}

	n := int64(len(line)) + 1
	g.summary.Events++
	g.summary.Bytes += n
	g.segBytes += n
	t := time.Unix(0, ev.TimeNS).UTC()
	if g.summary.First.IsZero() || t.Before(g.summary.First) {
		g.summary.First = t
	}
	if t.After(g.summary.Last) {
		g.summary.Last = t
	}
	if g.segBytes >= g.o.SegmentBytes {
		return g.closeSegment()
	}
	return nil
}

func (g *generator) openSegment(firstNS int64) error {
	name := fmt.Sprintf("tracekit-%020d-%06d.ndjson", firstNS, g.summary.Segments)
	f, err := os.Create(filepath.Join(g.o.Dir, name))
	if err != nil {
		return err
	}
	g.file = f
	g.w = bufio.NewWriterSize(f, 64<<10)
	g.segBytes = 0
	g.summary.Segments++
	return nil
}

func (g *generator) closeSegment() error {
	if g.file == nil {
		return nil
	}
	flushErr := g.w.Flush()
	closeErr := g.file.Close()
	g.file, g.w = nil, nil
	g.segBytes = 0
	if flushErr != nil {
		return flushErr
	}
	return closeErr
}

func (g *generator) close() error {
	return g.closeSegment()
}

func between(rng *rand.Rand, min, max time.Duration) time.Duration {
	if max <= min {
		return min
	}
	return min + time.Duration(rng.Int63n(int64(max-min)+1))
}

var (
	serviceNames    = []string{"gateway", "checkout", "search", "worker"}
	methods         = []string{"GET", "GET", "GET", "POST"}
	queues          = []string{"inbound", "outbound", "retry"}
	dropReasons     = []string{"backpressure", "overflow", "shutdown"}
	externalTargets = []string{
		"payments", "inventory", "shipping", "auth",
	}
)
