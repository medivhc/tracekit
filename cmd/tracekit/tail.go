package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/platform"
	"medivhc/tracekit/internal/tkwire"
)

// defaultProjectRoot is used when --project is given without --dir/--file.
const defaultProjectRoot = "./out"

func runTail(args []string, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), platform.Signals()...)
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
	follow := true
	fs.BoolVar(&follow, "follow", true, "keep following segment files")
	fs.BoolVar(&follow, "f", true, "alias for --follow")
	interval := fs.Duration("interval", 100*time.Millisecond, "poll interval")
	var projects stringList
	fs.Var(&projects, "project", "project subdirectory under --dir (repeatable/comma-separated)")
	formatFlag := fs.String("format", "raw", "output format: raw|jsonl|csv|text|table|logfmt")
	asJSON := fs.Bool("json", false, "emit normalized JSON with project attribution (alias for --format jsonl)")
	var columns csvColumnsFlag
	addColumnsFlag(fs, &columns)
	var outOpts outputOptions
	addOutputFlags(fs, &outOpts)
	if stop, err := parseSubcommand(fs, args); err != nil {
		return err
	} else if stop {
		return nil
	}
	o.files = append(o.files, fs.Args()...)
	formatSet := false
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "format" {
			formatSet = true
		}
	})
	format, err := normalizeTailFormat(*formatFlag)
	if err != nil {
		return err
	}
	if *asJSON {
		if formatSet && format != "jsonl" {
			return fmt.Errorf("--json cannot be combined with --format %s", quoteDiag(*formatFlag))
		}
		format = "jsonl"
	}
	csvColumns, err := validateCSVColumnArgs(&columns, format, "", false)
	if err != nil {
		return err
	}
	if err := outOpts.validate(); err != nil {
		return err
	}

	projectNames, projectSet, err := parseProjects(projects)
	if err != nil {
		return err
	}
	// `tracekit tail --project platoon` works without an explicit --dir by
	// following the SDK default output root.
	if len(projectNames) > 0 && o.dir == "" && len(o.files) == 0 {
		o.dir = defaultProjectRoot
	}

	f, err := o.queryFilter()
	if err != nil {
		return err
	}
	// --last bounds only the initial snapshot. Once the snapshot has been
	// printed, follow mode must not keep an "until now" upper bound or every
	// event appended after startup would be filtered out. Explicit --since/
	// --until values still apply to followed events.
	followFilter := f
	if o.last != "" {
		followOpts := o
		followOpts.last = ""
		followFilter, err = followOpts.queryFilter()
		if err != nil {
			return err
		}
	}
	// A bounded snapshot should fail fast on a typo'd source. Follow mode is
	// deliberately lenient: a directory or segment may appear later.
	if !follow {
		if err := validateQuerySources(f); err != nil {
			return err
		}
	}
	tf, err := newTailFormatter(&f, projectSet, format, csvColumns)
	if err != nil {
		return err
	}
	if *interval <= 0 {
		return fmt.Errorf("--interval must be positive")
	}
	if *n < 0 {
		return fmt.Errorf("--n must be >= 0")
	}

	sink, err := openOutput(stdout, outOpts)
	if err != nil {
		return err
	}
	defer sink.Abort()
	out := bufio.NewWriterSize(sink.Writer(), 64<<10)
	flushTail := func() error {
		if err := out.Flush(); err != nil {
			return err
		}
		return sink.Flush()
	}
	if format == "table" {
		if err := writeEventTableHeader(out); err != nil {
			return err
		}
	}
	if len(tf.header) > 0 {
		if _, err := out.Write(tf.header); err != nil {
			return err
		}
	}

	states := make(map[string]tailFileState)
	if *n > 0 {
		ring := newLineRing(*n)
		files, err := tailFiles(f, projectNames)
		if err != nil {
			return err
		}
		for _, name := range files {
			info, err := os.Stat(name)
			if err != nil {
				return err
			}
			end, skipped, err := readChunk(name, 0, info.Size(), func(line []byte) {
				formatted, ok, err := tf.format(name, line)
				if err != nil {
					fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
					return
				}
				if ok {
					ring.add(formatted)
				}
			})
			if skipped > 0 {
				fmt.Fprintf(stderr, "tracekit tail: %s: skipped %d oversized line(s)\n", name, skipped)
			}
			if err != nil {
				return err
			}
			sig, _ := readTailFingerprint(name, end)
			states[name] = tailFileState{info: info, off: end, tail: sig}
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
		files, err := tailFiles(f, projectNames)
		if err != nil {
			return err
		}
		for _, name := range files {
			info, err := os.Stat(name)
			if err != nil {
				return err
			}
			sig, _ := readTailFingerprint(name, info.Size())
			states[name] = tailFileState{info: info, off: info.Size(), tail: sig}
		}
	}
	if err := flushTail(); err != nil {
		return err
	}
	if !follow {
		return sink.Commit()
	}
	if o.last != "" {
		tf.filter = &followFilter
	}

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if err := flushTail(); err != nil {
				return err
			}
			return sink.Commit()
		case <-ticker.C:
			files, err := tailFiles(f, projectNames)
			if err != nil {
				fmt.Fprintf(stderr, "tracekit tail: %v\n", err)
				continue
			}
			for _, name := range files {
				info, err := os.Stat(name)
				if err != nil {
					continue
				}
				st, seen := states[name]
				off := int64(0)
				tail := []byte(nil)
				if seen {
					off = st.off
					tail = st.tail
					// A rename+recreate keeps the same path but changes the file
					// identity. Restart at 0 even when the replacement is larger
					// than or the same size as the old offset, which a size-only
					// check would miss.
					if !os.SameFile(st.info, info) {
						fmt.Fprintf(stderr, "tracekit tail: %s rotated, restarting at 0\n", name)
						off = 0
						tail = nil
					} else if info.Size() < off {
						fmt.Fprintf(stderr, "tracekit tail: %s truncated, restarting at 0\n", name)
						off = 0
						tail = nil
					} else if off > 0 && len(tail) > 0 && (info.Size() > off || !info.ModTime().Equal(st.info.ModTime())) {
						// copytruncate rewrites the same inode and may regrow past
						// the old offset before the next poll; size/inode checks
						// cannot see that, so verify the bytes before off.
						sig, sigErr := readTailFingerprint(name, off)
						if sigErr == nil && !bytes.Equal(sig, tail) {
							fmt.Fprintf(stderr, "tracekit tail: %s rewritten in place, restarting at 0\n", name)
							off = 0
							tail = nil
						}
					}
				}
				st = tailFileState{info: info, off: off, tail: tail}
				if info.Size() == off {
					states[name] = st
					continue
				}
				var writeErr error
				end, skipped, err := readChunk(name, off, info.Size(), func(line []byte) {
					formatted, ok, err := tf.format(name, line)
					if err != nil {
						fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
						return
					}
					if !ok {
						return
					}
					if _, err := out.Write(formatted); err != nil && writeErr == nil {
						writeErr = err
					}
					if err := out.WriteByte('\n'); err != nil && writeErr == nil {
						writeErr = err
					}
				})
				if writeErr != nil {
					return writeErr
				}
				if end > off {
					st.off = end
					st.tail, _ = readTailFingerprint(name, end)
				}
				states[name] = st
				if skipped > 0 {
					fmt.Fprintf(stderr, "tracekit tail: %s: skipped %d oversized line(s)\n", name, skipped)
				}
				if err != nil {
					fmt.Fprintf(stderr, "tracekit tail: %s: %v\n", name, err)
					continue
				}
			}
			if err := flushTail(); err != nil {
				return err
			}
		}
	}
}

