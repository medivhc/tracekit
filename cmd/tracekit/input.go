package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"medivhc/tracekit"
)

// maxStdinLineBytes bounds one line read from stdin, matching the segment
// reader's limit.
const maxStdinLineBytes = 8 << 20

// claimStdin reports whether "-" was given as a source. "-" may not be mixed
// with --dir or other files: interleaving stdin with sorted segment files has
// no well-defined order, and pipes are the common case.
func (o *filterOptions) claimStdin() (bool, error) {
	use := false
	files := 0
	for _, p := range o.files {
		if p == "-" {
			use = true
			continue
		}
		files++
	}
	if !use {
		return false, nil
	}
	if o.dir != "" || files > 0 {
		return false, errors.New(`stdin ("-") must be the only source; remove --dir/--file`)
	}
	return true, nil
}

// eachEvent streams matching events from either segment files or stdin.
func eachEvent(f tracekit.QueryFilter, stdin io.Reader, useStdin bool, fn func(tracekit.Event) error) error {
	_, err := eachEventWithStats(f, stdin, useStdin, fn)
	return err
}

// eachEventWithStats is eachEvent plus the ScanStats counters for the pass.
// File scans delegate to tracekit.ScanWithStats so the CLI reports the same
// numbers as the Go/Python SDKs. Stdin has no segment file, so its Files and
// IndexSkipped stay zero while line/match counters track what was consumed.
func eachEventWithStats(f tracekit.QueryFilter, stdin io.Reader, useStdin bool,
	fn func(tracekit.Event) error) (tracekit.ScanStats, error) {
	if !useStdin {
		return tracekit.ScanWithStats(f, fn)
	}
	return scanStdinWithStats(stdin, f, fn)
}

// scanStdin decodes NDJSON from r and applies the same MatchEvent rules as the
// file path. Unlike a segment being written, EOF on a pipe is final, so a last
// line without a newline is still decoded.
func scanStdin(r io.Reader, f tracekit.QueryFilter, fn func(tracekit.Event) error) error {
	_, err := scanStdinWithStats(r, f, fn)
	return err
}

func scanStdinWithStats(r io.Reader, f tracekit.QueryFilter,
	fn func(tracekit.Event) error) (tracekit.ScanStats, error) {
	var stats tracekit.ScanStats
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxStdinLineBytes)
	line := 0
	matched := 0
	for sc.Scan() {
		line++
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		stats.Lines++
		ev, err := tracekit.DecodeLine(raw)
		if err != nil {
			stats.BadLines++
			if f.SkipBad {
				stats.Skipped++
				continue
			}
			return stats, fmt.Errorf("stdin:%d: %w", line, err)
		}
		if !tracekit.MatchEvent(f, ev) {
			continue
		}
		if err := fn(ev); err != nil {
			return stats, err
		}
		matched++
		stats.Matched++
		if f.Limit > 0 && matched >= f.Limit {
			return stats, nil
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			stats.BadLines++
			return stats, fmt.Errorf("stdin:%d: line exceeds %d bytes", line+1, maxStdinLineBytes)
		}
		return stats, err
	}
	return stats, nil
}

// queryScanStats is the JSON shape printed by "tracekit query --stats". Its
// snake_case keys match Python ScanStats.to_dict() and the other CLI JSON.
type queryScanStats struct {
	Files        int   `json:"files"`
	IndexSkipped int   `json:"index_skipped"`
	Lines        int64 `json:"lines"`
	BadLines     int64 `json:"bad_lines"`
	Skipped      int64 `json:"skipped"`
	Matched      int64 `json:"matched"`
}

func writeQueryScanStats(w io.Writer, stats tracekit.ScanStats) error {
	return json.NewEncoder(w).Encode(queryScanStats{
		Files:        stats.Files,
		IndexSkipped: stats.IndexSkipped,
		Lines:        stats.Lines,
		BadLines:     stats.BadLines,
		Skipped:      stats.Skipped,
		Matched:      stats.Matched,
	})
}

// valueFlags lists query flags that consume the following argument. A "-" that
// follows one of them is a value (for example "--file -"), not stdin.
var valueFlags = map[string]bool{
	"dir": true, "file": true, "trace": true, "span": true, "parent": true,
	"event": true, "kv": true, "since": true, "until": true, "last": true,
	"level": true, "levels": true, "limit": true, "format": true, "agg": true, "agg-field": true,
	"group-by": true, "top": true,
}

// extractStdinArg removes a bare "-" from args so flags may follow it
// (query - --event x). It returns whether stdin was requested.
func extractStdinArg(args []string) ([]string, bool) {
	out := make([]string, 0, len(args))
	stdin := false
	for i, a := range args {
		if a == "-" && !(i > 0 && valueFlag(args[i-1])) {
			stdin = true
			continue
		}
		out = append(out, a)
	}
	return out, stdin
}

func valueFlag(prev string) bool {
	if prev == "" || prev == "-" || prev == "--" || !strings.HasPrefix(prev, "-") {
		return false
	}
	name := strings.TrimLeft(prev, "-")
	if strings.Contains(name, "=") {
		return false
	}
	return valueFlags[name]
}
