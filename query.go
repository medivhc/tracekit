package tracekit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"medivhc/tracekit/internal/tktext"
	"medivhc/tracekit/internal/tkwire"
)

// KVFilter matches a decoded kv pair by its string representation.
//
// Op is one of "", "=", "!=", "~", "!~", ">", ">=", "<", "<=", "exists" or
// "!exists"; the empty string behaves like "=". "~" is a substring match.
// Ordering operators parse both sides as numbers or Go durations; a
// non-numeric field never matches them.
//
// Missing keys satisfy "!=", "!~" and "!exists"; every other operator requires
// the key to be present.
type KVFilter struct {
	Key   string
	Value string
	Op    string
}

// QueryFilter selects events from NDJSON segment files. All fields are
// optional; an empty filter returns every event in the selected files.
type QueryFilter struct {
	// Files lists explicit segment files (or directories) to read.
	Files []string
	// Dir reads every *.ndjson segment in Dir, in name order.
	Dir string

	Trace  *uint64
	Span   *uint64
	Parent *uint64

	// Event is an exact name or a path.Match pattern (for example
	// "span.*" or "*drop*").
	Event string
	KV    []KVFilter

	Since time.Time
	Until time.Time

	// MinLevel is an inclusive lower bound. Levels, when non-empty, is an
	// exact set: only those severities match. Both may be combined.
	MinLevel *Level
	Levels   []Level
	Limit    int

	// SkipBad ignores malformed lines instead of failing the whole query. It
	// is useful for live segments where a writer crashed mid-line.
	SkipBad bool

	// RequireDir makes Files, Scan and Query fail when Dir is non-empty and
	// does not exist. The zero value keeps the historical behavior: a missing
	// Dir selects no files and returns an empty result. Explicit Files
	// entries are always required to exist, and a Dir that points at a file
	// is always an error.
	RequireDir bool

	// Index optionally supplies cached segment metadata so Scan can skip files
	// that cannot match. It is purely an optimization: missing, stale, or
	// incomplete entries fall back to reading the file. See SegmentIndex.
	Index *SegmentIndex
}

