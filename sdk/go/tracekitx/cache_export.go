package tracekitx

import (
	"fmt"
	"io"

	"medivhc/tracekit"
)

// SegmentIndex is the read-side cache of segment metadata re-exported for Go
// SDK users. It is an optimization only: a missing or stale entry falls back to
// scanning the segment, so results never depend on the cache.
type SegmentIndex = tracekit.SegmentIndex

// SegmentInfo is one cached segment entry.
type SegmentInfo = tracekit.SegmentInfo

// IndexCheck summarizes whether a cache still matches the runtime's segments.
// See SegmentIndex.Check.
type IndexCheck = tracekit.IndexCheck

// IndexEntry is one result of SegmentIndex.Check.
type IndexEntry = tracekit.IndexEntry

// IndexEntryStatus classifies one cache entry during a health check.
type IndexEntryStatus = tracekit.IndexEntryStatus

const (
	// IndexFresh means the cached size and mtime still match the segment.
	IndexFresh = tracekit.IndexFresh
	// IndexStale means the segment changed since the cache was written.
	IndexStale = tracekit.IndexStale
	// IndexMissing means a cached segment no longer exists on disk.
	IndexMissing = tracekit.IndexMissing
	// IndexUntracked means a discovered segment has no cache entry yet.
	IndexUntracked = tracekit.IndexUntracked
)

// ExportOptions mirrors the core batch-export options.
type ExportOptions = tracekit.ExportOptions

// ExportStats reports one export pass (matched, written, skipped, bytes,
// errors, elapsed) and is identical to the CLI's export counters.
type ExportStats = tracekit.ExportStats

const (
	// SegmentIndexFilename is the default cache file name inside a segment
	// directory.
	SegmentIndexFilename = tracekit.SegmentIndexFilename
	// ExportJSONL writes one JSON event per line.
	ExportJSONL = tracekit.ExportJSONL
	// ExportJSONArray writes one JSON array.
	ExportJSONArray = tracekit.ExportJSONArray
	// ExportCSV writes the stable CSV schema.
	ExportCSV = tracekit.ExportCSV
	// ExportText writes the human-readable aligned event block.
	ExportText = tracekit.ExportText
	// ExportTable writes a fixed-width table with one header row.
	ExportTable = tracekit.ExportTable
	// ExportLogfmt writes one key=value line per event.
	ExportLogfmt = tracekit.ExportLogfmt
)

// DefaultSegmentIndexPath returns the default cache path for dir.
func DefaultSegmentIndexPath(dir string) string {
	return tracekit.DefaultSegmentIndexPath(dir)
}

// LoadSegmentIndex reads a cache written by SegmentIndex.Save or
// "tracekit index".
func LoadSegmentIndex(path string) (*SegmentIndex, error) {
	idx, err := tracekit.LoadSegmentIndex(path)
	if err != nil {
		return nil, fmt.Errorf("tracekitx: load index: %w", err)
	}
	return idx, nil
}

// BuildIndex scans the runtime's segment directory (or an explicit
// Dir/Files filter) and returns metadata for the selected files. It does not
// write the cache; call SegmentIndex.Save or use "tracekit index" for that.
func (r *Runtime) BuildIndex(f tracekit.QueryFilter) (*SegmentIndex, error) {
	f = withDefaultDir(r, f)
	idx, err := tracekit.BuildSegmentIndex(f)
	if err != nil {
		return nil, fmt.Errorf("tracekitx: build index: %w", err)
	}
	return idx, nil
}

// LoadIndex reads a cache file. The returned index can be assigned to
// QueryFilter.Index for Query, Scan and Aggregate.
func (r *Runtime) LoadIndex(path string) (*SegmentIndex, error) {
	return LoadSegmentIndex(path)
}

// CheckIndex compares idx against the runtime's current segments and reports
// fresh, stale, missing and untracked entries. It never modifies the cache or
// the segments; a non-nil error means the filter or filesystem could not be
// read, not that the cache needs a rebuild. Use IndexCheck.OK for that.
func (r *Runtime) CheckIndex(idx *SegmentIndex, f tracekit.QueryFilter) (IndexCheck, error) {
	if err := checkFilterDir("check index", f); err != nil {
		return IndexCheck{}, err
	}
	f = withDefaultDir(r, f)
	check, err := idx.Check(f)
	if err != nil {
		return IndexCheck{}, fmt.Errorf("tracekitx: check index: %w", err)
	}
	return check, nil
}

// Export streams matching events to w in opts.Format (jsonl by default). An
// empty filter uses the runtime's segment directory, matching Query. Like
// Query, Export remains available after Close.
func (r *Runtime) Export(w io.Writer, f tracekit.QueryFilter, opts ExportOptions) (ExportStats, error) {
	return r.exportTo(f, func(f tracekit.QueryFilter) (ExportStats, error) {
		return tracekit.Export(w, f, opts)
	})
}

// ExportFile writes an export to path atomically. It refuses to replace an
// existing file unless opts.Overwrite is set.
func (r *Runtime) ExportFile(path string, f tracekit.QueryFilter, opts ExportOptions) (ExportStats, error) {
	return r.exportTo(f, func(f tracekit.QueryFilter) (ExportStats, error) {
		return tracekit.ExportFile(path, f, opts)
	})
}

// exportTo applies the shared readiness and filter checks used by Export and
// ExportFile so both entry points resolve Dir, reject a file-valued Dir and
// wrap core failures identically.
func (r *Runtime) exportTo(
	f tracekit.QueryFilter, run func(tracekit.QueryFilter) (ExportStats, error),
) (ExportStats, error) {
	if !r.ready() {
		return ExportStats{}, nil
	}
	f, err := r.exportFilter(f)
	if err != nil {
		return ExportStats{}, err
	}
	stats, err := run(f)
	if err != nil {
		return stats, fmt.Errorf("tracekitx: export: %w", err)
	}
	return stats, nil
}

func (r *Runtime) exportFilter(f tracekit.QueryFilter) (tracekit.QueryFilter, error) {
	if err := checkFilterDir("export", f); err != nil {
		return f, err
	}
	return withDefaultDir(r, f), nil
}
