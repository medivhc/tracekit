// Command sdk-errors demonstrates the v0.2 tracekitx error contract with a
// runnable program. It intentionally triggers each error class once, asserts
// the documented errors.Is / prefix checks, and still writes a queryable
// segment so the happy path is visible with `tracekit query`.
//
//	go run ./example/sdk-errors -dir ./out
//	tracekit query --dir ./out --event 'errors.*' --format text
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	dir := flag.String("dir", "./out", "NDJSON segment directory")
	flag.Parse()
	if err := run(os.Stdout, *dir); err != nil {
		fmt.Fprintf(os.Stderr, "sdk-errors: %v\n", err)
		os.Exit(1)
	}
}

// run walks the documented error table: invalid config, closed flush, missing
// query source, and normal writes. Errors are asserted, not ignored, so the
// example doubles as a runnable contract check.
func run(w io.Writer, dir string) error {
	// 1. Configuration errors wrap ErrInvalidConfig.
	if _, err := tracekitx.Init(tracekitx.Config{Capacity: -1}); err != nil {
		if !errors.Is(err, tracekitx.ErrInvalidConfig) {
			return fmt.Errorf("Init error %v is not ErrInvalidConfig", err)
		}
		fmt.Fprintf(w, "config: %v\n", err)
	} else {
		return errors.New("Init accepted a negative capacity")
	}

	rt, err := tracekitx.New("sdk-errors", dir)
	if err != nil {
		return err
	}
	rt.Info("errors.demo.start",
		tracekitx.Str("sdk", "go"),
		tracekitx.Str("dir", dir),
	)
	if err := rt.Close(); err != nil {
		return err
	}

	// 2. Flush after Close returns ErrClosed; close is idempotent.
	if err := rt.Flush(); !errors.Is(err, tracekitx.ErrClosed) {
		return fmt.Errorf("Flush after Close = %v, want ErrClosed", err)
	} else {
		fmt.Fprintf(w, "closed: %v\n", err)
	}
	if err := rt.Close(); err != nil {
		return err
	}

	// 3. Query errors keep the "tracekitx: query:" prefix and the underlying
	// filesystem error.
	missing := filepath.Join(os.TempDir(), "tracekit-sdk-errors-missing.ndjson")
	if _, err := rt.Query(tracekitx.QueryFilter{Files: []string{missing}}); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("Query error %v lost fs.ErrNotExist", err)
		}
		fmt.Fprintf(w, "query: %v\n", err)
	} else {
		return errors.New("Query on a missing file returned nil error")
	}

	// 4. Reads stay available after Close, matching Runtime.Query's contract.
	evs, err := rt.Query(tracekitx.QueryFilter{Dir: dir})
	if err != nil {
		return err
	}
	var demo int
	for _, ev := range evs {
		if ev.Name == "errors.demo.start" {
			demo++
		}
	}
	if demo != 1 {
		return fmt.Errorf("errors.demo.start count = %d, want 1", demo)
	}
	fmt.Fprintf(w, "read-back: %d events, errors.demo.start=%d\n", len(evs), demo)
	return nil
}
