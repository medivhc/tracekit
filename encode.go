package tracekit

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"time"
)

const maxInt = int(^uint(0) >> 1)

var hexDigits = "0123456789abcdef"

// appendJSONStringBounded appends s as a JSON string. It never appends beyond
// limit and never grows the backing array. On overflow it returns the original
// dst and false so the caller can roll back a partially written field.
func appendJSONStringBounded(dst []byte, s string, limit int) ([]byte, bool) {
	if len(dst)+2 > limit {
		return dst, false
	}
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"', '\\':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', c)
		case '\n':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', 'n')
		case '\r':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', 'r')
		case '\t':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', 't')
		case '\b':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', 'b')
		case '\f':
			if len(dst)+2 > limit {
				return dst, false
			}
			dst = append(dst, '\\', 'f')
		default:
			if c < 0x20 {
				if len(dst)+6 > limit {
					return dst, false
				}
				dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
			} else {
				if len(dst)+1 > limit {
					return dst, false
				}
				dst = append(dst, c)
			}
		}
	}
	if len(dst)+1 > limit {
		return dst, false
	}
	return append(dst, '"'), true
}

func appendJSONString(dst []byte, s string) []byte {
	dst, _ = appendJSONStringBounded(dst, s, maxInt)
	return dst
}

func appendIntBounded(dst []byte, v int64, limit int) ([]byte, bool) {
	var scratch [24]byte
	b := strconv.AppendInt(scratch[:0], v, 10)
	if len(dst)+len(b) > limit {
		return dst, false
	}
	return append(dst, b...), true
}

func appendUintBounded(dst []byte, v uint64, limit int) ([]byte, bool) {
	var scratch [24]byte
	b := strconv.AppendUint(scratch[:0], v, 10)
	if len(dst)+len(b) > limit {
		return dst, false
	}
	return append(dst, b...), true
}

func appendFloatBounded(dst []byte, v float64, limit int) ([]byte, bool) {
	var scratch [32]byte
	b := strconv.AppendFloat(scratch[:0], v, 'g', -1, 64)
	if len(dst)+len(b) > limit {
		return dst, false
	}
	return append(dst, b...), true
}

// appendField appends `"key":value` to dst without growing it beyond
// maxKVBytes. The caller must pass a dst backed by the slot's fixed array.
func appendField(dst []byte, f Field) ([]byte, bool) {
	return appendFieldLimited(dst, f, maxKVBytes)
}

// appendFieldLimited is appendField with an explicit byte limit. A limit of
// maxInt computes the unbounded encoding used by EncodedKVBytes.
func appendFieldLimited(dst []byte, f Field, limit int) ([]byte, bool) {
	d, ok := appendJSONStringBounded(dst, f.Key, limit)
	if !ok {
		return dst, false
	}
	if len(d)+1 > limit {
		return dst, false
	}
	d = append(d, ':')
	switch f.Kind {
	case KindString:
		return appendJSONStringBounded(d, f.Str, limit)
	case KindInt:
		return appendIntBounded(d, f.Int, limit)
	case KindUint:
		return appendUintBounded(d, uint64(f.Int), limit)
	case KindBool:
		if f.Int != 0 {
			if len(d)+4 > limit {
				return dst, false
			}
			return append(d, "true"...), true
		}
		if len(d)+5 > limit {
			return dst, false
		}
		return append(d, "false"...), true
	case KindFloat:
		return appendFloatBounded(d, math.Float64frombits(uint64(f.Int)), limit)
	case KindDuration:
		return appendIntBounded(d, f.Int, limit)
	default:
		return dst, false
	}
}

// EncodedKVBytes returns the size in bytes of fields as they are encoded into
// the ring slot's kv object body, and whether that size fits within
// maxKVBytes. The size includes the comma separators but not the surrounding
// braces. It uses the same encoder as Emit, so a false result means Emit would
// set trunc_kv for this field set.
func EncodedKVBytes(fields []Field) (int, bool) {
	buf := make([]byte, 0, 64)
	for i := range fields {
		start := len(buf)
		if i > 0 {
			buf = append(buf, ',')
		}
		var ok bool
		buf, ok = appendFieldLimited(buf, fields[i], maxInt)
		if !ok {
			buf = buf[:start]
			return len(buf), false
		}
	}
	return len(buf), len(buf) <= maxKVBytes
}

// appendWireID writes a hex id with a 0x prefix.
func appendWireID(dst []byte, id uint64) []byte {
	if id == 0 {
		return append(dst, '0')
	}
	dst = append(dst, '0', 'x')
	return strconv.AppendUint(dst, id, 16)
}

// appendEventLine renders one ring slot as an NDJSON line. The slot's kv bytes
// are already a valid JSON object body.
func appendEventLine(dst []byte, s *ringSlot) []byte {
	ts := time.Unix(0, s.ts).UTC().Format(time.RFC3339Nano)
	dst = append(dst, `{"v":1,"ts":"`...)
	dst = append(dst, ts...)
	dst = append(dst, `","ts_ns":`...)
	dst = strconv.AppendInt(dst, s.ts, 10)
	dst = append(dst, `,"level":"`...)
	dst = append(dst, s.level.String()...)
	dst = append(dst, `","trace":"`...)
	dst = appendWireID(dst, s.trace)
	dst = append(dst, `","span":"`...)
	dst = appendWireID(dst, s.span)
	dst = append(dst, `","parent":"`...)
	dst = appendWireID(dst, s.parent)
	dst = append(dst, '"')
	dst = append(dst, `,"event":"`...)
	dst = appendEscapedRaw(dst, s.name[:s.nameLen])
	dst = append(dst, `","kv":{`...)
	dst = append(dst, s.kv[:s.kvLen]...)
	dst = append(dst, '}')
	if s.flags != 0 {
		if s.flags&flagKVTruncated != 0 {
			dst = append(dst, `,"trunc_kv":true`...)
		}
		if s.flags&flagNameTruncated != 0 {
			dst = append(dst, `,"trunc_name":true`...)
		}
	}
	dst = append(dst, '}', '\n')
	return dst
}

// appendEscapedRaw escapes an event name already stored as raw bytes.
func appendEscapedRaw(dst []byte, raw []byte) []byte {
	for _, c := range raw {
		switch c {
		case '"', '\\':
			dst = append(dst, '\\', c)
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			if c < 0x20 {
				dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
			} else {
				dst = append(dst, c)
			}
		}
	}
	return dst
}

// decodeKV turns the pre-rendered object body back into a map. It is only used
// by Snapshot/query, never by Emit.
func decodeKV(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(raw)+2)
	buf = append(buf, '{')
	buf = append(buf, raw...)
	buf = append(buf, '}')
	dec := json.NewDecoder(bytes.NewReader(buf))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil
	}
	return m
}
