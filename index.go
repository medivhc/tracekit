package tracekit

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit/internal/tkwire"
)

// SegmentIndexVersion is the on-disk schema version of SegmentIndex. Bump it
// whenever a field changes meaning; readers reject unknown versions instead of
// silently skipping files.
const SegmentIndexVersion = 1

// SegmentIndexFilename is the default cache file written by BuildSegmentIndex
// and "tracekit index". It deliberately does not end in .ndjson, so segment
// discovery never treats it as trace data.
const SegmentIndexFilename = ".tracekit-index.json"

// SegmentInfo is the cached metadata for one NDJSON segment. Path is absolute
// and doubles as the index key; Size and ModTimeNS invalidate stale entries.
//
// Lines counts complete, decodable event lines. BadLines counts malformed or
// oversized complete lines; a partial trailing line is ignored, matching Scan.
type SegmentInfo struct {
	Path      string           `json:"path"`
	Size      int64            `json:"size"`
	ModTimeNS int64            `json:"mtime_ns"`
	Bytes     int64            `json:"bytes"`
	Lines     int64            `json:"lines"`
	BadLines  int64            `json:"bad_lines,omitempty"`
	MinTS     int64            `json:"min_ts,omitempty"`
	MaxTS     int64            `json:"max_ts,omitempty"`
	Schema    int              `json:"schema,omitempty"`
	Events    map[string]int64 `json:"events,omitempty"`
	Levels    map[string]int64 `json:"levels,omitempty"`
}

// SegmentIndex is a read-only cache of segment metadata. It is an optimization,
// never a source of truth: Scan falls back to reading a file whenever an entry
// is missing, stale, or cannot prove that the file is irrelevant.
type SegmentIndex struct {
	Version   int                    `json:"version"`
	Generated string                 `json:"generated"`
	Segments  map[string]SegmentInfo `json:"segments"`
}

// DefaultSegmentIndexPath returns the default cache path for a segment
// directory. Keeping it inside the directory makes the cache easy to move and
// keeps all query inputs together; it is ignored by *.ndjson discovery.
func DefaultSegmentIndexPath(dir string) string {
	return filepath.Join(dir, SegmentIndexFilename)
}

// BuildSegmentIndex scans the files selected by f and returns their metadata.
// Malformed and oversized lines are counted in BadLines instead of failing the
// build, so an index can be produced for a live directory. A partial trailing
// line is ignored.
func BuildSegmentIndex(f QueryFilter) (*SegmentIndex, error) {
	files, err := Files(f)
	if err != nil {
		return nil, err
	}
	idx := &SegmentIndex{
		Version:   SegmentIndexVersion,
		Generated: time.Now().UTC().Format(time.RFC3339Nano),
		Segments:  make(map[string]SegmentInfo, len(files)),
	}
	for _, name := range files {
		info, err := buildSegmentInfo(name)
		if err != nil {
			return nil, err
		}
		idx.Segments[info.Path] = info
	}
	return idx, nil
}

func buildSegmentInfo(name string) (SegmentInfo, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return SegmentInfo{}, fmt.Errorf("tracekit: index %s: %w", name, err)
	}
	abs = filepath.Clean(abs)
	st, err := os.Stat(abs)
	if err != nil {
		return SegmentInfo{}, fmt.Errorf("tracekit: index %s: %w", name, err)
	}
	info := SegmentInfo{
		Path:      abs,
		Size:      st.Size(),
		ModTimeNS: st.ModTime().UnixNano(),
		Bytes:     st.Size(),
		Events:    make(map[string]int64),
		Levels:    make(map[string]int64),
	}
	fh, err := os.Open(abs)
	if err != nil {
		return SegmentInfo{}, fmt.Errorf("tracekit: index %s: %w", name, err)
	}
	defer fh.Close()

	r := bufio.NewReaderSize(fh, 64<<10)
	first := true
	for {
		raw, complete, _, err := tkwire.ReadLine(r, tkwire.MaxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if errors.Is(err, tkwire.ErrLineTooLong) {
				info.BadLines++
				if err := drainLine(r); err != nil {
					return info, fmt.Errorf("tracekit: index %s: %w", abs, err)
				}
				continue
			}
			return info, fmt.Errorf("tracekit: index %s: %w", abs, err)
		}
		if !complete {
			break
		}
		raw = tkwire.TrimLine(raw)
		if len(raw) == 0 {
			continue
		}
		ev, err := DecodeLine(raw)
		if err != nil {
			info.BadLines++
			continue
		}
		info.Lines++
		if first || ev.TimeNS < info.MinTS {
			info.MinTS = ev.TimeNS
		}
		if first || ev.TimeNS > info.MaxTS {
			info.MaxTS = ev.TimeNS
		}
		first = false
		if ev.Version > info.Schema {
			info.Schema = ev.Version
		}
		info.Events[ev.Name]++
		info.Levels[ev.Level.String()]++
	}
	return info, nil
}

