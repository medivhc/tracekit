package tracekit

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"medivhc/tracekit/internal/tktext"
	"medivhc/tracekit/internal/tkwire"
)

// Export formats accepted by EventEncoder, Export and ExportFile. The aliases
// match "tracekit query --format".
const (
	// ExportJSONL writes one JSON event per line.
	ExportJSONL = "jsonl"
	// ExportJSONArray writes one JSON array of events.
	ExportJSONArray = "json-array"
	// ExportCSV writes EventCSVHeader columns; kv becomes compact JSON.
	ExportCSV = "csv"
)

// EventCSVHeader is the stable default CSV schema. Arbitrary kv fields cannot
// be mapped to fixed columns, so the whole kv map is exported as compact JSON
// in the last column.
var EventCSVHeader = []string{
	"ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv",
}

// ExportOptions controls batch export. The zero value writes JSONL to w with
// no compression and the filter's own Limit.
type ExportOptions struct {
	// Format is jsonl (default), json-array or csv.
	Format string
	// Gzip wraps the output in a gzip stream. Path callers usually add .gz
	// themselves; ExportFile does not rename the target.
	Gzip bool
	// Columns selects CSV columns; nil uses EventCSVHeader.
	Columns []string
	// Limit overrides QueryFilter.Limit when positive.
	Limit int
	// Overwrite permits ExportFile to replace an existing path.
	Overwrite bool
	// Context cancels a long export between events. Nil means background.
	Context context.Context
	// OnProgress, when non-nil, is called after every written event with the
	// current counters. Keep it cheap: it runs on the export hot path.
	OnProgress func(ExportStats)
}

// ExportStats reports one export pass. Bytes counts the bytes written to the
// destination (compressed bytes when Gzip is set). Skipped counts corrupt lines
// ignored because QueryFilter.SkipBad was set.
type ExportStats struct {
	Matched int64
	Written int64
	Skipped int64
	Bytes   int64
	Errors  int64
	Elapsed time.Duration
}

// EventEncoder renders events in the same bytes as "tracekit query". It is
// streaming: callers can encode one event at a time without collecting a
// result set. Close must be called for json-array to emit the closing bracket.
type EventEncoder struct {
	w       io.Writer
	format  string
	columns []string
	json    *json.Encoder
	csv     *csv.Writer
	first   bool
	closed  bool
}

