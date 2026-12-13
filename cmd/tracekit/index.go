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
	var indexPath string
	var asJSON bool
	var force bool
	var check bool
	fs.StringVar(&dir, "dir", "", "segment directory")
	fs.Var(&files, "file", "segment file or directory (repeatable/comma-separated)")
	fs.StringVar(&out, "out", "", "index path (default <dir>/.tracekit-index.json)")
	fs.StringVar(&indexPath, "index", "", `cache to check, or "auto" (default <dir>/.tracekit-index.json)`)
	fs.BoolVar(&asJSON, "json", false, "print the completed index as JSON")
	fs.BoolVar(&force, "force", false, "replace an --out file that is not a tracekit index")
	fs.BoolVar(&check, "check", false, "check whether the cache is fresh instead of rebuilding")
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
	if check {
		return runIndexCheck(f, indexPath, asJSON, stdout)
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

// runIndexCheck reports whether the cache still matches the selected segments.
// It is read-only and exits non-zero when a rebuild would change an entry, so
// "tracekit index --check" works as a CI gate.
func runIndexCheck(f tracekit.QueryFilter, path string, asJSON bool, stdout io.Writer) error {
	if path == "" || path == "auto" {
		path = defaultIndexPath(f)
	}
	idx, err := tracekit.LoadSegmentIndex(path)
	if err != nil {
		return err
	}
	check, err := idx.Check(f)
	if err != nil {
		return err
	}
	if asJSON {
		payload := struct {
			Index     string                `json:"index"`
			Fresh     int                   `json:"fresh"`
			Stale     int                   `json:"stale"`
			Missing   int                   `json:"missing"`
			Untracked int                   `json:"untracked"`
			OK        bool                  `json:"ok"`
			Entries   []tracekit.IndexEntry `json:"entries"`
		}{
			Index:     path,
			Fresh:     check.Fresh,
			Stale:     check.Stale,
			Missing:   check.Missing,
			Untracked: check.Untracked,
			OK:        check.OK(),
			Entries:   check.Entries,
		}
		if err := json.NewEncoder(stdout).Encode(payload); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(stdout,
			"tracekit index check: %d fresh, %d stale, %d missing, %d untracked -> %s\n",
			check.Fresh, check.Stale, check.Missing, check.Untracked, path)
		for _, entry := range check.Entries {
			if entry.Status == tracekit.IndexFresh {
				continue
			}
			fmt.Fprintf(stdout, "  %s %s: %s\n", entry.Status, entry.Path, entry.Reason)
		}
	}
	if !check.OK() {
		return fmt.Errorf("index needs rebuild: %d stale, %d missing, %d untracked",
			check.Stale, check.Missing, check.Untracked)
	}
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
  tracekit index --dir DIR --check [--index PATH] [--json]

Flags:
  --dir DIR     read every *.ndjson segment in DIR (name order)
  --file FILE   segment file or directory; repeatable/comma-separated
  --out PATH    index path (default <dir>/.tracekit-index.json)
  --index PATH  cache to check, or "auto" (default <dir>/.tracekit-index.json)
  --check       report fresh/stale/missing/untracked entries instead of rebuilding;
                exits non-zero when a rebuild would change the cache
  --json        print the completed index, or the check result, as one JSON object
  --force       replace an --out file that is not a tracekit index

The index stores per-segment size/mtime, time bounds, event/level counts and
bad-line counts. Queries that set QueryFilter.Index (or pass --index) use it to
skip irrelevant segments, but always fall back to scanning when an entry is
missing or stale. Deleting the index never changes query results.
`)
}