func drainLine(r *bufio.Reader) error {
	for {
		_, err := r.ReadSlice('\n')
		switch {
		case err == nil:
			return nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			return nil
		default:
			return err
		}
	}
}

// Save writes idx atomically: a temporary file in the same directory is
// renamed over path, so readers never observe a half-written index.
func (idx *SegmentIndex) Save(path string) error {
	if idx == nil {
		return errors.New("tracekit: nil segment index")
	}
	if strings.EqualFold(filepath.Ext(path), ".ndjson") {
		// A .ndjson cache would be picked up as trace data by Files and the
		// CLI. Refuse instead of corrupting later queries.
		return fmt.Errorf("tracekit: segment index path %s must not end in .ndjson", path)
	}
	if idx.Segments == nil {
		idx.Segments = make(map[string]SegmentInfo)
	}
	idx.Version = SegmentIndexVersion
	if idx.Generated == "" {
		idx.Generated = time.Now().UTC().Format(time.RFC3339Nano)
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return fmt.Errorf("tracekit: encode segment index: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("tracekit: create index dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("tracekit: create index temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("tracekit: write segment index: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("tracekit: chmod segment index: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("tracekit: close segment index: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("tracekit: publish segment index: %w", err)
	}
	return nil
}

// LoadSegmentIndex reads an index written by SegmentIndex.Save. Unknown schema
// versions are rejected so an old reader cannot silently use new semantics.
func LoadSegmentIndex(path string) (*SegmentIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tracekit: load segment index %s: %w", path, err)
	}
	var idx SegmentIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("tracekit: decode segment index %s: %w", path, err)
	}
	if idx.Version != SegmentIndexVersion {
		return nil, fmt.Errorf("tracekit: segment index %s has version %d, want %d",
			path, idx.Version, SegmentIndexVersion)
	}
	if idx.Segments == nil {
		idx.Segments = make(map[string]SegmentInfo)
	}
	return &idx, nil
}

// Allows reports whether cached metadata permits scanning name for f. It
// returns true whenever the entry is missing, stale, or cannot prove that the
// file is irrelevant. This makes an index purely an optimization: removing it
// cannot change query results.
func (idx *SegmentIndex) Allows(f QueryFilter, name string) bool {
	if idx == nil || len(idx.Segments) == 0 {
		return true
	}
	key, err := filepath.Abs(name)
	if err != nil {
		return true
	}
	info, ok := idx.Segments[filepath.Clean(key)]
	if !ok {
		return true
	}
	st, err := os.Stat(name)
	if err != nil {
		return true
	}
	if st.Size() != info.Size || st.ModTime().UnixNano() != info.ModTimeNS {
		return true
	}
	if info.BadLines > 0 && !f.SkipBad {
		// Scanning would stop on the corrupt line, so an index must not hide
		// it. This keeps indexed and unindexed error behavior identical.
		return true
	}
	if info.Lines == 0 {
		// Empty, or all bad lines with SkipBad set: there is nothing to match.
		return false
	}
	if !f.Since.IsZero() && info.MaxTS != 0 && f.Since.UnixNano() > info.MaxTS {
		return false
	}
	if !f.Until.IsZero() && info.MinTS != 0 && f.Until.UnixNano() < info.MinTS {
		return false
	}
	if f.Event != "" && !indexEventAllows(f.Event, info.Events) {
		return false
	}
	if (f.MinLevel != nil || len(f.Levels) > 0) && !indexLevelAllows(f, info.Levels) {
		return false
	}
	return true
}

func indexEventAllows(pattern string, events map[string]int64) bool {
	if len(events) == 0 {
		return true
	}
	if strings.ContainsAny(pattern, "*?[") {
		for name := range events {
			if ok, err := path.Match(pattern, name); err == nil && ok {
				return true
			}
		}
		return false
	}
	return events[pattern] > 0
}

func indexLevelAllows(f QueryFilter, levels map[string]int64) bool {
	if len(levels) == 0 {
		return true
	}
	want := func(l Level) bool {
		if f.MinLevel != nil && l < *f.MinLevel {
			return false
		}
		if len(f.Levels) > 0 {
			found := false
			for _, candidate := range f.Levels {
				if l == candidate {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	for name := range levels {
		if l, ok := ParseLevel(name); ok && want(l) {
			return true
		}
	}
	return false
}

func (idx *SegmentIndex) filterFiles(f QueryFilter, files []string) []string {
	if idx == nil || len(files) == 0 {
		return files
	}
	out := make([]string, 0, len(files))
	for _, name := range files {
		if idx.Allows(f, name) {
			out = append(out, name)
		}
	}
	return out
}

// IndexEntryStatus classifies one cache entry or discovered segment during an
// index health check.
type IndexEntryStatus string

const (
	// IndexFresh means the cached size and mtime still match the segment.
	IndexFresh IndexEntryStatus = "fresh"
	// IndexStale means the segment changed since the cache was written.
	IndexStale IndexEntryStatus = "stale"
	// IndexMissing means a cached segment no longer exists on disk.
	IndexMissing IndexEntryStatus = "missing"
	// IndexUntracked means a discovered segment has no cache entry yet.
	IndexUntracked IndexEntryStatus = "untracked"
)

// IndexEntry is one result of SegmentIndex.Check. Reason is empty for fresh
// entries and names the exact mismatch otherwise.
type IndexEntry struct {
	Path   string           `json:"path"`
	Status IndexEntryStatus `json:"status"`
	Reason string           `json:"reason,omitempty"`
}

// IndexCheck summarizes whether a cache still matches the selected segments.
// It is a diagnostic: queries remain correct with a stale, missing or partial
// index because they fall back to scanning. OK reports whether a rebuild would
// change any entry.
type IndexCheck struct {
	Fresh     int          `json:"fresh"`
	Stale     int          `json:"stale"`
	Missing   int          `json:"missing"`
	Untracked int          `json:"untracked"`
	Entries   []IndexEntry `json:"entries"`
}

// OK reports whether every selected segment is fresh and the cache has no
// leftover entries in the checked directory.
func (c IndexCheck) OK() bool {
	return c.Stale == 0 && c.Missing == 0 && c.Untracked == 0
}

// Check compares the cache against the files selected by f. It never modifies
// the index or the segments. Files outside the selected directories are not
// examined, so one cache may cover several directories safely.
func (idx *SegmentIndex) Check(f QueryFilter) (IndexCheck, error) {
	var out IndexCheck
	if f.Dir == "" && len(f.Files) == 0 {
		return out, errors.New("tracekit: index check: provide Dir or Files")
	}
	if idx == nil {
		idx = &SegmentIndex{}
	}
	files, err := Files(f)
	if err != nil {
		return out, err
	}

	scope := make(map[string]struct{})
	if f.Dir != "" {
		abs, err := filepath.Abs(f.Dir)
		if err != nil {
			return out, err
		}
		scope[filepath.Clean(abs)] = struct{}{}
	}
	for _, name := range f.Files {
		info, err := os.Stat(name)
		if err != nil {
			return out, err
		}
		dir := name
		if !info.IsDir() {
			dir = filepath.Dir(name)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return out, err
		}
		scope[filepath.Clean(abs)] = struct{}{}
	}

	seen := make(map[string]struct{}, len(files))
	for _, name := range files {
		abs, err := filepath.Abs(name)
		if err != nil {
			return out, err
		}
		abs = filepath.Clean(abs)
		seen[abs] = struct{}{}
		info, ok := idx.Segments[abs]
		if idx == nil || !ok {
			out.Untracked++
			out.Entries = append(out.Entries, IndexEntry{
				Path:   abs,
				Status: IndexUntracked,
				Reason: "no cache entry",
			})
			continue
		}
		st, err := os.Stat(abs)
		if err != nil {
			// Discovery just listed the file, so this is a race, not a
			// missing entry; treat it as stale so a rebuild is requested.
			out.Stale++
			out.Entries = append(out.Entries, IndexEntry{
				Path:   abs,
				Status: IndexStale,
				Reason: err.Error(),
			})
			continue
		}
		entry := IndexEntry{Path: abs, Status: IndexFresh}
		switch {
		case st.Size() != info.Size:
			entry.Status = IndexStale
			entry.Reason = fmt.Sprintf("size %d != cached %d", st.Size(), info.Size)
		case st.ModTime().UnixNano() != info.ModTimeNS:
			entry.Status = IndexStale
			entry.Reason = fmt.Sprintf("mtime_ns %d != cached %d",
				st.ModTime().UnixNano(), info.ModTimeNS)
		}
		if entry.Status == IndexFresh {
			out.Fresh++
		} else {
			out.Stale++
		}
		out.Entries = append(out.Entries, entry)
	}

	if idx != nil {
		for key := range idx.Segments {
			if _, ok := seen[key]; ok {
				continue
			}
			if _, ok := scope[filepath.Dir(key)]; !ok {
				continue
			}
			out.Missing++
			out.Entries = append(out.Entries, IndexEntry{
				Path:   key,
				Status: IndexMissing,
				Reason: "cached segment no longer exists",
			})
		}
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		return out.Entries[i].Path < out.Entries[j].Path
	})
	return out, nil
}
