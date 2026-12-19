"""Human-readable event renderers shared by Python streaming exports.

The bytes match ``tracekit query --format text|table|logfmt`` and the Go
``tracekit.EventEncoder`` display formats: fixed-width timestamps, uppercase
levels for text/table, ``0x`` ids, sorted kv keys, Go-style ambiguous-value
quoting and compact JSON for composite kv values.
"""

from __future__ import annotations

import math
from datetime import datetime, timezone
from decimal import Decimal
from typing import Any, Dict, List

TEXT_TIME_LAYOUT_MS = 24
TABLE_LEVEL_WIDTH = 5
TABLE_EVENT_WIDTH = 30
TABLE_ID_WIDTH = 18
TEXT_KV_INDENT = "    "
TEXT_KV_WIDTH = 100


def go_rfc3339_ns(ns: int) -> str:
    """Format Unix nanoseconds like Go ``time.RFC3339Nano``."""
    seconds, nanos = divmod(int(ns), 1_000_000_000)
    base = datetime.fromtimestamp(seconds, timezone.utc).strftime(
        "%Y-%m-%dT%H:%M:%S")
    if nanos == 0:
        return base + "Z"
    return base + "." + ("%09d" % nanos).rstrip("0") + "Z"


def text_timestamp(ns: int) -> str:
    """Format Unix nanoseconds like Go layout ``2006-01-02T15:04:05.000Z``."""
    seconds, nanos = divmod(int(ns), 1_000_000_000)
    base = datetime.fromtimestamp(seconds, timezone.utc).strftime(
        "%Y-%m-%dT%H:%M:%S")
    return base + ".%03dZ" % (nanos // 1_000_000)


_GO_ESCAPES = {
    "\a": "\\a", "\b": "\\b", "\f": "\\f", "\n": "\\n",
    "\r": "\\r", "\t": "\\t", "\v": "\\v",
    "\\": "\\\\", '"': '\\"',
}


def _go_quote(value: str) -> str:
    """Quote a string like Go ``strconv.Quote``."""
    out = ['"']
    for ch in value:
        escaped = _GO_ESCAPES.get(ch)
        if escaped is not None:
            out.append(escaped)
            continue
        code = ord(ch)
        if code < 0x20 or code == 0x7F:
            out.append("\\x%02x" % code)
        elif ch.isprintable():
            out.append(ch)
        elif code <= 0xFFFF:
            out.append("\\u%04x" % code)
        else:
            out.append("\\U%08x" % code)
    out.append('"')
    return "".join(out)


def quote_if_ambiguous(value: str) -> str:
    """Bare simple strings; quote empty or separator/whitespace values."""
    if value == "" or any(ch in value for ch in " \t\r\n\"'=\\"):
        return _go_quote(value)
    return value


def _go_json_string(value: str) -> str:
    """Quote a string like Go ``encoding/json`` (HTML-safe, no \\b/\\f)."""
    out = ['"']
    for ch in value:
        if ch == '"':
            out.append('\\"')
        elif ch == "\\":
            out.append("\\\\")
        elif ch == "\n":
            out.append("\\n")
        elif ch == "\r":
            out.append("\\r")
        elif ch == "\t":
            out.append("\\t")
        elif ch in "<>&":
            out.append("\\u%04x" % ord(ch))
        elif ch in "\u2028\u2029":
            out.append("\\u%04x" % ord(ch))
        elif ord(ch) < 0x20:
            out.append("\\u%04x" % ord(ch))
        else:
            out.append(ch)
    out.append('"')
    return "".join(out)


def _go_format_float(value: float) -> str:
    """Format a float like Go ``strconv.FormatFloat(v, 'g', -1, 64)``."""
    if math.isnan(value):
        return "NaN"
    if math.isinf(value):
        return "+Inf" if value > 0 else "-Inf"
    if value == 0.0:
        return "-0" if math.copysign(1.0, value) < 0 else "0"
    sign = "-" if value < 0 else ""
    number = Decimal(repr(abs(float(value))))
    exponent = number.adjusted()
    digits = "".join(str(d) for d in number.as_tuple().digits)
    digits = digits.rstrip("0") or "0"
    if exponent < -4 or exponent >= 6:
        mantissa = digits[0]
        if len(digits) > 1:
            mantissa += "." + digits[1:]
        exp_sign = "+" if exponent >= 0 else "-"
        return "%s%se%s%02d" % (sign, mantissa, exp_sign, abs(exponent))
    if exponent >= 0:
        if len(digits) <= exponent + 1:
            return sign + digits + "0" * (exponent + 1 - len(digits))
        return sign + digits[:exponent + 1] + "." + digits[exponent + 1:]
    return sign + "0." + "0" * (-exponent - 1) + digits


def _go_json_float(value: float) -> str:
    """Format a float like Go ``encoding/json``."""
    if math.isnan(value) or math.isinf(value):
        return "NaN" if math.isnan(value) else ("+Inf" if value > 0 else "-Inf")
    if value == 0.0:
        return "-0" if math.copysign(1.0, value) < 0 else "0"
    magnitude = abs(value)
    if magnitude < 1e-6 or magnitude >= 1e21:
        text = _go_format_float(value)
        if "e-0" in text:
            text = text.replace("e-0", "e-", 1)
        return text
    text = repr(float(value))
    if text.endswith(".0"):
        text = text[:-2]
    if "e" in text or "E" in text:
        # Go's 'f' format expands values in [1e-6, 1e21).
        text = format(Decimal(text), "f")
    return text


def _raw_number_token(value: Any) -> str:
    if isinstance(value, bool):
        return ""
    raw = getattr(value, "raw", None)
    if isinstance(raw, str) and isinstance(value, (int, float)):
        return raw
    return ""


def _compact_json(value: Any) -> str:
    if isinstance(value, dict):
        items = sorted(value.items(), key=lambda item: str(item[0]))
        return "{" + ",".join(
            _go_json_string(str(key)) + ":" + _compact_json(item)
            for key, item in items
        ) + "}"
    if isinstance(value, (list, tuple)):
        return "[" + ",".join(_compact_json(item) for item in value) + "]"
    token = _raw_number_token(value)
    if token:
        return token
    if value is None:
        return "null"
    if value is True:
        return "true"
    if value is False:
        return "false"
    if isinstance(value, str):
        return _go_json_string(value)
    if isinstance(value, int):
        return str(value)
    if isinstance(value, float):
        return _go_json_float(value)
    return _go_json_string(str(value))


def format_kv_value(value: Any) -> str:
    """Render one kv value like Go ``internal/agg.FormatValue``."""
    token = _raw_number_token(value)
    if token:
        return token
    if value is None:
        return "null"
    if isinstance(value, bool):
        return "true" if value else "false"
    if isinstance(value, str):
        return quote_if_ambiguous(value)
    if isinstance(value, float):
        return _go_format_float(value)
    if isinstance(value, int):
        return str(value)
    if isinstance(value, (dict, list, tuple)):
        return _compact_json(value)
    return _go_json_string(str(value))


def sorted_kv_tokens(kv: Dict[str, Any]) -> List[str]:
    if not kv:
        return []
    return [
        "%s=%s" % (key, format_kv_value(kv[key]))
        for key in sorted(kv.keys())
    ]


def _byte_len(text: str) -> int:
    return len(text.encode("utf-8"))


def text_event(event: Any) -> str:
    """Render one event exactly like ``query --format text``."""
    head = "%s  %-5s  %-30s  trace=%s span=%s" % (
        text_timestamp(event.ts_ns),
        event.level.wire.upper(),
        event.name,
        event.trace,
        event.span,
    )
    if event.parent_id:
        head += " parent=%s" % event.parent
    if event.truncated:
        head += " truncated=true"
    lines = [head]
    tokens = sorted_kv_tokens(event.kv)
    if tokens:
        current = TEXT_KV_INDENT
        for index, token in enumerate(tokens):
            sep = ""
            if index > 0 and _byte_len(current) > len(TEXT_KV_INDENT):
                sep = " "
            if (index > 0 and
                    _byte_len(current) + len(sep) + _byte_len(token) >
                    TEXT_KV_WIDTH):
                lines.append(current)
                current, sep = TEXT_KV_INDENT, ""
            current += sep + token
        lines.append(current)
    return "\n".join(lines) + "\n"


def table_header() -> str:
    """Return the fixed table header row."""
    line = "%-*s  %-*s  %-*s  %-*s  %-*s  %-*s  %s" % (
        TEXT_TIME_LAYOUT_MS, "TIME",
        TABLE_LEVEL_WIDTH, "LEVEL",
        TABLE_EVENT_WIDTH, "EVENT",
        TABLE_ID_WIDTH, "TRACE",
        TABLE_ID_WIDTH, "SPAN",
        TABLE_ID_WIDTH, "PARENT",
        "KV",
    )
    return line.rstrip(" ") + "\n"


def table_event(event: Any) -> str:
    """Render one event as a fixed-width table row."""
    parent = event.parent if event.parent_id else ""
    line = "%s  %-*s  %-*s  %-*s  %-*s  %-*s  %s" % (
        text_timestamp(event.ts_ns),
        TABLE_LEVEL_WIDTH, event.level.wire.upper(),
        TABLE_EVENT_WIDTH, event.name,
        TABLE_ID_WIDTH, event.trace,
        TABLE_ID_WIDTH, event.span,
        TABLE_ID_WIDTH, parent,
        " ".join(sorted_kv_tokens(event.kv)),
    )
    return line.rstrip(" ") + "\n"


def logfmt_event(event: Any) -> str:
    """Render one event as a single logfmt line."""
    parts: List[str] = [
        "ts=" + go_rfc3339_ns(event.ts_ns),
        "level=" + event.level.wire,
        "event=" + quote_if_ambiguous(event.name),
        "trace=" + event.trace,
        "span=" + event.span,
    ]
    if event.parent_id:
        parts.append("parent=" + event.parent)
    if event.truncated:
        parts.append("truncated=true")
    for key in sorted(event.kv.keys()):
        parts.append(
            quote_if_ambiguous(key) + "=" + format_kv_value(event.kv[key]))
    return " ".join(parts) + "\n"