// tailFileState remembers the last offset, file identity, and a short
// fingerprint of the bytes immediately before off for one segment path.
// os.SameFile detects rename/recreate rotation even when the new file is larger
// than or equal to the previous offset; the fingerprint catches in-place
// copytruncate+regrow where the inode stays the same and the new size passes
// the old offset.
type tailFileState struct {
	info os.FileInfo
	off  int64
	tail []byte
}

const tailFingerprintBytes = 64

// readTailFingerprint returns up to tailFingerprintBytes bytes ending at end.
// The caller compares the slice with the previously stored fingerprint to
// detect an in-place rewrite that grew past the old offset.
func readTailFingerprint(name string, end int64) ([]byte, error) {
	if end <= 0 {
		return nil, nil
	}
	start := end - tailFingerprintBytes
	if start < 0 {
		start = 0
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, end-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if int64(n) != end-start {
		return nil, io.ErrUnexpectedEOF
	}
	return buf, nil
}

// readChunk reads [offset, size) and calls fn for every complete line. A
// trailing partial line (no newline yet) is left for the next call by
// returning the offset immediately after the last complete line. Oversized
// lines are skipped (counted in the returned int) and newOffset advances past
// them so a bad line cannot stall the follower.
func readChunk(name string, offset, size int64, fn func(line []byte)) (int64, int, error) {
	if size <= offset {
		return offset, 0, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return offset, 0, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, 0, err
	}
	r := bufio.NewReaderSize(io.LimitReader(f, size-offset), 64<<10)
	consumed := int64(0)
	skipped := 0
	for {
		line, complete, n, err := tkwire.ReadLine(r, tkwire.MaxLineBytes)
		if err != nil {
			consumed += int64(n)
			if errors.Is(err, io.EOF) {
				return offset + consumed, skipped, nil
			}
			if errors.Is(err, tkwire.ErrLineTooLong) {
				// Drain the rest of the oversized line, bounded by size.
				for {
					frag, e := r.ReadSlice('\n')
					consumed += int64(len(frag))
					if e == nil {
						break
					}
					if e == bufio.ErrBufferFull {
						continue
					}
					if e == io.EOF {
						break
					}
					return offset + consumed, skipped, e
				}
				skipped++
				continue
			}
			return offset + consumed, skipped, err
		}
		if !complete {
			// Partial final line: leave it unconsumed so the next tick sees
			// the completed line.
			return offset + consumed, skipped, nil
		}
		consumed += int64(n)
		line = tkwire.TrimLine(line)
		if len(line) > 0 {
			fn(line)
		}
	}
}

// normalizeTailFormat validates the streaming output format. raw preserves
// the original NDJSON line; the remaining formats re-encode or present each
// matched event, matching "tracekit query --format". csv is streamable because
// its header is written once and each event is one row; json-array is still
// rejected because a continuous stream has no closing bracket boundary.
func normalizeTailFormat(raw string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(raw))
	switch format {
	case "", "raw":
		return "raw", nil
	case "jsonl", "ndjson", "json":
		return "jsonl", nil
	case "csv", "text", "table", "logfmt":
		return format, nil
	default:
		return "", fmt.Errorf(`--format: unknown %s (want "raw", "jsonl", "csv", "text", "table", or "logfmt")`, quoteDiag(raw))
	}
}

