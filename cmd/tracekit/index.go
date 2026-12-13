package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"medivhc/tracekit"
)

// runIndex builds the read-side segment cache. The index is optional: queries
// produce identical results without it and fall back to scanning whenever an
// entry is missing or stale.
func runIndex(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	var dir string
	var files stringList
	var out string
	var asJSON bool
	var force bool
	fs.StringVar(&dir, "dir", "", "segment directory")
	fs.Var(&files, "file", "segment file or directory (repeatable/comma-separated)")
	fs.StringVar(&out, "out", "", "index path (default <dir>/.tracekit-index.json)")
	fs.BoolVar(&asJSON, "json", false, "print the completed index as JSON")
	fs.BoolVar(&force, "force", false, "replace an --out file that is not a tracekit index")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeIndexHelp(stdout)
			return nil
		}
		return err
	}
	files = append(files, fs.Args()...)
	f := tracekit.QueryFilter{Dir: dir, Files: files}
	if f.Dir == "" && len(f.Files) == 0 {
		return errors.New("provide --dir DIR or --file FILE")
	}
	if err := validateQuerySources(f); err != nil {
		return err
	}
	idx, err := tracekit.BuildSegmentIndex(f)
	if err != nil {
		return err
	}
	if out == "" {
		out = defaultIndexPath(f)
	}
	if !force {
		// Refreshing an existing tracekit index is expected; overwriting an
		// unrelated file at --out requires --force.
		if _, err := os.Stat(out); err == nil {
			if _, loadErr := tracekit.LoadSegmentIndex(out); loadErr != nil {
				return fmt.Errorf("%s exists and is not a tracekit index (use --force to replace it)", out)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := idx.Save(out); err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		return enc.Encode(idx)
	}
	var bad, matched int64
	for _, info := range idx.Segments {
		bad += info.BadLines
		matched += info.Lines
	}
	fmt.Fprintf(stdout, "tracekit index: %d segment(s), %d event(s), %d bad line(s) -> %s\n",
		len(idx.Segments), matched, bad, out)
	return nil
}

func defaultIndexPath(f tracekit.QueryFilter) string {
	if f.Dir != "" {
		return tracekit.DefaultSegmentIndexPath(f.Dir)
	}
	first := f.Files[0]
	if info, err := os.Stat(first); err == nil && info.IsDir() {
		return tracekit.DefaultSegmentIndexPath(first)
	}
	return tracekit.DefaultSegmentIndexPath(filepath.Dir(first))
}

func writeIndexHelp(w io.Writer) {
	fmt.Fprint(w, `tracekit index - build the optional segment metadata cache

Usage:
  tracekit index --dir DIR [--out PATH] [--json] [--force]
  tracekit index --file SEGMENT [--out PATH] [--json] [--force]

Flags:
  --dir DIR     read every *.ndjson segment in DIR (name order)
  --file FILE   segment file or directory; repeatable/comma-separated
  --out PATH    index path (default <dir>/.tracekit-index.json)
  --json        print the completed index as one JSON object
  --force       replace an --out file that is not a tracekit index

The index stores per-segment size/mtime, time bounds, event/level counts and
bad-line counts. Queries that set QueryFilter.Index (or pass --index) use it to
skip irrelevant segments, but always fall back to scanning when an entry is
missing or stale. Deleting the index never changes query results.
`)
}