// Query reads NDJSON segments and returns matching events in file order.
func Query(f QueryFilter) ([]Event, error) {
	var out []Event
	err := Scan(f, func(ev Event) error {
		out = append(out, ev)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Query reads the tracer's own segment directory by default.
func (t *Tracer) Query(f QueryFilter) ([]Event, error) {
	if t != nil && f.Dir == "" && len(f.Files) == 0 {
		f.Dir = t.dir
	}
	return Query(f)
}

func collectFiles(f QueryFilter) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
	add := func(name string) {
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	addGlob := func(pattern string) error {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return err
		}
		sort.Strings(matches)
		for _, m := range matches {
			add(m)
		}
		return nil
	}
	for _, name := range f.Files {
		info, err := os.Stat(name)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			if err := addGlob(filepath.Join(name, "*.ndjson")); err != nil {
				return nil, err
			}
			continue
		}
		add(name)
	}
	if f.Dir != "" {
		info, err := os.Stat(f.Dir)
		switch {
		case err != nil:
			// A missing Dir used to mean "no segments yet"; RequireDir opts
			// into failing fast, while other I/O errors always surface.
			if f.RequireDir || !os.IsNotExist(err) {
				return nil, fmt.Errorf("tracekit: query: dir %q: %w", f.Dir, err)
			}
		case !info.IsDir():
			return nil, fmt.Errorf("tracekit: query: dir %q is a file; use Files for a single segment", f.Dir)
		default:
			if err := addGlob(filepath.Join(f.Dir, "*.ndjson")); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

type wireEvent struct {
	Version   int             `json:"v"`
	TS        string          `json:"ts"`
	TSNS      int64           `json:"ts_ns"`
	Level     string          `json:"level"`
	Trace     string          `json:"trace"`
	Span      string          `json:"span"`
	Parent    string          `json:"parent"`
	Event     string          `json:"event"`
	KV        json.RawMessage `json:"kv"`
	TruncKV   bool            `json:"trunc_kv"`
	TruncName bool            `json:"trunc_name"`
}

// headerEvent converts the top-level wire fields into an Event without
// decoding the kv object. Scan uses it to reject non-matching events before
// paying for the kv map; attachKV fills kv in only when the caller needs it.
func (w *wireEvent) headerEvent() Event {
	tsNS := w.TSNS
	if tsNS == 0 && w.TS != "" {
		if t, err := time.Parse(time.RFC3339Nano, w.TS); err == nil {
			tsNS = t.UnixNano()
		}
	}
	lvl, ok := ParseLevel(w.Level)
	if !ok {
		lvl = LevelInfo
	}
	return Event{
		Version:   w.Version,
		Time:      time.Unix(0, tsNS),
		TimeNS:    tsNS,
		Level:     lvl,
		TraceID:   mustParseWireID(w.Trace),
		SpanID:    mustParseWireID(w.Span),
		ParentID:  mustParseWireID(w.Parent),
		Name:      w.Event,
		Truncated: w.TruncKV || w.TruncName,
	}
}

// attachKV decodes the raw kv object into ev.KV. Invalid non-object kv values
// are ignored, matching the historical DecodeLine behavior.
func (w *wireEvent) attachKV(ev *Event) {
	if len(w.KV) == 0 {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(w.KV))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err == nil {
		ev.KV = m
	}
}

func (w *wireEvent) toEvent() Event {
	ev := w.headerEvent()
	w.attachKV(&ev)
	return ev
}

// decodeWireHeader unmarshals the full JSON document (so malformed syntax
// still fails exactly as before) but leaves kv as raw bytes until attachKV is
// requested.
func decodeWireHeader(line []byte) (wireEvent, Event, error) {
	var w wireEvent
	if err := json.Unmarshal(line, &w); err != nil {
		return wireEvent{}, Event{}, err
	}
	return w, w.headerEvent(), nil
}

func mustParseWireID(s string) uint64 {
	id, _ := ParseID(s)
	return id
}

// ParseID parses a decimal or 0x-prefixed hexadecimal id. On failure the
// error quotes the input up to 120 bytes, appending "..." when clipped.
func ParseID(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	base := 10
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
		base = 16
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		// strconv includes the whole input in its NumError; rebuild the
		// message around its sentinel so a long id cannot bypass the
		// quoteDiagnostic budget. errors.Is(err, strconv.ErrSyntax/ErrRange)
		// keeps working on the returned error.
		reason := error(strconv.ErrSyntax)
		if errors.Is(err, strconv.ErrRange) {
			reason = strconv.ErrRange
		}
		return 0, fmt.Errorf("tracekit: parse id %s: want decimal or 0x-prefixed hex: %w", tktext.Quote(s), reason)
	}
	return v, nil
}

// ParseTime accepts RFC3339/RFC3339Nano, a date (2006-01-02), a Unix second
// timestamp or a Unix nanosecond timestamp. Invalid input is quoted up to
// 120 bytes so a very long argument cannot dominate the error message.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		if v > 1e15 {
			return time.Unix(0, v), nil
		}
		return time.Unix(v, 0), nil
	}
	return time.Time{}, fmt.Errorf("tracekit: parse time %s: want RFC3339, 2006-01-02, Unix seconds or Unix nanoseconds", tktext.Quote(s))
}

// matchHeader applies filters that only need top-level event fields. Scan
// calls it before decoding kv so non-matching events skip the map entirely.
func (f *QueryFilter) matchHeader(ev Event) bool {
	if !f.Since.IsZero() && ev.TimeNS < f.Since.UnixNano() {
		return false
	}
	if !f.Until.IsZero() && ev.TimeNS > f.Until.UnixNano() {
		return false
	}
	if f.MinLevel != nil && ev.Level < *f.MinLevel {
		return false
	}
	if len(f.Levels) > 0 && !levelInSet(f.Levels, ev.Level) {
		return false
	}
	if f.Trace != nil && ev.TraceID != *f.Trace {
		return false
	}
	if f.Span != nil && ev.SpanID != *f.Span {
		return false
	}
	if f.Parent != nil && ev.ParentID != *f.Parent {
		return false
	}
	if f.Event != "" && !matchEvent(f.Event, ev.Name) {
		return false
	}
	return true
}

