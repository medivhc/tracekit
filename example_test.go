package tracekit_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"medivhc/tracekit"
)

// ExampleParseLevel shows the accepted level names and aliases. Unknown names
// return LevelTrace and false, so callers can fall back to a default.
func ExampleParseLevel() {
	for _, name := range []string{"info", "warning", "loud"} {
		level, ok := tracekit.ParseLevel(name)
		fmt.Printf("%s -> %v (%t)\n", name, level, ok)
	}
	// Output:
	// info -> info (true)
	// warning -> warn (true)
	// loud -> trace (false)
}

// ExampleParseID parses the two id forms accepted by the CLI. Invalid input is
// quoted in the error and clipped to 120 bytes, so a very long argument stays
// readable in logs.
func ExampleParseID() {
	id, _ := tracekit.ParseID("0x2a")
	fmt.Println(id)
	_, err := tracekit.ParseID("zz")
	fmt.Println(err)
	// Output:
	// 42
	// tracekit: parse id "zz": want decimal or 0x-prefixed hex: invalid syntax
}

// ExampleDecodeLine round-trips one event through the public encoder and the
// line decoder. It is the building block for stream processing a segment
// without loading the whole file.
func ExampleDecodeLine() {
	var buf bytes.Buffer
	enc, err := tracekit.NewEventEncoder(&buf, tracekit.ExportJSONL, nil)
	if err != nil {
		panic(err)
	}
	err = enc.Encode(&tracekit.Event{
		Version: 1,
		Time:    time.Unix(0, 0).UTC(),
		Level:   tracekit.LevelWarn,
		Name:    "task.deliver",
		KV:      map[string]any{"result": "failed"},
	})
	if err != nil {
		panic(err)
	}
	if err := enc.Close(); err != nil {
		panic(err)
	}

	ev, err := tracekit.DecodeLine(bytes.TrimSpace(buf.Bytes()))
	if err != nil {
		panic(err)
	}
	fmt.Println(ev.Name, ev.Level, ev.KV["result"])
	// Output: task.deliver warn failed
}

// ExampleQuery reads a segment written by an EventEncoder and filters it with
// a glob. QueryFilter.Files accepts a single segment; QueryFilter.Dir is for a
// directory of *.ndjson files.
func ExampleQuery() {
	dir, err := os.MkdirTemp("", "tracekit-example-query-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, "example.ndjson")
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	enc, err := tracekit.NewEventEncoder(f, tracekit.ExportJSONL, nil)
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"queue.enqueue", "queue.dequeue", "task.deliver"} {
		ev := &tracekit.Event{
			Version: 1,
			Time:    time.Unix(0, 0).UTC(),
			Level:   tracekit.LevelInfo,
			Name:    name,
		}
		if err := enc.Encode(ev); err != nil {
			panic(err)
		}
	}
	if err := enc.Close(); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}

	events, err := tracekit.Query(tracekit.QueryFilter{
		Files: []string{path},
		Event: "queue.*",
	})
	if err != nil {
		panic(err)
	}
	for _, ev := range events {
		fmt.Println(ev.Name)
	}
	// Output:
	// queue.enqueue
	// queue.dequeue
}
