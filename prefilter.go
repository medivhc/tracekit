package tracekit

import (
	"encoding/json"
)

// hasHeaderFilter reports whether f constrains any field that lives outside
// kv. When none are set every valid line reaches matchHeader, so the scan
// cannot reject a line early.
func hasHeaderFilter(f *QueryFilter) bool {
	return !f.Since.IsZero() || !f.Until.IsZero() || f.MinLevel != nil ||
		len(f.Levels) > 0 || f.Trace != nil || f.Span != nil || f.Parent != nil ||
		f.Event != ""
}

// rejectHeaderLine attempts to prove that raw is a well-formed event whose
// header cannot match f without calling encoding/json.Unmarshal. It is a pure
// optimization: false means "decode normally", never "matches". Before
// returning true it re-checks the full JSON syntax with json.Valid so malformed
// lines still reach decodeWireHeader for the usual path:line diagnostics,
// BadLines/Skipped accounting and strict-mode failure.
//
// The fast parser is deliberately conservative. Canonical ASCII lines with
// simple strings/ints are handled; escaped or non-ASCII known fields, folded
// key spellings, wrong field types, RFC3339-only timestamps and complex event
// glob patterns all fall back to the full decoder. That keeps matchHeader
// semantics exact for arbitrary valid NDJSON rather than only for lines
// written by this package.
func rejectHeaderLine(raw []byte, f *QueryFilter) bool {
	h, ok := parseHeaderFast(raw)
	if !ok {
		return false
	}
	mismatch, decided := headerMismatch(&h, f)
	if !decided || !mismatch {
		return false
	}
	return json.Valid(raw)
}

type fastHeader struct {
	tsNS   int64
	ts     []byte
	level  []byte
	trace  []byte
	span   []byte
	parent []byte
	event  []byte
}

// parseHeaderFast scans one top-level JSON object, validating the Go types of
// all wireEvent fields while retaining only slices into raw. It returns false
// on anything outside the conservative subset or on any possible decode error,
// so the caller falls back to decodeWireHeader.
func parseHeaderFast(raw []byte) (fastHeader, bool) {
	p := fastParser{b: raw}
	p.skipSpace()
	if p.i >= len(p.b) || p.b[p.i] != '{' {
		return fastHeader{}, false
	}
	p.i++
	p.skipSpace()
	var h fastHeader
	if p.i < len(p.b) && p.b[p.i] == '}' {
		p.i++
		return finishFastObject(p, h)
	}
	for {
		key, ok := p.simpleString()
		if !ok {
			return fastHeader{}, false
		}
		p.skipSpace()
		if p.i >= len(p.b) || p.b[p.i] != ':' {
			return fastHeader{}, false
		}
		p.i++
		p.skipSpace()
		if !p.parseField(key, &h) {
			return fastHeader{}, false
		}
		p.skipSpace()
		if p.i >= len(p.b) {
			return fastHeader{}, false
		}
		switch p.b[p.i] {
		case '}':
			p.i++
			return finishFastObject(p, h)
		case ',':
			p.i++
			p.skipSpace()
		default:
			return fastHeader{}, false
		}
	}
}

func finishFastObject(p fastParser, h fastHeader) (fastHeader, bool) {
	p.skipSpace()
	if p.i != len(p.b) {
		return fastHeader{}, false
	}
	return h, true
}

type fastParser struct {
	b []byte
	i int
}

func (p *fastParser) skipSpace() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func fastKeyID(key []byte) int {
	switch {
	case fastKeyEqual(key, "v"):
		return 1
	case fastKeyEqual(key, "ts"):
		return 2
	case fastKeyEqual(key, "ts_ns"):
		return 3
	case fastKeyEqual(key, "level"):
		return 4
	case fastKeyEqual(key, "trace"):
		return 5
	case fastKeyEqual(key, "span"):
		return 6
	case fastKeyEqual(key, "parent"):
		return 7
	case fastKeyEqual(key, "event"):
		return 8
	case fastKeyEqual(key, "kv"):
		return 9
	case fastKeyEqual(key, "trunc_kv"):
		return 10
	case fastKeyEqual(key, "trunc_name"):
		return 11
	}
	return 0
}