// tailFormatter decodes each line once and returns the bytes to print.
type tailFormatter struct {
	filter       *tracekit.QueryFilter
	projects     map[string]struct{}
	outputFormat string
	header       []byte
	csvEnc       *tracekit.EventEncoder
	csvBuf       bytes.Buffer
}

func newTailFormatter(filter *tracekit.QueryFilter, projects map[string]struct{}, format string, columns []string) (*tailFormatter, error) {
	t := &tailFormatter{filter: filter, projects: projects, outputFormat: format}
	if format == "csv" {
		// Reuse the SDK CSV encoder so tail rows and headers stay
		// byte-identical to query and the Go/Python export APIs.
		enc, err := tracekit.NewEventEncoder(&t.csvBuf, "csv", columns)
		if err != nil {
			return nil, err
		}
		t.csvEnc = enc
		t.header = append([]byte(nil), t.csvBuf.Bytes()...)
		t.csvBuf.Reset()
	}
	return t, nil
}

func (t *tailFormatter) format(name string, line []byte) ([]byte, bool, error) {
	ev, err := tracekit.DecodeLine(line)
	if err != nil {
		return nil, false, err
	}
	if !tracekit.MatchEvent(*t.filter, ev) {
		return nil, false, nil
	}
	project := ""
	if len(t.projects) > 0 {
		project = projectOfFile(name)
		if _, ok := t.projects[project]; !ok {
			return nil, false, nil
		}
	}
	switch t.outputFormat {
	case "raw":
		return line, true, nil
	case "jsonl":
		out, err := annotateEvent(ev, project)
		if err != nil {
			return nil, false, err
		}
		return out, true, nil
	case "csv":
		t.csvBuf.Reset()
		if err := t.csvEnc.Encode(&ev); err != nil {
			return nil, false, err
		}
		out := bytes.TrimSuffix(t.csvBuf.Bytes(), []byte("\n"))
		return append([]byte(nil), out...), true, nil
	case "text":
		return tailRender(func(w io.Writer) error { return writeEventText(w, &ev) })
	case "table":
		return tailRender(func(w io.Writer) error { return writeEventTable(w, &ev) })
	case "logfmt":
		return tailRender(func(w io.Writer) error { return writeEventLogfmt(w, &ev) })
	default:
		return nil, false, fmt.Errorf("tail: unsupported format %s", quoteDiag(t.outputFormat))
	}
}

