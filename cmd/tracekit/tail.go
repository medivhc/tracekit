package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"medivhc/tracekit"
)

func runTail(args []string, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runTailContext(ctx, args, stdout, stderr)
}

func runTailContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tail", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o filterOptions
	addSourceFlags(fs, &o)
	addFilterFlags(fs, &o)
	n := fs.Int("n", 10, "initial matching lines to print (0 = none)")
	follow := fs.Bool("follow", true, "keep following segment files")
	interval := fs.Duration("interval", 100*time.Millisecond, "poll interval")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.files = append(o.files, fs.Args()...)

	f, err := o.queryFilter()
	if err != nil {
		return err
	}
	if *interval <= 0 {
		return fmt.Errorf("--interval must be positive")
	}
	if *n < 0 {
		return fmt.Errorf("--n must be >= 0")
	}

	out := bufio.NewWriterSize(stdout, 64<<10)
	defer out.Flush()

	offsets := make(map[string]int64)
	if *n > 0 {
		ring := newLineRing(*n)
		files, err := tailFiles(f)
		if err != nil {
			return err
		}
		for _, name := range files {
			info, err := os.Stat(name)
			if err != nil {
				return err
			}
			end, err := readChunk(name, 0, info.Size(), func(line []byte) {
				ok, err := lineMatches(&f, line)
				if err != nil {
					fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
					return
				}
				if ok {
					ring.add(line)
				}
			})
			if err != nil {
				return err
			}
			offsets[name] = end
		}
		for _, line := range ring.lines() {
			if _, err := out.Write(line); err != nil {
				return err
			}
			if err := out.WriteByte('\n'); err != nil {
				return err
			}
		}
	} else {
		files, err := tailFiles(f)
		if err != nil {
			return err
		}
		for _, name := range files {
			info, err := os.Stat(name)
			if err != nil {
				return err
			}
			offsets[name] = info.Size()
		}
	}
	if err := out.Flush(); err != nil {
		return err
	}
	if !*follow {
		return nil
	}

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			files, err := tailFiles(f)
			if err != nil {
				fmt.Fprintf(stderr, "tracekit tail: %v\n", err)
				continue
			}
			for _, name := range files {
				info, err := os.Stat(name)
				if err != nil {
					continue
				}
				off, seen := offsets[name]
				if !seen {
					off = 0
				}
				if info.Size() < off {
					fmt.Fprintf(stderr, "tracekit tail: %s truncated, restarting at 0\n", name)
					off = 0
				}
				if info.Size() == off {
					continue
				}
				end, err := readChunk(name, off, info.Size(), func(line []byte) {
					ok, err := lineMatches(&f, line)
					if err != nil {
						fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
						return
					}
					if !ok {
						return
					}
					out.Write(line)
					out.WriteByte('\n')
				})
				if err != nil {
					fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
					continue
				}
				offsets[name] = end
			}
			if err := out.Flush(); err != nil {
				return err
			}
		}
	}
}

// readChunk reads [offset, size) and calls fn for every complete line. A
// trailing partial line (no newline yet) is left for the next call by
// returning the offset immediately after the last newline.
func readChunk(name string, offset, size int64, fn func(line []byte)) (int64, error) {
	if size <= offset {
		return offset, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return offset, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	data, err := io.ReadAll(io.LimitReader(f, size-offset))
	if err != nil {
		return offset, err
	}
	last := bytes.LastIndexByte(data, '\n')
	if last < 0 {
		return offset, nil
	}
	complete := data[:last+1]
	for len(complete) > 0 {
		i := bytes.IndexByte(complete, '\n')
		line := complete[:i]
		complete = complete[i+1:]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) > 0 {
			fn(line)
		}
	}
	return offset + int64(last+1), nil
}

func lineMatches(f *tracekit.QueryFilter, line []byte) (bool, error) {
	ev, err := tracekit.DecodeLine(line)
	if err != nil {
		return false, err
	}
	return tracekit.MatchEvent(*f, ev), nil
}

// tailFiles is like tracekit.Files but tolerates sources that do not exist yet,
// which is the normal case when tail starts before the service.
func tailFiles(f tracekit.QueryFilter) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
	add := func(name string) {
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	addDir := func(dir string) error {
		matches, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
		if err != nil {
			return err
		}
		for _, m := range matches {
			add(m)
		}
		return nil
	}
	for _, name := range f.Files {
		info, err := os.Stat(name)
		if err != nil {
			continue
		}
		if info.IsDir() {
			if err := addDir(name); err != nil {
				return nil, err
			}
			continue
		}
		add(name)
	}
	if f.Dir != "" {
		if err := addDir(f.Dir); err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

type lineRing struct {
	buf  [][]byte
	next int
	full bool
}

func newLineRing(n int) *lineRing {
	return &lineRing{buf: make([][]byte, n)}
}

func (r *lineRing) add(line []byte) {
	cp := append([]byte(nil), line...)
	r.buf[r.next] = cp
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
}

func (r *lineRing) lines() [][]byte {
	if !r.full {
		return r.buf[:r.next]
	}
	out := make([][]byte, 0, len(r.buf))
	out = append(out, r.buf[r.next:]...)
	out = append(out, r.buf[:r.next]...)
	return out
}