func fastKeyEqual(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range b {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

func fastKeyFoldedMatch(key []byte) bool {
	// encoding/json also matches tagged fields case-insensitively. Any such
	// spelling (or an escaped key, which simpleString rejects) must take the
	// full decoder path.
	for _, name := range [...]string{
		"v", "ts", "ts_ns", "level", "trace", "span", "parent", "event",
		"kv", "trunc_kv", "trunc_name",
	} {
		if len(key) != len(name) {
			continue
		}
		match := true
		for i := range key {
			c := key[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != name[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// simpleString consumes a JSON string containing no escapes and only ASCII
// bytes. Known wire fields produced by tracekit are plain ASCII; unusual
// spellings fall back to encoding/json.
func (p *fastParser) simpleString() ([]byte, bool) {
	if p.i >= len(p.b) || p.b[p.i] != '"' {
		return nil, false
	}
	start := p.i + 1
	for p.i = start; p.i < len(p.b); p.i++ {
		c := p.b[p.i]
		switch {
		case c == '"':
			val := p.b[start:p.i]
			p.i++
			return val, true
		case c == '\\' || c < 0x20 || c >= 0x80:
			return nil, false
		}
	}
	return nil, false
}

func (p *fastParser) parseField(key []byte, h *fastHeader) bool {
	id := fastKeyID(key)
	if id == 0 {
		if fastKeyFoldedMatch(key) {
			return false
		}
		return p.skipValue(0)
	}
	return p.parseKnownField(id, h)
}

func (p *fastParser) parseKnownField(id int, h *fastHeader) bool {
	switch id {
	case 1: // v int
		v, ok := p.simpleInt()
		if !ok || int64(int(v)) != v {
			return false
		}
		return true
	case 2: // ts string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.ts = v
		return true
	case 3: // ts_ns int64
		v, ok := p.simpleInt()
		if !ok {
			return false
		}
		h.tsNS = v
		return true
	case 4: // level string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.level = v
		return true
	case 5: // trace string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.trace = v
		return true
	case 6: // span string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.span = v
		return true
	case 7: // parent string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.parent = v
		return true
	case 8: // event string
		v, ok := p.simpleString()
		if !ok {
			return false
		}
		h.event = v
		return true
	case 9: // kv json.RawMessage accepts any JSON value
		return p.skipValue(0)
	case 10, 11: // trunc_kv / trunc_name bool
		return p.simpleBool()
	}
	return false
}

func (p *fastParser) simpleInt() (int64, bool) {
	neg := false
	if p.i < len(p.b) && p.b[p.i] == '-' {
		neg = true
		p.i++
	}
	digits := p.i
	var n uint64
	for p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9' {
		d := uint64(p.b[p.i] - '0')
		if n > (^uint64(0)-d)/10 {
			return 0, false
		}
		n = n*10 + d
		p.i++
	}
	if p.i == digits {
		return 0, false
	}
	if !neg {
		if n > 1<<63-1 {
			return 0, false
		}
		return int64(n), true
	}
	if n > 1<<63 {
		return 0, false
	}
	if n == 1<<63 {
		return -1 << 63, true
	}
	return -int64(n), true
}

func (p *fastParser) simpleBool() bool {
	if p.i+4 <= len(p.b) && fastKeyEqual(p.b[p.i:p.i+4], "true") {
		p.i += 4
		return true
	}
	if p.i+5 <= len(p.b) && fastKeyEqual(p.b[p.i:p.i+5], "false") {
		p.i += 5
		return true
	}
	return false
}

// skipValue advances over one JSON value for ignored fields and kv. It only
// needs to locate the boundary conservatively; the eventual reject path runs
// json.Valid on the whole line before trusting the result.
func (p *fastParser) skipValue(depth int) bool {
	if depth > 1000 {
		return false
	}
	p.skipSpace()
	if p.i >= len(p.b) {
		return false
	}
	switch c := p.b[p.i]; c {
	case '"':
		return p.skipAnyString()
	case '{':
		p.i++
		p.skipSpace()
		if p.i < len(p.b) && p.b[p.i] == '}' {
			p.i++
			return true
		}
		for {
			if !p.skipAnyString() {
				return false
			}
			p.skipSpace()
			if p.i >= len(p.b) || p.b[p.i] != ':' {
				return false
			}
			p.i++
			if !p.skipValue(depth + 1) {
				return false
			}
			p.skipSpace()
			if p.i >= len(p.b) {
				return false
			}
			switch p.b[p.i] {
			case '}':
				p.i++
				return true
			case ',':
				p.i++
				p.skipSpace()
			default:
				return false
			}
		}
	case '[':
		p.i++
		p.skipSpace()
		if p.i < len(p.b) && p.b[p.i] == ']' {
			p.i++
			return true
		}
		for {
			if !p.skipValue(depth + 1) {
				return false
			}
			p.skipSpace()
			if p.i >= len(p.b) {
				return false
			}
			switch p.b[p.i] {
			case ']':
				p.i++
				return true
			case ',':
				p.i++
			default:
				return false
			}
		}
	case 't':
		if p.i+4 <= len(p.b) && fastKeyEqual(p.b[p.i:p.i+4], "true") {
			p.i += 4
			return true
		}
		return false
	case 'f':
		if p.i+5 <= len(p.b) && fastKeyEqual(p.b[p.i:p.i+5], "false") {
			p.i += 5
			return true
		}
		return false
	case 'n':
		if p.i+4 <= len(p.b) && fastKeyEqual(p.b[p.i:p.i+4], "null") {
			p.i += 4
			return true
		}
		return false
	default:
		// Number token. Consume the characters JSON allows; json.Valid
		// catches malformed spellings on the reject path.
		start := p.i
		if p.b[p.i] == '-' {
			p.i++
		}
		for p.i < len(p.b) {
			c := p.b[p.i]
			if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
				p.i++
				continue
			}
			break
		}
		return p.i > start
	}
}

func (p *fastParser) skipAnyString() bool {
	if p.i >= len(p.b) || p.b[p.i] != '"' {
		return false
	}
	p.i++
	for p.i < len(p.b) {
		c := p.b[p.i]
		switch {
		case c == '"':
			p.i++
			return true
		case c == '\\':
			p.i += 2
			if p.i > len(p.b) {
				return false
			}
		case c < 0x20:
			return false
		default:
			p.i++
		}
	}
	return false
}

func headerMismatch(h *fastHeader, f *QueryFilter) (mismatch bool, decided bool) {
	if !f.Since.IsZero() || !f.Until.IsZero() {
		ts := h.tsNS
		// headerEvent falls back to parsing TS only when TSNS is zero.
		if ts == 0 && len(h.ts) > 0 {
			return false, false
		}
		if !f.Since.IsZero() && ts < f.Since.UnixNano() {
			return true, true
		}
		if !f.Until.IsZero() && ts > f.Until.UnixNano() {
			return true, true
		}
	}
	if f.MinLevel != nil || len(f.Levels) > 0 {
		lvl, ok := parseLevelFast(h.level)
		if !ok {
			lvl = LevelInfo
		}
		if f.MinLevel != nil && lvl < *f.MinLevel {
			return true, true
		}
		if len(f.Levels) > 0 && !levelInSet(f.Levels, lvl) {
			return true, true
		}
	}
	if f.Trace != nil {
		id, ok := parseIDFast(h.trace)
		if !ok {
			return false, false
		}
		if id != *f.Trace {
			return true, true
		}
	}
	if f.Span != nil {
		id, ok := parseIDFast(h.span)
		if !ok {
			return false, false
		}
		if id != *f.Span {
			return true, true
		}
	}
	if f.Parent != nil {
		id, ok := parseIDFast(h.parent)
		if !ok {
			return false, false
		}
		if id != *f.Parent {
			return true, true
		}
	}
	if f.Event != "" {
		matched, ok := matchEventFast(f.Event, h.event)
		if !ok {
			return false, false
		}
		if !matched {
			return true, true
		}
	}
	return false, true
}

func parseLevelFast(b []byte) (Level, bool) {
	switch {
	case fastKeyEqual(b, "trace"):
		return LevelTrace, true
	case fastKeyEqual(b, "debug"):
		return LevelDebug, true
	case fastKeyEqual(b, "info"):
		return LevelInfo, true
	case fastKeyEqual(b, "warn"), fastKeyEqual(b, "warning"):
		return LevelWarn, true
	case fastKeyEqual(b, "error"), fastKeyEqual(b, "err"):
		return LevelError, true
	case fastKeyEqual(b, "fatal"), fastKeyEqual(b, "critical"), fastKeyEqual(b, "crit"):
		return LevelFatal, true
	}
	return LevelTrace, false
}

func isFastTrimSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

// parseIDFast mirrors ParseID for ASCII ids. Non-ASCII input (which
// strings.TrimSpace could treat differently) returns ok=false so the full
// decoder resolves it.
func parseIDFast(b []byte) (uint64, bool) {
	start, end := 0, len(b)
	for start < end && isFastTrimSpace(b[start]) {
		start++
	}
	for end > start && isFastTrimSpace(b[end-1]) {
		end--
	}
	b = b[start:end]
	for _, c := range b {
		if c >= 0x80 {
			return 0, false
		}
	}
	if len(b) == 0 {
		return 0, true
	}
	base := uint64(10)
	if len(b) >= 2 && b[0] == '0' && (b[1] == 'x' || b[1] == 'X') {
		base = 16
		b = b[2:]
		if len(b) == 0 {
			return 0, true
		}
	}
	var n uint64
	for _, c := range b {
		var d uint64
		switch {
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case base == 16 && c >= 'a' && c <= 'f':
			d = uint64(c-'a') + 10
		case base == 16 && c >= 'A' && c <= 'F':
			d = uint64(c-'A') + 10
		default:
			return 0, true
		}
		if n > (^uint64(0)-d)/base {
			return 0, true
		}
		n = n*base + d
	}
	return n, true
}

// matchEventFast mirrors matchEvent for exact names and *-only globs. Other
// glob syntax (?, [, backslash) asks the caller to decode and use path.Match.
func matchEventFast(pattern string, name []byte) (bool, bool) {
	hasStar := false
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			hasStar = true
		case '?', '[', '\\':
			return false, false
		}
	}
	if !hasStar {
		return fastKeyEqual(name, pattern), true
	}
	pi, ni := 0, 0
	star, mark := -1, 0
	for ni < len(name) {
		if pi < len(pattern) && pattern[pi] == '*' {
			star = pi
			mark = ni
			pi++
			continue
		}
		if pi < len(pattern) && pattern[pi] == name[ni] {
			pi++
			ni++
			continue
		}
		if star >= 0 && name[mark] != '/' {
			pi = star + 1
			mark++
			ni = mark
			continue
		}
		return false, true
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern), true
}
