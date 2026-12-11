package tracekit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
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
// at the first error returned by fn, a malformed line, or an I/O error.
func Scan(f QueryFilter, fn func(Event) error) error {
	if fn == nil {
		return nil
	}
	files, err := collectFiles(f.Files, f.Dir)
	if err != nil {
		return err
	}
	for _, name := range files {
		if err := scanFile(name, &f, fn); err != nil {
			return err
		}
	}
	return nil
}

func scanFile(name string, f *QueryFilter, fn func(Event) error) error {
	fh, err := os.Open(name)
	if err != nil {
		return err
	}
	defer fh.Close()

	scanner := bufio.NewScanner(fh)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		raw := scanner.Bytes()
		if len(raw) == 0 {
			continue
		}
		ev, err := DecodeLine(raw)
		if err != nil {
			return fmt.Errorf("%s:%d: %w", name, line, err)
		}
		if !f.match(ev) {
			continue
		}
		if err := fn(ev); err != nil {
			return err
		}
	}
	return scanner.Err()
}
