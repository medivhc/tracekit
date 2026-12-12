package tracekit

import (
	"bufio"
	"encoding/json"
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
	return collectFiles(f.Files, f.Dir)
}

// DecodeLine parses one NDJSON event line in the format written by the
// segment sink. It is safe to call on a line that does not end in a newline.
func DecodeLine(line []byte) (Event, error) {
	var w wireEvent
	if err := json.Unmarshal(line, &w); err != nil {
		return Event{}, err
	}
	return w.toEvent(), nil
}

// MatchEvent reports whether ev satisfies f. It applies the same rules as
// Query and is exported so streaming consumers (stats/tail) can filter without
// duplicating the query semantics.
func MatchEvent(f QueryFilter, ev Event) bool {
	return f.match(ev)
}

// Scan streams every event selected by f to fn in file order. Scanning stops
// at the first error returned by fn, a malformed line (unless SkipBad is set),
// or an I/O error. QueryFilter.Limit is honored across files.
func Scan(f QueryFilter, fn func(Event) error) error {
	if fn == nil {
		return nil
	}
	files, err := collectFiles(f.Files, f.Dir)
	if err != nil {
		return err
	}
	matched := 0
	for _, name := range files {
		if err := scanFile(name, &f, fn, &matched); err != nil {
			return err
		}
		if f.Limit > 0 && matched >= f.Limit {
			break
		}
	}
	return nil
}

func scanFile(name string, f *QueryFilter, fn func(Event) error, matched *int) error {
	fh, err := os.Open(name)
	if err != nil {
		return err
	}
	defer fh.Close()

	r := bufio.NewReaderSize(fh, 64<<10)
	line := 0
	for {
		raw, complete, _, err := tkwire.ReadLine(r, tkwire.MaxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if errors.Is(err, tkwire.ErrLineTooLong) {
				if !f.SkipBad {
					return fmt.Errorf("%s:%d: %w (%d bytes)", name, line+1, err, tkwire.MaxLineBytes)
				}
				// Drain the remainder of the oversized line and carry on.
				for {
					_, e := r.ReadSlice('\n')
					if e == nil {
						break
					}
					if e == bufio.ErrBufferFull {
						continue
					}
					if e == io.EOF {
						return nil
					}
					return e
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
		ev, err := DecodeLine(raw)
		if err != nil {
			if f.SkipBad {
				continue
			}
			return fmt.Errorf("%s:%d: %w", name, line, err)
		}
		if !f.match(ev) {
			continue
		}
		if err := fn(ev); err != nil {
			return err
		}
		*matched++
		if f.Limit > 0 && *matched >= f.Limit {
			return nil
		}
	}
}