func (f *QueryFilter) matchKV(ev Event) bool {
	for _, kv := range f.KV {
		if !matchKV(ev.KV, kv) {
			return false
		}
	}
	return true
}

func (f *QueryFilter) match(ev Event) bool {
	return f.matchHeader(ev) && f.matchKV(ev)
}

// levelInSet reports whether want contains lvl. QueryFilter.Levels is capped
// at six severities, so a linear scan is cheaper than a map allocation.
func levelInSet(want []Level, lvl Level) bool {
	for _, candidate := range want {
		if candidate == lvl {
			return true
		}
	}
	return false
}

func matchKV(kv map[string]any, f KVFilter) bool {
	v, ok := kv[f.Key]
	switch f.Op {
	case "exists":
		return ok
	case "!exists":
		return !ok
	case "!=":
		return !ok || valueString(v) != f.Value
	case "~":
		return ok && strings.Contains(valueString(v), f.Value)
	case "!~":
		return !ok || !strings.Contains(valueString(v), f.Value)
	case ">", ">=", "<", "<=":
		return ok && compareKV(valueString(v), f.Value, f.Op)
	default: // "", "="
		return ok && valueString(v) == f.Value
	}
}

func compareKV(got, want, op string) bool {
	g, ok := parseKVNumber(got)
	if !ok {
		return false
	}
	w, ok := parseKVNumber(want)
	if !ok {
		return false
	}
	return compareFloat(g, w, op)
}

// parseKVNumber accepts plain numbers and Go durations. Durations are encoded
// as integer nanoseconds by the event encoder, so "5ms" is comparable with a
// Duration field stored as 5000000.
func parseKVNumber(s string) (float64, bool) {
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v, true
	}
	if d, err := time.ParseDuration(s); err == nil {
		return float64(d), true
	}
	return 0, false
}

func compareFloat(a, b float64, op string) bool {
	switch op {
	case ">":
		return a > b
	case ">=":
		return a >= b
	case "<":
		return a < b
	case "<=":
		return a <= b
	}
	return false
}

func matchEvent(pattern, name string) bool {
	if strings.ContainsAny(pattern, "*?[") {
		ok, err := path.Match(pattern, name)
		return err == nil && ok
	}
	return pattern == name
}

func valueString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

// MarshalJSON renders Event in the same shape as an NDJSON segment line.
func (e Event) MarshalJSON() ([]byte, error) {
	type wire struct {
		Version int            `json:"v"`
		TS      string         `json:"ts"`
		TSNS    int64          `json:"ts_ns"`
		Level   string         `json:"level"`
		Trace   string         `json:"trace"`
		Span    string         `json:"span"`
		Parent  string         `json:"parent"`
		Event   string         `json:"event"`
		KV      map[string]any `json:"kv,omitempty"`
		Trunc   bool           `json:"trunc,omitempty"`
	}
	tsNS := e.TimeNS
	if tsNS == 0 && !e.Time.IsZero() {
		tsNS = e.Time.UnixNano()
	}
	return json.Marshal(wire{
		Version: e.Version,
		TS:      time.Unix(0, tsNS).UTC().Format(time.RFC3339Nano),
		TSNS:    tsNS,
		Level:   e.Level.String(),
		Trace:   tkwire.FormatID(e.TraceID),
		Span:    tkwire.FormatID(e.SpanID),
		Parent:  tkwire.FormatID(e.ParentID),
		Event:   e.Name,
		KV:      e.KV,
		Trunc:   e.Truncated,
	})
}