// NewEventEncoder validates format/columns and writes any header or opening
// delimiter immediately.
func NewEventEncoder(w io.Writer, format string, columns []string) (*EventEncoder, error) {
	if w == nil {
		return nil, errors.New("tracekit: export: nil writer")
	}
	format, err := normalizeExportFormat(format)
	if err != nil {
		return nil, err
	}
	e := &EventEncoder{w: w, format: format, first: true}
	switch format {
	case ExportJSONL:
		e.json = json.NewEncoder(w)
	case ExportJSONArray:
		if _, err := io.WriteString(w, "["); err != nil {
			return nil, err
		}
	case ExportCSV:
		cols, err := normalizeCSVColumns(columns)
		if err != nil {
			return nil, err
		}
		e.columns = cols
		e.csv = csv.NewWriter(w)
		if err := e.csv.Write(cols); err != nil {
			return nil, err
		}
		e.csv.Flush()
		if err := e.csv.Error(); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// Encode writes one event.
func (e *EventEncoder) Encode(ev *Event) error {
	if e == nil {
		return errors.New("tracekit: export: nil encoder")
	}
	if e.closed {
		return errors.New("tracekit: export: encoder is closed")
	}
	if ev == nil {
		return errors.New("tracekit: export: nil event")
	}
	switch e.format {
	case ExportJSONL:
		return e.json.Encode(ev)
	case ExportJSONArray:
		payload, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if !e.first {
			if _, err := io.WriteString(e.w, ","); err != nil {
				return err
			}
		}
		e.first = false
		_, err = e.w.Write(payload)
		return err
	case ExportCSV:
		row := make([]string, len(e.columns))
		for i, col := range e.columns {
			row[i] = eventCSVValue(col, ev)
		}
		if err := e.csv.Write(row); err != nil {
			return err
		}
		// Flush every row so a long export can be tailed and a later error
		// is reported at the row that failed.
		e.csv.Flush()
		return e.csv.Error()
	default:
		return fmt.Errorf("tracekit: export: unsupported format %s", tktext.Quote(e.format))
	}
}

// Close flushes buffered data and terminates a JSON array. It is idempotent.
func (e *EventEncoder) Close() error {
	if e == nil || e.closed {
		return nil
	}
	e.closed = true
	switch e.format {
	case ExportJSONArray:
		_, err := io.WriteString(e.w, "]\n")
		return err
	case ExportCSV:
		e.csv.Flush()
		return e.csv.Error()
	default:
		return nil
	}
}

// Export streams matching events to w. It does not collect events, so memory
// stays bounded by the encoder and the caller's buffers.
func Export(w io.Writer, f QueryFilter, opts ExportOptions) (ExportStats, error) {
	start := time.Now()
	var stats ExportStats
	if w == nil {
		return stats, errors.New("tracekit: export: nil writer")
	}
	if opts.Limit > 0 {
		f.Limit = opts.Limit
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		stats.Elapsed = time.Since(start)
		return stats, err
	}

	cw := &countingWriter{w: w}
	out := io.Writer(cw)
	var gz *gzip.Writer
	if opts.Gzip {
		gz = gzip.NewWriter(cw)
		out = gz
	}
	enc, err := NewEventEncoder(out, opts.Format, opts.Columns)
	if err != nil {
		return stats, err
	}

	scanStats, scanErr := ScanWithStats(f, func(ev Event) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		stats.Matched++
		if err := enc.Encode(&ev); err != nil {
			stats.Errors++
			return err
		}
		stats.Written++
		if opts.OnProgress != nil {
			opts.OnProgress(stats)
		}
		return nil
	})
	if err := enc.Close(); err != nil && scanErr == nil {
		stats.Errors++
		scanErr = err
	}
	if gz != nil {
		if err := gz.Close(); err != nil && scanErr == nil {
			stats.Errors++
			scanErr = err
		}
	}
	stats.Skipped = scanStats.Skipped
	stats.Bytes = cw.n
	stats.Elapsed = time.Since(start)
	return stats, scanErr
}

// ExportFile writes to path atomically: the export runs into a temporary file
// in the same directory and is renamed only after it succeeds. Unless
// Overwrite is set, an existing path is an error. Gzip does not change the
// path, so callers that want .gz should include it themselves.
func ExportFile(path string, f QueryFilter, opts ExportOptions) (ExportStats, error) {
	var stats ExportStats
	if path == "" {
		return stats, errors.New("tracekit: export: empty path")
	}
	if !opts.Overwrite {
		if _, err := os.Stat(path); err == nil {
			return stats, fmt.Errorf("tracekit: export: %s exists (set Overwrite to replace it)", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return stats, fmt.Errorf("tracekit: export: stat %s: %w", path, err)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return stats, fmt.Errorf("tracekit: export: create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return stats, fmt.Errorf("tracekit: export: create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	stats, err = Export(tmp, f, opts)
	if closeErr := tmp.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		stats.Errors++
		return stats, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		stats.Errors++
		return stats, fmt.Errorf("tracekit: export: chmod: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if opts.Overwrite {
			// Windows cannot rename over an existing file.
			if rmErr := os.Remove(path); rmErr == nil {
				if retry := os.Rename(tmpName, path); retry == nil {
					return stats, nil
				}
			}
		}
		stats.Errors++
		return stats, fmt.Errorf("tracekit: export: publish %s: %w", path, err)
	}
	return stats, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func normalizeExportFormat(format string) (string, error) {
	switch format {
	case "", "jsonl", "ndjson", "json":
		return ExportJSONL, nil
	case "json-array", "array", "json-arr":
		return ExportJSONArray, nil
	case "csv":
		return ExportCSV, nil
	default:
		return "", fmt.Errorf(`tracekit: export: unknown format %s (want "jsonl", "json-array", or "csv")`, tktext.Quote(format))
	}
}

func normalizeCSVColumns(columns []string) ([]string, error) {
	if len(columns) == 0 {
		return append([]string(nil), EventCSVHeader...), nil
	}
	seen := make(map[string]bool, len(columns))
	for _, col := range columns {
		switch col {
		case "ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv":
		default:
			return nil, fmt.Errorf("tracekit: export: unknown CSV column %s", tktext.Quote(col))
		}
		if seen[col] {
			return nil, fmt.Errorf("tracekit: export: duplicate CSV column %s", tktext.Quote(col))
		}
		seen[col] = true
	}
	return append([]string(nil), columns...), nil
}

func eventCSVValue(col string, ev *Event) string {
	switch col {
	case "ts":
		tsNS := ev.TimeNS
		if tsNS == 0 && !ev.Time.IsZero() {
			tsNS = ev.Time.UnixNano()
		}
		return time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano)
	case "ts_ns":
		return strconv.FormatInt(ev.TimeNS, 10)
	case "level":
		return ev.Level.String()
	case "event":
		return ev.Name
	case "trace":
		return tkwire.FormatID(ev.TraceID)
	case "span":
		return tkwire.FormatID(ev.SpanID)
	case "parent":
		if ev.ParentID == 0 {
			return ""
		}
		return tkwire.FormatID(ev.ParentID)
	case "kv":
		if len(ev.KV) == 0 {
			return "{}"
		}
		payload, err := json.Marshal(ev.KV)
		if err != nil {
			return "{}"
		}
		return string(payload)
	default:
		return ""
	}
}
