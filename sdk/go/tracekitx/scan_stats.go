package tracekitx

import (
	"fmt"

	"medivhc/tracekit"
)

// ScanStats mirrors tracekit.ScanStats and reports what one scan pass
// examined. Files counts the segments actually scanned after an optional
// SegmentIndex skipped entries; IndexSkipped counts the skipped segments, so
// Files+IndexSkipped is the number of discovered segments. Lines counts
// complete non-empty physical lines, BadLines counts malformed or oversized
// lines, Skipped counts bad lines ignored by SkipBad, and Matched counts
// matching events delivered to the caller.
type ScanStats = tracekit.ScanStats

// QueryWithStats reads persisted segments like Query and also returns the
// ScanStats counters from that exact pass. The filter defaults to the
// runtime's directory when neither Dir nor Files is set, callbacks do not run
// twice, and the result stays available after Close.
//
// On a scan error events is nil, stats contains the counters observed so far
// and the error uses the same "tracekitx: query:" prefix as Query. A nil or
// disabled runtime returns nil events, zero counters and no error.
func (r *Runtime) QueryWithStats(f tracekit.QueryFilter) ([]Event, ScanStats, error) {
	if !r.ready() {
		return nil, ScanStats{}, nil
	}
	if err := checkFilterDir("query", f); err != nil {
		return nil, ScanStats{}, err
	}
	f = withDefaultDir(r, f)
	var events []Event
	stats, err := tracekit.ScanWithStats(f, func(ev Event) error {
		events = append(events, ev)
		return nil
	})
	if err != nil {
		return nil, stats, fmt.Errorf("tracekitx: query: %w", err)
	}
	return events, stats, nil
}

// ScanWithStats streams matching events to fn like tracekit.ScanWithStats and
// returns the counters for that pass. A nil fn is a no-op returning zero
// counters without reading the filesystem, matching the core scanner.
//
// Like QueryWithStats, an empty Dir/Files defaults to the runtime's directory
// and the method remains readable after Close. Filter, I/O and callback errors
// are wrapped with "tracekitx: scan:" and keep errors.Is/As traversal; stats
// preserves the counters observed before the error. A nil or disabled runtime
// returns zero counters and no error.
func (r *Runtime) ScanWithStats(f tracekit.QueryFilter, fn func(Event) error) (ScanStats, error) {
	if !r.ready() {
		return ScanStats{}, nil
	}
	if fn == nil {
		return ScanStats{}, nil
	}
	if err := checkFilterDir("scan", f); err != nil {
		return ScanStats{}, err
	}
	f = withDefaultDir(r, f)
	stats, err := tracekit.ScanWithStats(f, fn)
	if err != nil {
		return stats, fmt.Errorf("tracekitx: scan: %w", err)
	}
	return stats, nil
}