// tailRender runs a query formatter and trims its trailing newline; callers
// append exactly one newline per record.
func tailRender(render func(io.Writer) error) ([]byte, bool, error) {
	var buf bytes.Buffer
	if err := render(&buf); err != nil {
		return nil, false, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), true, nil
}

// annotateEvent renders ev as its canonical NDJSON shape and injects the
// project at the top level when known.
func annotateEvent(ev tracekit.Event, project string) ([]byte, error) {
	b, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	if project == "" {
		return b, nil
	}
	key, err := json.Marshal("project")
	if err != nil {
		return nil, err
	}
	value, err := json.Marshal(project)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(b)+len(key)+len(value)+3)
	out = append(out, '{')
	out = append(out, key...)
	out = append(out, ':')
	out = append(out, value...)
	if len(b) > 2 {
		out = append(out, ',')
	}
	out = append(out, b[1:]...)
	return out, nil
}

var projectNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// parseProjects validates project names and returns them both as an ordered
// slice (for discovery) and a set (for filtering).
func parseProjects(names []string) ([]string, map[string]struct{}, error) {
	out := make([]string, 0, len(names))
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		if !projectNameRE.MatchString(name) {
			return nil, nil, fmt.Errorf("invalid --project %s (want a single directory name)", quoteDiag(name))
		}
		if _, dup := set[name]; dup {
			continue
		}
		set[name] = struct{}{}
		out = append(out, name)
	}
	return out, set, nil
}

// projectOfFile derives the project from the immediate parent directory.
func projectOfFile(name string) string {
	return filepath.Base(filepath.Dir(name))
}

// tailFiles is like tracekit.Files but tolerates sources that do not exist yet,
// which is the normal case when tail starts before the service. With --project,
// only <dir>/<project>/*.ndjson is discovered on every tick, so new projects
// and new segments are picked up while following.
func tailFiles(f tracekit.QueryFilter, projects []string) ([]string, error) {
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
		if len(projects) == 0 {
			if err := addDir(f.Dir); err != nil {
				return nil, err
			}
		} else {
			for _, p := range projects {
				if err := addDir(filepath.Join(f.Dir, p)); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(projects) > 0 {
		set := make(map[string]struct{}, len(projects))
		for _, p := range projects {
			set[p] = struct{}{}
		}
		filtered := out[:0]
		for _, name := range out {
			if _, ok := set[projectOfFile(name)]; ok {
				filtered = append(filtered, name)
			}
		}
		out = filtered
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
