package main

import (
	"bufio"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// outputOptions controls the optional CLI output sink shared by `query` and
// `bridge query`. The zero value keeps the historical stdout behavior.
type outputOptions struct {
	path  string
	gzip  bool
	force bool
}

func addOutputFlags(fs *flag.FlagSet, o *outputOptions) {
	fs.StringVar(&o.path, "out", "", "write output to FILE atomically instead of stdout")
	fs.BoolVar(&o.gzip, "gzip", false, "compress output with gzip (stdout or --out)")
	fs.BoolVar(&o.force, "force", false, "replace an existing --out file")
}

// csvColumnsFlag parses --columns as a comma-separated list (repeatable),
// preserving order and trimming whitespace around names. The explicit set bit
// distinguishes an omitted flag from a rejected empty value such as
// "--columns ”" so the latter cannot silently fall back to the default header.
type csvColumnsFlag struct {
	values []string
	set    bool
}

func (c *csvColumnsFlag) String() string { return strings.Join(c.values, ",") }

func (c *csvColumnsFlag) Set(v string) error {
	c.set = true
	for _, part := range strings.Split(v, ",") {
		c.values = append(c.values, strings.TrimSpace(part))
	}
	return nil
}

func addColumnsFlag(fs *flag.FlagSet, cols *csvColumnsFlag) {
	fs.Var(cols, "columns", "CSV columns, comma-separated/repeatable (requires --format csv)")
}

// validateCSVColumnArgs validates an explicit --columns list before any scan or
// database open. The canonical names and order match EventCSVHeader and the SDK
// ExportOptions.Columns contract.
func validateCSVColumnArgs(cols *csvColumnsFlag, format, agg string, raw bool) ([]string, error) {
	if cols == nil || !cols.set {
		return nil, nil
	}
	if raw {
		return nil, errors.New("--columns cannot be combined with --raw")
	}
	if strings.TrimSpace(agg) != "" {
		return nil, errors.New("--columns cannot be combined with --agg")
	}
	if format != "csv" {
		return nil, errors.New("--columns requires --format csv")
	}
	if len(cols.values) == 0 {
		return nil, errors.New("--columns: at least one column is required")
	}
	seen := make(map[string]bool, len(cols.values))
	for _, col := range cols.values {
		switch col {
		case "ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv":
		default:
			return nil, fmt.Errorf("--columns: unknown column %s (want ts|ts_ns|level|event|trace|span|parent|kv)", quoteDiag(col))
		}
		if seen[col] {
			return nil, fmt.Errorf("--columns: duplicate column %s", quoteDiag(col))
		}
		seen[col] = true
	}
	return append([]string(nil), cols.values...), nil
}

// validate rejects bad output parameters before any source or database is
// opened. It does not create or modify the target path.
func (o outputOptions) validate() error {
	path := strings.TrimSpace(o.path)
	if o.path != "" && path == "" {
		return errors.New("--out: path must not be empty")
	}
	if path == "-" {
		return errors.New(`--out: use no --out for stdout instead of "-"`)
	}
	if o.force && path == "" {
		return errors.New("--force requires --out")
	}
	if path == "" {
		return nil
	}
	if !o.force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("--out: %s exists (use --force to replace it)", quoteDiag(path))
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("--out: stat %s: %w", quoteDiag(path), err)
		}
	}
	return nil
}

// outputSink buffers one command's output. With --out it writes to a temporary
// file in the target directory and publishes it with an atomic rename only on
// Commit; Abort (and any error) removes the temporary file and leaves an
// existing target untouched. --gzip wraps the stream in a standard gzip
// member in both stdout and file modes.
type outputSink struct {
	w       *bufio.Writer
	gz      *gzip.Writer
	tmp     *os.File
	tmpName string
	path    string
	force   bool
	done    bool
}

func openOutput(stdout io.Writer, o outputOptions) (*outputSink, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}
	path := strings.TrimSpace(o.path)
	s := &outputSink{path: path, force: o.force}
	var raw io.Writer = stdout
	if path != "" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("--out: create directory: %w", err)
		}
		tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
		if err != nil {
			return nil, fmt.Errorf("--out: create temp: %w", err)
		}
		s.tmp = tmp
		s.tmpName = tmp.Name()
		raw = tmp
	}
	if o.gzip {
		s.gz = gzip.NewWriter(raw)
		raw = s.gz
	}
	s.w = bufio.NewWriterSize(raw, 64<<10)
	return s, nil
}

// Writer returns the buffered destination for the command's formatter.
func (s *outputSink) Writer() io.Writer { return s.w }

// Flush pushes buffered bytes to the underlying destination and, when gzip is
// enabled, emits a gzip sync flush so streaming commands expose progress
// before Commit closes the stream.
func (s *outputSink) Flush() error {
	if s.done {
		return nil
	}
	if err := s.w.Flush(); err != nil {
		return fmt.Errorf("--out: flush: %w", err)
	}
	if s.gz != nil {
		if err := s.gz.Flush(); err != nil {
			return fmt.Errorf("--out: gzip: %w", err)
		}
	}
	return nil
}

// Commit flushes the buffer, finishes compression, and (for --out) atomically
// publishes the temporary file. On failure the temporary file is removed.
func (s *outputSink) Commit() error {
	if s.done {
		return nil
	}
	if err := s.w.Flush(); err != nil {
		s.cleanup()
		return fmt.Errorf("--out: flush: %w", err)
	}
	if s.gz != nil {
		if err := s.gz.Close(); err != nil {
			s.cleanup()
			return fmt.Errorf("--out: gzip: %w", err)
		}
	}
	if s.tmp == nil {
		s.done = true
		return nil
	}
	if err := s.tmp.Close(); err != nil {
		s.cleanup()
		return fmt.Errorf("--out: close: %w", err)
	}
	s.tmp = nil
	if err := os.Chmod(s.tmpName, 0o644); err != nil {
		s.cleanup()
		return fmt.Errorf("--out: chmod: %w", err)
	}
	if err := os.Rename(s.tmpName, s.path); err != nil {
		if s.force {
			// Windows cannot rename over an existing file.
			if rmErr := os.Remove(s.path); rmErr == nil {
				if retry := os.Rename(s.tmpName, s.path); retry == nil {
					s.tmpName = ""
					s.done = true
					return nil
				}
			}
		}
		s.cleanup()
		return fmt.Errorf("--out: publish %s: %w", quoteDiag(s.path), err)
	}
	s.tmpName = ""
	s.done = true
	return nil
}

// Abort releases resources without publishing a temp file. It is safe to call
// after a successful Commit, and is intended for defer.
func (s *outputSink) Abort() {
	if s.done {
		return
	}
	s.cleanup()
}

func (s *outputSink) cleanup() {
	if s.tmp != nil {
		_ = s.tmp.Close()
		s.tmp = nil
	}
	if s.tmpName != "" {
		_ = os.Remove(s.tmpName)
		s.tmpName = ""
	}
	s.done = true
}
