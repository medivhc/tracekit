package tracekit

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"medivhc/tracekit/internal/tkwire"
)

// Files returns the NDJSON segment files selected by f, de-duplicated and
// sorted by name. Explicit files may point at a directory, in which case every
// *.ndjson inside it is included.
func Files(f QueryFilter) ([]string, error) {
	return collectFiles(f)
}

// DecodeLine parses one NDJSON event line in the format written by the
// segment sink. It is safe to call on a line that does not end in a newline.
func DecodeLine(line []byte) (Event, error) {
	w, ev, err := decodeWireHeader(line)
	if err != nil {
		return Event{}, err
	}
	w.attachKV(&ev)
	return ev, nil
}

// DecodeLineAt parses one NDJSON line and prefixes decode errors with
// source:lineNo, matching the errors returned by Scan. source may be a file
// path or any caller label; lineNo is 1-based. An empty source behaves like
// DecodeLine.
func DecodeLineAt(line []byte, source string, lineNo int) (Event, error) {
	ev, err := DecodeLine(line)
	if err != nil && source != "" {
		return Event{}, fmt.Errorf("%s:%d: %w", source, lineNo, err)
	}
	return ev, err
}

// MatchEvent reports whether ev satisfies f. It applies the same rules as
// Query and is exported so streaming consumers (stats/tail) can filter without
// duplicating the query semantics.
func MatchEvent(f QueryFilter, ev Event) bool {
	return f.match(ev)
}

// ScanStats reports what one scan pass examined. Files is counted after the
// optional SegmentIndex has removed skippable files; IndexSkipped counts the
// files the index removed, so Files+IndexSkipped is the number of discovered
// segments. Lines counts complete, non-empty physical lines; BadLines counts
// malformed or oversized lines; Skipped counts bad lines that SkipBad silently
// ignored.
type ScanStats struct {
	Files        int
	IndexSkipped int
	Lines        int64
	BadLines     int64
	Skipped      int64
	Matched      int64
}

// Scan streams every event selected by f to fn in file order. Scanning stops
// at the first error returned by fn, a malformed line (unless SkipBad is set),
// or an I/O error. QueryFilter.Limit is honored across files.
func Scan(f QueryFilter, fn func(Event) error) error {
	_, err := ScanWithStats(f, fn)
	return err
}

// ScanWithStats is Scan plus counters. It is used by Export and by callers
// that need to report skipped corrupt lines. A nil callback is a no-op.
func ScanWithStats(f QueryFilter, fn func(Event) error) (ScanStats, error) {
	var stats ScanStats
	if fn == nil {
		return stats, nil
	}
	files, err := collectFiles(f)
	if err != nil {
		return stats, err
	}
	discovered := len(files)
	if f.Index != nil {
		files = f.Index.filterFiles(f, files)
	}
	stats.Files = len(files)
	stats.IndexSkipped = discovered - len(files)
	for _, name := range files {
		if err := scanFile(name, &f, fn, &stats); err != nil {
			return stats, err
		}
		if f.Limit > 0 && stats.Matched >= int64(f.Limit) {
			break
		}
	}
	return stats, nil
}

func scanFile(name string, f *QueryFilter, fn func(Event) error, stats *ScanStats) error {
	fh, err := os.Open(name)
	if err != nil {
		return err
	}
	defer fh.Close()

	r := bufio.NewReaderSize(fh, 64<<10)
	prefilter := hasHeaderFilter(f)
	line := 0
	for {
		raw, complete, _, err := tkwire.ReadLine(r, tkwire.MaxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if errors.Is(err, tkwire.ErrLineTooLong) {
				stats.BadLines++
				if !f.SkipBad {
					return fmt.Errorf("%s:%d: %w (%d bytes)", name, line+1, err, tkwire.MaxLineBytes)
				}
				stats.Skipped++
				if err := tkwire.DrainLine(r); err != nil {
					return err
				}
				line++
				continue
			}
			return err
		}
		if !complete {
			// A live writer may have flushed a partial last line. Ignore it;
			// the next query sees the complete line.
			return nil
		}
		line++
		raw = tkwire.TrimLine(raw)
		if len(raw) == 0 {
			continue
		}
		stats.Lines++
		if prefilter && rejectHeaderLine(raw, f) {
			continue
		}
		w, ev, err := decodeWireHeader(raw)
		if err != nil {
			err = fmt.Errorf("%s:%d: %w", name, line, err)
			stats.BadLines++
			if f.SkipBad {
				stats.Skipped++
				continue
			}
			return err
		}
		if !f.matchHeader(ev) {
			continue
		}
		// Decode kv only after header filters pass, and only for delivered
		// matches when no kv filter needs it first.
		if len(f.KV) > 0 {
			w.attachKV(&ev)
			if !f.matchKV(ev) {
				continue
			}
		} else {
			w.attachKV(&ev)
		}
		if err := fn(ev); err != nil {
			return err
		}
		stats.Matched++
		if f.Limit > 0 && stats.Matched >= int64(f.Limit) {
			return nil
		}
	}
}
