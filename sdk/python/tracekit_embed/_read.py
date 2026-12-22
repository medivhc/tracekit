"""Dependency-free read SDK for tracekit NDJSON segments.

The writer in :mod:`tracekit_embed._tracer` and the Go ``tracekit`` package
produce the same wire format. This module mirrors the Go read-side semantics in
``query.go``/``scan.go`` so a Python service can select, correlate and aggregate
its own events without shelling out to the ``tracekit`` CLI.

Typical use::

    from tracekit_embed import Reader, Level

    reader = Reader("./out")
    for ev in reader.scan(event="queue.*", kv="len>=64", min_level="warn"):
        print(ev.ts, ev.name, ev.kv)

    events = reader.query(trace="0x9f2c01ac")
    result = reader.aggregate(mode="avg", field="dur", event="http.*")
    by_level = reader.aggregate_groups(mode="count", group_by="level")

The implementation is intentionally small and standard-library only. It is a
convenience reader, not a second storage engine: files are streamed in name
order and only complete lines are consumed, matching the Go scanner for live,
partially-written segments.
"""

from __future__ import annotations

import glob
import gzip
import json
import math
import os
import re
import tempfile
import time
from dataclasses import dataclass, field as _dc_field
from datetime import datetime, timedelta, timezone
from typing import (
    Any,
    Callable,
    Dict,
    Iterator,
    List,
    Literal,
    Optional,
    Sequence,
    Tuple,
    Union,
)

from ._display import (
    format_kv_value,
    logfmt_event,
    table_event,
    table_header,
    text_event,
)
from ._errors import ExportError, QueryError, error_value
from ._prefilter import make_header_prefilter
from ._schema import Level, rfc3339_ns, try_parse_level

# AggMode names the aggregate reducers understood by the CLI, Go SDK and this
# reader. It is a typing alias, not a runtime enum: callers may still pass any
# string and get QueryError for unknown values.
AggMode = Literal["count", "sum", "avg", "p50", "p90", "p95", "p99"]

# Mirrors tracekit.maxLineBytes. A single event is far smaller; oversized
# foreign lines are treated as corrupt instead of being buffered without bound.
MAX_LINE_BYTES = 8 << 20

_EVENT_GLOB_CHARS = "*?["


# ---------------------------------------------------------------------------
# Wire decoding


@dataclass
class Event:
    """One decoded trace event.

    The field names mirror the Go ``tracekit.Event`` value type. ``trace``,
    ``span`` and ``parent`` are convenience views that render ids exactly like
    the NDJSON wire format.
    """

    version: int = 0
    ts: str = ""
    ts_ns: int = 0
    level: Level = Level.INFO
    trace_id: int = 0
    span_id: int = 0
    parent_id: int = 0
    name: str = ""
    kv: Dict[str, Any] = _dc_field(default_factory=dict)
    truncated: bool = False

    @property
    def event(self) -> str:
        """Alias for ``name`` matching the JSON field name."""
        return self.name

    @property
    def trace(self) -> str:
        return _wire_id(self.trace_id)

    @property
    def span(self) -> str:
        return _wire_id(self.span_id)

    @property
    def parent(self) -> str:
        return _wire_id(self.parent_id)

    def is_zero(self) -> bool:
        return self.span_id == 0

    def get(self, key: str, default: Any = None) -> Any:
        return self.kv.get(key, default)

    def to_dict(self) -> Dict[str, Any]:
        """Render the event using the canonical NDJSON field set."""
        out: Dict[str, Any] = {
            "v": self.version,
            "ts": self.ts or rfc3339_ns(self.ts_ns),
            "ts_ns": self.ts_ns,
            "level": self.level.wire,
            "trace": self.trace,
            "span": self.span,
            "parent": self.parent,
            "event": self.name,
            "kv": self.kv,
        }
        if self.truncated:
            out["trunc_kv"] = True
        return out

    def to_json(self) -> str:
        return json.dumps(self.to_dict(), ensure_ascii=False, separators=(",", ":"))


def _wire_id(value: int) -> str:
    if not value:
        return "0"
    return "0x%x" % (value & 0xFFFFFFFFFFFFFFFF)


def _wire_id_or_zero(value: Any) -> int:
    try:
        return parse_id(value)
    except (TypeError, ValueError):
        return 0


def _rfc3339_to_ns(text: str) -> int:
    """Parse an RFC3339 timestamp to integer nanoseconds (0 on failure)."""
    if not isinstance(text, str) or not text:
        return 0
    text = text.strip()
    match = re.match(
        r"^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})$",
        text,
    )
    if not match:
        return 0
    base, fraction, zone = match.groups()
    try:
        dt = datetime.strptime(base, "%Y-%m-%dT%H:%M:%S").replace(tzinfo=timezone.utc)
    except ValueError:
        return 0
    nanos = int((fraction or "").ljust(9, "0")[:9] or "0")
    if zone != "Z":
        sign = 1 if zone[0] == "+" else -1
        hours, minutes = int(zone[1:3]), int(zone[4:6])
        dt = dt.replace(tzinfo=timezone.utc)
        seconds = int(dt.timestamp()) - sign * (hours * 3600 + minutes * 60)
        return seconds * 1_000_000_000 + nanos
    return int(dt.timestamp()) * 1_000_000_000 + nanos


class _RawInt(int):
    """An int that remembers the exact JSON token it was decoded from."""

    def __new__(cls, text: str) -> "_RawInt":
        value = int.__new__(cls, text)
        value.raw = text
        return value

    def __repr__(self) -> str:
        return self.raw


class _RawFloat(float):
    """A float that remembers the exact JSON token it was decoded from."""

    def __new__(cls, text: str) -> "_RawFloat":
        value = float.__new__(cls, text)
        value.raw = text
        return value

    def __repr__(self) -> str:
        return self.raw


def _decode_location(message: str, source: Optional[str],
                     line_no: Optional[int]) -> str:
    """Prefix a decode error with ``source:line`` when a caller supplied one."""
    if not source:
        return message
    if line_no is None:
        return "%s: %s" % (source, message)
    return "%s:%d: %s" % (source, line_no, message)


def decode_line(line: "Union[str, bytes]", *,
                source: Optional[str] = None,
                line_no: Optional[int] = None) -> Event:
    """Decode one NDJSON event line.

    Raises :class:`QueryError` for malformed JSON or a non-object payload.
    Unknown fields are ignored, matching the Go reader.

    ``source``/``line_no`` are optional context for callers that decode a
    stream themselves; when supplied, errors are prefixed with ``source:line``
    just like :func:`scan`. ``Reader`` passes the segment path and 1-based line
    number automatically.
    """
    if isinstance(line, bytes):
        try:
            line = line.decode("utf-8")
        except UnicodeDecodeError as exc:
            raise QueryError(_decode_location(
                "invalid UTF-8: %s (segments must be UTF-8 NDJSON)" % exc,
                source, line_no)) from exc
    text = line.strip()
    if not text:
        raise QueryError(_decode_location(
            "empty NDJSON line (want one JSON object per line)",
            source, line_no))
    try:
        raw = json.loads(text, parse_int=_RawInt, parse_float=_RawFloat)
    except ValueError as exc:
        raise QueryError(_decode_location(
            "invalid NDJSON: %s (want one compact JSON object per line)" % exc,
            source, line_no)) from exc
    if not isinstance(raw, dict):
        type_name = type(raw).__name__
        if isinstance(raw, _RawInt):
            type_name = "int"
        elif isinstance(raw, _RawFloat):
            type_name = "float"
        raise QueryError(_decode_location(
            "NDJSON line must be a JSON object, got %s (one event per line)"
            % type_name, source, line_no))

    ts_ns = raw.get("ts_ns")
    if not isinstance(ts_ns, int) or isinstance(ts_ns, bool):
        ts_ns = 0
    ts = raw.get("ts") if isinstance(raw.get("ts"), str) else ""
    if ts_ns == 0 and ts:
        ts_ns = _rfc3339_to_ns(ts)

    level = try_parse_level(raw.get("level"))
    if level is None:
        level = Level.INFO

    name = raw.get("event")
    if not isinstance(name, str):
        name = "" if name is None else str(name)
    kv = raw.get("kv")
    if not isinstance(kv, dict):
        kv = {}

    version = raw.get("v")
    if not isinstance(version, int) or isinstance(version, bool):
        version = 0

    return Event(
        version=version,
        ts=ts or (rfc3339_ns(ts_ns) if ts_ns else ""),
        ts_ns=ts_ns,
        level=level,
        trace_id=_wire_id_or_zero(raw.get("trace", 0)),
        span_id=_wire_id_or_zero(raw.get("span", 0)),
        parent_id=_wire_id_or_zero(raw.get("parent", 0)),
        name=name,
        kv=kv,
        truncated=bool(raw.get("trunc_kv") or raw.get("trunc_name") or raw.get("trunc")),
    )


# ---------------------------------------------------------------------------
# IDs, times and durations


def parse_id(value: Any) -> int:
    """Parse a decimal or ``0x`` id, like tracekit.ParseID.

    >>> parse_id("0x2a")
    42
    >>> parse_id(7)
    7
    """
    if value is None or value == "":
        return 0
    if isinstance(value, bool):
        raise ValueError(
            "invalid id %s (want a decimal or 0x-prefixed 64-bit id)"
            % error_value(value))
    if isinstance(value, int):
        if value < 0 or value > 0xFFFFFFFFFFFFFFFF:
            raise ValueError(
                "id out of range: %s (want 0 <= id <= 2^64-1)"
                % error_value(value))
        return value
    text = str(value).strip()
    if not text:
        return 0
    base = 10
    digits = text
    if text[:2].lower() == "0x":
        base, digits = 16, text[2:]
    try:
        result = int(digits, base)
    except ValueError as exc:
        raise ValueError(
            "invalid id %s (want a decimal or 0x-prefixed 64-bit id)"
            % error_value(value)) from exc
    if result < 0 or result > 0xFFFFFFFFFFFFFFFF:
        raise ValueError(
            "id out of range: %s (want 0 <= id <= 2^64-1)"
            % error_value(value))
    return result


_DURATION_UNITS = {
    "ns": 1e-9,
    "us": 1e-6,
    "µs": 1e-6,
    "μs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}


def parse_go_duration(value: Any) -> float:
    """Parse a Go-style duration string or number into seconds.

    Supports compound values such as ``1h30m`` and ``1.5s``. Numeric input is
    interpreted as seconds, matching the writer's ``Dur`` helper.

    >>> parse_go_duration("1h30m")
    5400.0
    >>> parse_go_duration("1.5s")
    1.5
    """
    if isinstance(value, (int, float)) and not isinstance(value, bool):
        return float(value)
    text = str(value).strip()
    if not text:
        raise ValueError(
            "empty duration (want a Go duration such as 100ms, 1.5s, or 1h30m)")
    sign = 1.0
    if text[0] in "+-":
        if text[0] == "-":
            sign = -1.0
        text = text[1:]
    if text == "0":
        return 0.0
    total = 0.0
    index = 0
    saw = False
    while index < len(text):
        start = index
        while index < len(text) and (text[index].isdigit() or text[index] == "."):
            index += 1
        if index == start:
            raise ValueError(
                "invalid duration %s (want a Go duration such as 100ms, "
                "1.5s, or 1h30m)" % error_value(value))
        number = float(text[start:index])
        unit = ""
        for candidate in ("ns", "us", "µs", "μs", "ms", "m", "s", "h"):
            if text.startswith(candidate, index):
                unit = candidate
                index += len(candidate)
                break
        if not unit:
            raise ValueError(
                "invalid duration %s (want a Go duration such as 100ms, "
                "1.5s, or 1h30m)" % error_value(value))
        total += number * _DURATION_UNITS[unit]
        saw = True
    if not saw:
        raise ValueError(
            "invalid duration %s (want a Go duration such as 100ms, 1.5s, "
            "or 1h30m)" % error_value(value))
    return sign * total


def parse_time(value: Any, now: Optional[float] = None) -> Optional[int]:
    """Parse a filter time bound into Unix nanoseconds.

    Accepts ``None``/empty, ``datetime`` objects, numbers (seconds, or
    nanoseconds when an integer is greater than 1e15 like Go's ParseTime),
    RFC3339/date strings, and relative durations such as ``10m`` (meaning
    "now minus 10m").

    >>> parse_time("1970-01-01T00:00:01Z")
    1000000000
    """
    if value is None or value == "":
        return None
    if isinstance(value, datetime):
        if value.tzinfo is None:
            value = value.astimezone()
        return int(round(value.timestamp() * 1_000_000_000))
    if isinstance(value, bool):
        raise ValueError(
            "invalid time %s (want RFC3339, a date, Unix seconds/nanoseconds, "
            "or a relative duration such as 10m)" % error_value(value))
    if isinstance(value, (int, float)):
        if isinstance(value, int) and value > 1e15:
            return value
        return int(round(float(value) * 1_000_000_000))

    text = str(value).strip()
    if not text:
        return None
    lowered = text.lower()
    base_now = time.time() if now is None else now
    if lowered == "now":
        return int(round(base_now * 1_000_000_000))
    if lowered in ("today", "yesterday"):
        dt = datetime.fromtimestamp(base_now)
        if lowered == "yesterday":
            dt = dt - timedelta(days=1)
        dt = dt.replace(hour=0, minute=0, second=0, microsecond=0)
        return int(round(dt.timestamp() * 1_000_000_000))
    if _looks_like_duration(text):
        return int(round((base_now - parse_go_duration(text)) * 1_000_000_000))

    ns = _rfc3339_to_ns(text)
    if ns:
        return ns
    for layout in ("%Y-%m-%dT%H:%M:%S", "%Y-%m-%d"):
        try:
            dt = datetime.strptime(text, layout)
        except ValueError:
            continue
        return int(round(dt.astimezone().timestamp() * 1_000_000_000))
    try:
        number = int(text)
    except ValueError:
        raise ValueError(
            "invalid time %s (want RFC3339, a date, Unix seconds/nanoseconds, "
            "or a relative duration such as 10m)" % error_value(value))
    if number > 1e15:
        return number
    return number * 1_000_000_000


_DURATION_RE = re.compile(r"^(?:\d+(?:\.\d*)?|\.\d+)(?:ns|us|µs|μs|ms|s|m|h)(?:.+)?$")


def _looks_like_duration(text: str) -> bool:
    if not _DURATION_RE.match(text):
        return False
    try:
        parse_go_duration(text)
        return True
    except ValueError:
        return False


# ---------------------------------------------------------------------------
# Filters


@dataclass(frozen=True)
class KVFilter:
    """One structured ``--kv`` filter.

    ``op`` is one of ``""``/``"="``, ``"!="``, ``"~"``, ``"!~"``, ``">"``,
    ``">="``, ``"<"``, ``"<="``, ``"exists"`` or ``"!exists"``.
    """

    key: str
    value: str = ""
    op: str = ""

    @classmethod
    def parse(cls, raw: str) -> "KVFilter":
        return parse_kv_filter(raw)

    def match(self, kv: Dict[str, Any]) -> bool:
        return match_kv(kv, self)


def parse_kv_filter(raw: str) -> KVFilter:
    """Parse the same ``--kv`` grammar used by the tracekit CLI.

    >>> parsed = parse_kv_filter("len>=64")
    >>> parsed.key, parsed.value, parsed.op
    ('len', '64', '>=')
    """
    text = str(raw).strip()
    if not text:
        raise QueryError(
            "empty kv filter (want key, key=value, key~substr, or key>=number)")
    if text.startswith("!") and not any(ch in text[1:] for ch in "=~<>!"):
        key = text[1:].strip()
        if not key:
            raise QueryError("missing key before '!' (want !key for absence)")
        return KVFilter(key=key, op="!exists")

    # "==" must come before "=" so the longer alias wins at the same index.
    operators = (
        ("!=", "!="),
        ("!~", "!~"),
        (">=", ">="),
        ("<=", "<="),
        ("==", "="),
        ("~", "~"),
        (">", ">"),
        ("<", "<"),
        ("=", "="),
    )
    index = -1
    symbol = ""
    op = ""
    for candidate, candidate_op in operators:
        position = text.find(candidate)
        if position >= 0 and (index == -1 or position < index):
            index, symbol, op = position, candidate, candidate_op
    if index == -1:
        return KVFilter(key=text, op="exists")

    key = text[:index].strip()
    value = text[index + len(symbol):]
    if not key:
        raise QueryError(
            "missing key before %r (want key=value, key~substr, or key>=number)"
            % symbol)
    if op == "=":
        op = ""
    if op in ("~", "!~") and value == "":
        raise QueryError(
            "substring filter %r needs a value (want key~substr)" % symbol)
    return KVFilter(key=key, value=value, op=op)


def _coerce_kv_filters(value: Any) -> Tuple[KVFilter, ...]:
    if value is None or value == "":
        return ()
    if isinstance(value, (str, KVFilter)):
        items: Sequence[Any] = (value,)
    elif isinstance(value, dict):
        items = tuple(
            KVFilter(str(k), _value_string(v), "=") for k, v in value.items()
        )
    else:
        items = tuple(value)
    out: List[KVFilter] = []
    for item in items:
        if isinstance(item, KVFilter):
            out.append(item)
        else:
            out.append(parse_kv_filter(str(item)))
    return tuple(out)


def _coerce_levels(value: Any) -> Tuple[Level, ...]:
    """Normalize an exact-level set from a name, CSV string, or sequence."""
    if value is None or value == "":
        return ()
    if isinstance(value, (str, int, Level)):
        raw_values: Sequence[Any] = (value,)
    else:
        try:
            raw_values = tuple(value)
        except TypeError as exc:
            raise QueryError(
                "levels must be a level name or sequence "
                "(want trace|debug|info|warn|error|fatal)") from exc
    out: List[Level] = []
    seen = set()
    for raw in raw_values:
        if raw is None or raw == "":
            continue
        parts = raw.split(",") if isinstance(raw, str) else (raw,)
        for part in parts:
            if isinstance(part, str):
                part = part.strip()
            if part == "":
                continue
            level = try_parse_level(part)
            if level is None:
                raise QueryError(
                    "levels: %s is not a valid level "
                    "(want trace|debug|info|warn|error|fatal)"
                    % error_value(part))
            if level not in seen:
                seen.add(level)
                out.append(level)
    return tuple(out)


@dataclass
class QueryFilter:
    """Read-side selection, mirroring Go ``tracekit.QueryFilter``.

    ``files`` may contain segment files or directories. ``dir`` selects every
    ``*.ndjson`` segment in that directory. All fields are optional; an empty
    filter selects every event. ``since``/``until`` are inclusive.

    ``min_level`` is an inclusive lower bound. ``levels`` selects an exact set
    (a name, comma-separated string, or sequence); both may be combined.
    """

    files: Sequence[Union[str, "os.PathLike[str]"]] = ()
    dir: str = ""

    trace: Optional[Union[int, str]] = None
    span: Optional[Union[int, str]] = None
    parent: Optional[Union[int, str]] = None

    event: str = ""
    kv: Any = ()
    since: Any = None
    until: Any = None
    min_level: Any = None
    levels: Any = None

    limit: int = 0
    skip_bad: bool = False

    # Fail fast when ``dir`` is non-empty and does not exist. The default
    # keeps the historical behavior: a missing dir selects no files (empty
    # result), while an empty dir is always a valid "no data yet" result.
    require_dir: bool = False

    # Optional SegmentIndex from ``build_segment_index``/``load_segment_index``.
    # Like Go ``QueryFilter.Index`` it is a pure optimization: missing or stale
    # entries fall back to scanning the segment.
    index: Any = None

    # Normalized fields are filled by __post_init__.
    trace_id: Optional[int] = _dc_field(init=False, default=None, repr=False)
    span_id: Optional[int] = _dc_field(init=False, default=None, repr=False)
    parent_id: Optional[int] = _dc_field(init=False, default=None, repr=False)
    since_ns: Optional[int] = _dc_field(init=False, default=None, repr=False)
    until_ns: Optional[int] = _dc_field(init=False, default=None, repr=False)
    min_level_value: Optional[Level] = _dc_field(init=False, default=None, repr=False)
    levels_value: Tuple[Level, ...] = _dc_field(init=False, default=(), repr=False)
    kv_filters: Tuple[KVFilter, ...] = _dc_field(init=False, default=(), repr=False)

    def __post_init__(self) -> None:
        self.files = tuple(os.fspath(p) for p in (self.files or ()))
        self.dir = os.fspath(self.dir) if self.dir else ""
        self.trace_id = self._optional_id(self.trace, "trace")
        self.span_id = self._optional_id(self.span, "span")
        self.parent_id = self._optional_id(self.parent, "parent")
        self.since_ns = self._parse_time_bound("since", self.since)
        self.until_ns = self._parse_time_bound("until", self.until)
        if self.since_ns is not None and self.until_ns is not None and self.since_ns > self.until_ns:
            raise QueryError("since is after until (inclusive bounds)")
        if self.min_level is None or self.min_level == "":
            self.min_level_value = None
        else:
            level = try_parse_level(self.min_level)
            if level is None:
                raise QueryError(
                    "min_level %s is not a valid level "
                    "(want trace|debug|info|warn|error|fatal)"
                    % error_value(self.min_level)
                )
            self.min_level_value = level
        self.levels_value = _coerce_levels(self.levels)
        self.limit = 0 if self.limit is None else int(self.limit)
        if self.limit < 0:
            raise QueryError("limit must be >= 0 (0 means no limit)")
        self.kv_filters = _coerce_kv_filters(self.kv)

    @staticmethod
    def _parse_time_bound(name: str, value: Any) -> Optional[int]:
        try:
            return parse_time(value)
        except (TypeError, ValueError) as exc:
            raise QueryError(
                "%s: %s (want RFC3339, Unix seconds/nanoseconds, or a "
                "relative duration such as 10m)" % (name, exc)) from exc

    @staticmethod
    def _optional_id(value: Any, name: str) -> Optional[int]:
        if value is None or value == "":
            return None
        try:
            return parse_id(value)
        except (TypeError, ValueError) as exc:
            raise QueryError("%s: %s" % (name, exc)) from exc

    def match(self, event: Event) -> bool:
        return match_event(self, event)


def match_event(f: QueryFilter, event: Event) -> bool:
    """Apply the same selection rules as Go ``tracekit.MatchEvent``."""
    if f.since_ns is not None and event.ts_ns < f.since_ns:
        return False
    if f.until_ns is not None and event.ts_ns > f.until_ns:
        return False
    if f.min_level_value is not None and event.level < f.min_level_value:
        return False
    if f.levels_value and event.level not in f.levels_value:
        return False
    if f.trace_id is not None and event.trace_id != f.trace_id:
        return False
    if f.span_id is not None and event.span_id != f.span_id:
        return False
    if f.parent_id is not None and event.parent_id != f.parent_id:
        return False
    if f.event and not match_event_name(f.event, event.name):
        return False
    for kv_filter in f.kv_filters:
        if not match_kv(event.kv, kv_filter):
            return False
    return True


def match_event_name(pattern: str, name: str) -> bool:
    """Match an exact event name or a Go ``path.Match``-style glob."""
    if not any(ch in pattern for ch in _EVENT_GLOB_CHARS):
        return pattern == name
    return _path_match(pattern, name)


def match_kv(kv: Dict[str, Any], f: KVFilter) -> bool:
    value, ok = kv.get(f.key), f.key in kv
    if f.op == "exists":
        return ok
    if f.op == "!exists":
        return not ok
    if f.op == "!=":
        return not ok or _value_string(value) != f.value
    if f.op == "~":
        return ok and f.value in _value_string(value)
    if f.op == "!~":
        return not ok or f.value not in _value_string(value)
    if f.op in (">", ">=", "<", "<="):
        if not ok:
            return False
        left = _parse_kv_number(value)
        right = _parse_kv_number(f.value)
        if left is None or right is None:
            return False
        if f.op == ">":
            return left > right
        if f.op == ">=":
            return left >= right
        if f.op == "<":
            return left < right
        return left <= right
    return ok and _value_string(value) == f.value


def _value_string(value: Any) -> str:
    if isinstance(value, str):
        return value
    if isinstance(value, bool):
        return "true" if value else "false"
    if value is None:
        return ""
    return str(value)


def _parse_kv_number(value: Any) -> Optional[float]:
    if isinstance(value, bool) or value is None:
        return None
    if isinstance(value, (int, float)):
        return float(value)
    text = str(value)
    try:
        return float(text)
    except ValueError:
        pass
    try:
        return parse_go_duration(text) * 1_000_000_000
    except ValueError:
        return None


def _path_match(pattern: str, name: str) -> bool:
    """Go ``path.Match`` semantics: ``*`` and ``?`` never cross ``/``."""
    return _match_here(pattern, name)


def _match_here(pattern: str, name: str) -> bool:
    if not pattern:
        return not name
    head = pattern[0]
    if head == "*":
        rest = pattern.lstrip("*")
        if not rest:
            return "/" not in name
        for index in range(len(name) + 1):
            if index > 0 and name[index - 1] == "/":
                break
            if _match_here(rest, name[index:]):
                return True
        return False
    if not name:
        return False
    if head == "?":
        return name[0] != "/" and _match_here(pattern[1:], name[1:])
    if head == "[":
        matched, rest = _match_class(pattern, name[0])
        return matched and _match_here(rest, name[1:])
    if head == "\\":
        if len(pattern) < 2:
            return False
        return pattern[1] == name[0] and _match_here(pattern[2:], name[1:])
    return head == name[0] and _match_here(pattern[1:], name[1:])


def _match_class(pattern: str, char: str) -> Tuple[bool, str]:
    index = 1
    negate = False
    if index < len(pattern) and pattern[index] == "^":
        negate = True
        index += 1
    matched = False
    first = True
    while index < len(pattern):
        if pattern[index] == "]" and not first:
            index += 1
            return (not matched if negate else matched), pattern[index:]
        first = False
        if pattern[index] == "\\":
            index += 1
            if index >= len(pattern):
                return False, ""
            low = pattern[index]
        else:
            low = pattern[index]
        index += 1
        high = low
        if index + 1 < len(pattern) and pattern[index] == "-" and pattern[index + 1] != "]":
            index += 1
            if pattern[index] == "\\":
                index += 1
                if index >= len(pattern):
                    return False, ""
            high = pattern[index]
            index += 1
        if low <= char <= high:
            matched = True
    return False, ""


# ---------------------------------------------------------------------------
# File selection and scanning


@dataclass
class ScanStats:
    """Counters for one scan pass, mirroring Go ``tracekit.ScanStats``.

    ``files`` is counted after an optional :class:`SegmentIndex` removed
    skippable files; ``index_skipped`` counts the removed files, so
    ``files + index_skipped`` is the number of discovered segments. ``lines``
    counts complete non-empty physical lines; ``bad_lines`` counts
    malformed/oversized lines and ``skipped`` counts the subset silently
    ignored because ``skip_bad`` was set.

    Returned by :func:`query_with_stats` / :func:`scan_with_stats` and the
    corresponding ``Reader``/``Tracer`` helpers. ``to_dict()`` uses snake_case
    keys matching the field names.
    """

    files: int = 0
    index_skipped: int = 0
    lines: int = 0
    bad_lines: int = 0
    skipped: int = 0
    matched: int = 0

    def to_dict(self) -> Dict[str, int]:
        return {
            "files": self.files,
            "index_skipped": self.index_skipped,
            "lines": self.lines,
            "bad_lines": self.bad_lines,
            "skipped": self.skipped,
            "matched": self.matched,
        }


def _glob_files(pattern: str) -> List[str]:
    return sorted(glob.glob(pattern))


def select_files(f: QueryFilter) -> List[str]:
    """Return selected segment files de-duplicated and sorted by name."""
    seen = set()
    out: List[str] = []

    def add(name: str) -> None:
        key = os.path.abspath(name)
        if key in seen:
            return
        seen.add(key)
        out.append(name)

    for item in f.files:
        info = os.stat(item)
        if os.path.isdir(item):
            for match in _glob_files(os.path.join(item, "*.ndjson")):
                add(match)
        else:
            add(item)
    if f.dir:
        if not os.path.isdir(f.dir):
            if os.path.exists(f.dir):
                raise QueryError(
                    "dir %r is a file (want a segment directory); pass "
                    "files=[...] or Reader(files=[...]) for a single segment" % (f.dir,))
            if f.require_dir:
                raise QueryError(
                    "dir %r: no such directory (set require_dir=False for an "
                    "empty result)" % (f.dir,))
        else:
            for match in _glob_files(os.path.join(f.dir, "*.ndjson")):
                add(match)
    out.sort()
    return out


def _read_lines(path: str) -> Iterator[Tuple[int, Optional[bytes], bool]]:
    """Yield ``(line_no, raw, too_long)`` for complete lines.

    A trailing line without ``\\n`` is ignored, matching the Go scanner's
    behavior for a segment that is still being written. Oversized lines are
    reported to the caller so ``skip_bad`` can drain and continue.
    """
    with open(path, "rb") as fh:
        line_no = 0
        while True:
            raw = fh.readline(MAX_LINE_BYTES + 2)
            if not raw:
                return
            line_no += 1
            if len(raw) > MAX_LINE_BYTES:
                # Drain the remainder of this physical line.
                if not raw.endswith(b"\n"):
                    while True:
                        chunk = fh.readline(MAX_LINE_BYTES + 2)
                        if not chunk or chunk.endswith(b"\n"):
                            break
                yield line_no, None, True
                continue
            if not raw.endswith(b"\n"):
                # EOF partial line: ignore; a later read will see it complete.
                return
            yield line_no, raw.rstrip(b"\n").rstrip(b"\r"), False


def scan(f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None, **kwargs: Any) -> Iterator[Event]:
    """Stream matching events in file order.

    ``scan("./out", event="queue.*")`` and ``scan(QueryFilter(...))`` are both
    supported. Stop iterating early to stop reading; ``limit`` is also honored
    across files.
    """
    return _scan(_coerce_filter(f, kwargs))


def _scan(f: QueryFilter, stats: "Optional[ScanStats]" = None) -> Iterator[Event]:
    matched = 0
    files = select_files(f)
    discovered = len(files)
    if f.index is not None:
        files = f.index.filter_files(f, files)
    if stats is not None:
        stats.files = len(files)
        stats.index_skipped = discovered - len(files)
    prefilter = make_header_prefilter(f)
    for path in files:
        for line_no, raw, too_long in _read_lines(path):
            if too_long:
                if stats is not None:
                    stats.bad_lines += 1
                if f.skip_bad:
                    if stats is not None:
                        stats.skipped += 1
                    continue
                raise QueryError(
                    "%s:%d: line exceeds %d bytes (split the event or use "
                    "skip_bad=True)" % (path, line_no, MAX_LINE_BYTES))
            if raw is None or not raw.strip():
                continue
            if stats is not None:
                stats.lines += 1
            if prefilter is not None and prefilter.reject(raw):
                continue
            try:
                event = decode_line(raw, source=path, line_no=line_no)
            except QueryError:
                if stats is not None:
                    stats.bad_lines += 1
                if f.skip_bad:
                    if stats is not None:
                        stats.skipped += 1
                    continue
                raise
            if not f.match(event):
                continue
            yield event
            matched += 1
            if stats is not None:
                stats.matched += 1
            if f.limit > 0 and matched >= f.limit:
                return


def scan_with_stats(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    **kwargs: Any,
) -> Tuple[Iterator[Event], ScanStats]:
    """Stream matching events together with the counters for that scan pass.

    Returns ``(events, stats)``. ``events`` is lazy: ``stats`` is updated as
    the iterator advances, so iterate it to completion before reading final
    counts. Stopping early leaves the counters reflecting only the consumed
    prefix, matching Go ``ScanWithStats`` when the callback stops early.

    ``f`` and keyword filters accept the same forms as :func:`scan`.
    """
    stats = ScanStats()
    return _scan(_coerce_filter(f, kwargs), stats), stats


def query_with_stats(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    **kwargs: Any,
) -> Tuple[List[Event], ScanStats]:
    """Return matching events and the counters from the same scan pass.

    Like Go ``Runtime.QueryWithStats``, this reads the events once and reports
    ``files``/``index_skipped``/``lines``/``bad_lines``/``skipped``/``matched``
    for that exact pass. Scan errors still raise :class:`QueryError`.
    """
    stats = ScanStats()
    events = list(_scan(_coerce_filter(f, kwargs), stats))
    return events, stats


def query(f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None, **kwargs: Any) -> List[Event]:
    """Return all matching events as a list."""
    return list(scan(f, **kwargs))


def _coerce_filter(source: Any, kwargs: Dict[str, Any]) -> QueryFilter:
    if isinstance(source, QueryFilter):
        if not kwargs:
            return source
        values = dict(source.__dict__)
        # Drop derived fields so __post_init__ can rebuild them.
        for key in ("trace_id", "span_id", "parent_id", "since_ns", "until_ns",
                    "min_level_value", "levels_value", "kv_filters"):
            values.pop(key, None)
        values.update(kwargs)
        return QueryFilter(**values)
    if source is not None:
        if isinstance(source, (str, os.PathLike)):
            kwargs.setdefault("dir", os.fspath(source))
        elif isinstance(source, (list, tuple)):
            kwargs.setdefault("files", tuple(source))
        else:
            raise TypeError(
                "expected QueryFilter, directory path, file list, or None; "
                "got %s (pass Reader(path), QueryFilter(...), or a path "
                "string)" % type(source).__name__)
    return QueryFilter(**kwargs)


# ---------------------------------------------------------------------------
# Streaming export


EVENT_CSV_HEADER = [
    "ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv",
]

_EXPORT_CSV_COLUMNS = frozenset(EVENT_CSV_HEADER)


@dataclass
class ExportStats:
    """Counters for one :func:`export` pass.

    ``elapsed`` is measured in seconds, unlike the Go SDK's
    ``time.Duration``; all other fields have the same meaning.
    """

    matched: int = 0
    written: int = 0
    skipped: int = 0
    bytes: int = 0
    errors: int = 0
    elapsed: float = 0.0
    # Scan counters used by ``_scan``. They are intentionally omitted from
    # ``to_dict`` so the public export summary keeps the Go wire shape.
    files: int = 0
    lines: int = 0
    bad_lines: int = 0

    def to_dict(self) -> Dict[str, Any]:
        return {
            "matched": self.matched,
            "written": self.written,
            "skipped": self.skipped,
            "bytes": self.bytes,
            "errors": self.errors,
            "elapsed": self.elapsed,
        }


def _cancel_requested(cancel: Any) -> bool:
    """Return true when a caller cancellation token is set.

    ``cancel`` may be a callable, a ``threading.Event`` or any object exposing
    ``is_set()``, matching the Go SDK's cancel channel convention.
    """
    if cancel is None:
        return False
    if callable(cancel):
        return bool(cancel())
    is_set = getattr(cancel, "is_set", None)
    return bool(is_set()) if callable(is_set) else False


def _normalize_export_format(format: str) -> str:
    # Match EventEncoder/export_file and the CLI: trim and fold case. Keep the
    # historical QueryError type for the source-first Reader.export path.
    name = str(format or "").strip().lower()
    if name in ("", "jsonl", "ndjson", "json"):
        return "jsonl"
    if name in ("json-array", "array", "json-arr"):
        return "json-array"
    if name == "csv":
        return "csv"
    if name == "text":
        return "text"
    if name == "table":
        return "table"
    if name == "logfmt":
        return "logfmt"
    raise QueryError(
        'unknown export format %s '
        '(want "jsonl", "json-array", "csv", "text", "table", or "logfmt")'
        % error_value(format))


def _normalize_csv_columns(columns: Optional[Sequence[str]]) -> Tuple[str, ...]:
    if not columns:
        return tuple(EVENT_CSV_HEADER)
    seen = set()
    out: List[str] = []
    for column in columns:
        if column not in _EXPORT_CSV_COLUMNS:
            raise QueryError(
                "unknown CSV column %s (want %s)"
                % (error_value(column), ", ".join(EVENT_CSV_HEADER)))
        if column in seen:
            raise QueryError("duplicate CSV column %s" % error_value(column))
        seen.add(column)
        out.append(column)
    return tuple(out)


def _sort_maps(value: Any) -> Any:
    """Sort nested object keys like Go's encoding/json map marshaling."""
    if isinstance(value, dict):
        return {key: _sort_maps(value[key]) for key in sorted(value)}
    if isinstance(value, list):
        return [_sort_maps(item) for item in value]
    return value


def _json_chunks(value: Any) -> str:
    """Serialize JSON values, keeping decoded number tokens byte-exact.

    Go decodes ``kv`` numbers as ``json.Number`` and re-emits their original
    spelling (``1e6`` stays ``1e6``, ``1000000.0`` stays ``1000000.0``). The
    ``_RawInt``/``_RawFloat`` wrappers preserve that behavior for export while
    still comparing and behaving like int/float in user code.
    """
    if isinstance(value, _RawInt):
        return value.raw
    if isinstance(value, _RawFloat):
        return value.raw
    if value is True:
        return "true"
    if value is False:
        return "false"
    if value is None:
        return "null"
    if isinstance(value, str):
        return json.dumps(value, ensure_ascii=False)
    if isinstance(value, int):
        return str(value)
    if isinstance(value, float):
        return json.dumps(value, ensure_ascii=False, allow_nan=False)
    if isinstance(value, dict):
        return "{" + ",".join(
            json.dumps(str(key), ensure_ascii=False) + ":" + _json_chunks(item)
            for key, item in value.items()
        ) + "}"
    if isinstance(value, (list, tuple)):
        return "[" + ",".join(_json_chunks(item) for item in value) + "]"
    return json.dumps(str(value), ensure_ascii=False)


def _compact_json(value: Any) -> str:
    """Compact JSON with Go's map-key order and HTML escaping."""
    text = _json_chunks(value)
    # encoding/json escapes HTML-significant characters by default. The
    # characters can only occur inside strings, so replacing them after
    # serialization cannot alter JSON structure.
    return (
        text.replace("&", "\\u0026")
        .replace("<", "\\u003c")
        .replace(">", "\\u003e")
        .replace("\u2028", "\\u2028")
        .replace("\u2029", "\\u2029")
    )


def _wire_timestamp(ts_ns: int) -> str:
    """Render RFC3339Nano exactly like Go's time.RFC3339Nano layout."""
    seconds, nanos = divmod(int(ts_ns), 1_000_000_000)
    base = datetime.fromtimestamp(seconds, timezone.utc).strftime(
        "%Y-%m-%dT%H:%M:%S")
    if nanos == 0:
        return base + "Z"
    return base + "." + ("%09d" % nanos).rstrip("0") + "Z"


def _event_wire(event: Event) -> Dict[str, Any]:
    """Build the exact object Go's Event.MarshalJSON emits for export."""
    out: Dict[str, Any] = {
        "v": event.version,
        "ts": _wire_timestamp(event.ts_ns),
        "ts_ns": event.ts_ns,
        "level": event.level.wire,
        "trace": event.trace,
        "span": event.span,
        "parent": event.parent,
        "event": event.name,
    }
    if event.kv:
        out["kv"] = _sort_maps(event.kv)
    if event.truncated:
        out["trunc"] = True
    return out


def _event_csv_value(column: str, event: Event) -> str:
    if column == "ts":
        return _wire_timestamp(event.ts_ns)
    if column == "ts_ns":
        return str(event.ts_ns)
    if column == "level":
        return event.level.wire
    if column == "event":
        return event.name
    if column == "trace":
        return event.trace
    if column == "span":
        return event.span
    if column == "parent":
        return "" if event.parent_id == 0 else event.parent
    if column == "kv":
        return _compact_json(_sort_maps(event.kv)) if event.kv else "{}"
    return ""


def _csv_quote(field: str) -> str:
    """Quote a CSV field with Go encoding/csv's rules."""
    if field == "":
        return ""
    if field == "\\.":
        return '"\\."'
    if any(ch in field for ch in ',"\r\n') or field[0] in " \t":
        return '"' + field.replace('"', '""') + '"'
    return field


def _csv_row(values: Sequence[str]) -> str:
    return ",".join(_csv_quote(value) for value in values) + "\n"


class _ExportSink:
    """Write bytes to a path file or a caller-owned text/binary stream."""

    def __init__(self, stream: Any) -> None:
        self.stream = stream
        self.bytes = 0
        self._text: Optional[bool] = None

    def write(self, data: bytes) -> int:
        self.bytes += len(data)
        if self._text is None:
            try:
                self.stream.write(data)
                self._text = False
            except TypeError:
                self.stream.write(data.decode("utf-8"))
                self._text = True
        elif self._text:
            self.stream.write(data.decode("utf-8"))
        else:
            self.stream.write(data)
        return len(data)

    def flush(self) -> None:
        flush = getattr(self.stream, "flush", None)
        if flush is not None:
            flush()


def _write_export(
    stream: Any,
    f: QueryFilter,
    format: str,
    gzip_output: bool,
    columns: Optional[Sequence[str]],
    progress: Optional[Callable[[ExportStats], None]],
    cancel: Any = None,
) -> ExportStats:
    started = time.monotonic()
    fmt = _normalize_export_format(format)
    cols = _normalize_csv_columns(columns) if fmt == "csv" else ()
    stats = ExportStats()
    scan_stats = ScanStats()
    sink = _ExportSink(stream)
    writer: Any = sink
    gz: Optional[gzip.GzipFile] = None
    if gzip_output:
        gz = gzip.GzipFile(fileobj=sink, mode="wb", compresslevel=9, mtime=0)
        writer = gz

    def emit(text: str) -> None:
        writer.write(text.encode("utf-8"))

    try:
        if fmt == "json-array":
            emit("[")
        elif fmt == "csv":
            emit(_csv_row(cols))
        elif fmt == "table":
            emit(table_header())
        first = True
        for event in _scan(f, scan_stats):
            if _cancel_requested(cancel):
                raise ExportError("export canceled")
            stats.matched += 1
            if fmt == "jsonl":
                emit(_compact_json(_event_wire(event)) + "\n")
            elif fmt == "json-array":
                if not first:
                    emit(",")
                first = False
                emit(_compact_json(_event_wire(event)))
            elif fmt == "csv":
                emit(_csv_row([_event_csv_value(column, event)
                               for column in cols]))
            elif fmt == "text":
                emit(text_event(event))
            elif fmt == "table":
                emit(table_event(event))
            else:
                emit(logfmt_event(event))
            stats.written += 1
            if progress is not None:
                progress(stats)
        if fmt == "json-array":
            emit("]\n")
        if gz is not None:
            gz.close()
        sink.flush()
        stats.bytes = sink.bytes
        stats.skipped = scan_stats.skipped
        stats.elapsed = time.monotonic() - started
        return stats
    except BaseException:
        stats.errors += 1
        stats.bytes = sink.bytes
        stats.skipped = scan_stats.skipped
        stats.elapsed = time.monotonic() - started
        if gz is not None:
            try:
                gz.close()
            except BaseException:
                pass
        raise


def export(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]",
    dest: Any,
    *,
    format: str = "jsonl",
    gzip: bool = False,
    columns: Optional[Sequence[str]] = None,
    limit: int = 0,
    overwrite: bool = False,
    progress: Optional[Callable[[ExportStats], None]] = None,
    cancel: Any = None,
    **kwargs: Any,
) -> ExportStats:
    """Stream matching events to a path or writable stream.

    ``dest`` may be a path (written atomically through a temporary file) or a
    text/binary stream owned by the caller. ``format`` accepts ``jsonl``,
    ``json-array``, ``csv``, ``text``, ``table`` and ``logfmt``;
    ``gzip=True`` compresses the output. The
    result set is never materialized, so memory stays bounded by the scanner
    and encoder.
    """
    qf = _coerce_filter(f, kwargs)
    if limit > 0:
        qf.limit = limit
    if _cancel_requested(cancel):
        raise ExportError("export canceled")
    if isinstance(dest, (str, os.PathLike)):
        path = os.fspath(dest)
        if not path:
            raise QueryError("export path must not be empty")
        if not overwrite and os.path.exists(path):
            raise FileExistsError(
                "%s exists (set overwrite=True to replace it)" % (path,))
        directory = os.path.dirname(os.path.abspath(path))
        os.makedirs(directory, exist_ok=True)
        fd, tmp_path = tempfile.mkstemp(
            prefix="." + os.path.basename(path) + ".tmp-", dir=directory)
        try:
            with os.fdopen(fd, "wb") as stream:
                stats = _write_export(
                    stream, qf, format, gzip, columns, progress, cancel)
        except BaseException:
            try:
                os.unlink(tmp_path)
            except FileNotFoundError:
                pass
            raise
        os.replace(tmp_path, path)
        return stats
    return _write_export(dest, qf, format, gzip, columns, progress, cancel)


class Reader:
    """Read-side handle bound to a segment directory (and optional files)."""

    def __init__(
        self,
        dir: "Union[str, os.PathLike[str]]" = "",
        files: Sequence[Union[str, "os.PathLike[str]"]] = (),
        *,
        require_dir: bool = False,
    ) -> None:
        self.dir = os.fspath(dir) if dir else ""
        self._files = tuple(os.fspath(p) for p in (files or ()))
        self.require_dir = require_dir

    def filter(self, **kwargs: Any) -> QueryFilter:
        values: Dict[str, Any] = {
            "dir": self.dir,
            "files": self._files,
            "require_dir": self.require_dir,
        }
        values.update(kwargs)
        return QueryFilter(**values)

    def files(self) -> List[str]:
        """Return the segment files this reader would scan."""
        return select_files(self.filter())

    def segments(self) -> List[str]:
        """Alias for :meth:`files`."""
        return self.files()

    def build_index(self, **kwargs: Any) -> Any:
        """Build a :class:`SegmentIndex` for this reader's selection.

        Mirrors Go ``Runtime.BuildIndex``: it only reads segments and does not
        write the cache. Call ``index.save(path)`` or use ``tracekit index`` to
        persist it.
        """
        from ._index import build_segment_index

        return build_segment_index(self.filter(**kwargs))

    def load_index(self, path: str) -> Any:
        """Load a cache written by ``SegmentIndex.save`` or ``tracekit index``."""
        from ._index import load_segment_index

        return load_segment_index(path)

    def check_index(self, index: Any, **kwargs: Any) -> Any:
        """Check ``index`` against this reader's selection.

        Mirrors Go ``Runtime.CheckIndex``: returns an ``IndexCheck`` and never
        modifies the cache or the segments.
        """
        return index.check(self.filter(**kwargs))

    def export_file(
        self,
        path: str,
        *,
        format: str = "jsonl",
        gzip: bool = False,
        columns: Optional[Sequence[str]] = None,
        limit: int = 0,
        overwrite: bool = False,
        on_progress: Optional[Any] = None,
        cancel: Optional[Any] = None,
        **filter_kwargs: Any,
    ) -> Any:
        """Write a streaming export to ``path`` atomically.

        Refuses to replace an existing path unless ``overwrite=True``, matching
        Go ``Runtime.ExportFile``.
        """
        from ._export import export_file

        return export_file(
            path,
            self.filter(**filter_kwargs),
            format=format,
            gzip=gzip,
            columns=columns,
            limit=limit,
            overwrite=overwrite,
            on_progress=on_progress,
            cancel=cancel,
        )

    def scan(self, **kwargs: Any) -> Iterator[Event]:
        return scan(self.filter(**kwargs))

    def scan_with_stats(self, **kwargs: Any) -> Tuple[Iterator[Event], ScanStats]:
        """Stream matching events plus counters updated as the iterator runs."""
        return scan_with_stats(self.filter(**kwargs))

    def query(self, **kwargs: Any) -> List[Event]:
        return query(self.filter(**kwargs))

    def query_with_stats(self, **kwargs: Any) -> Tuple[List[Event], ScanStats]:
        """Return matching events and counters from that scan pass."""
        return query_with_stats(self.filter(**kwargs))

    def events(self, **kwargs: Any) -> List[Event]:
        """Alias for :meth:`query`; reads more naturally in scripts."""
        return self.query(**kwargs)

    def __call__(self, **kwargs: Any) -> List[Event]:
        return self.query(**kwargs)

    def __iter__(self) -> Iterator[Event]:
        """Iterate all matching events, equivalent to ``reader.scan()``."""
        return self.scan()

    def count(self, **kwargs: Any) -> int:
        total = 0
        for _ in self.scan(**kwargs):
            total += 1
        return total

    def export(
        self,
        dest: Any,
        *,
        format: str = "jsonl",
        gzip: bool = False,
        columns: Optional[Sequence[str]] = None,
        limit: int = 0,
        overwrite: bool = False,
        progress: Optional[Callable[[ExportStats], None]] = None,
        on_progress: Optional[Callable[[ExportStats], None]] = None,
        cancel: Any = None,
        **kwargs: Any,
    ) -> ExportStats:
        """Stream this reader's matching events to *dest*.

        The filter keywords are the same as :meth:`scan`; ``dest`` may be a
        path or a writable stream. See :func:`export` for format and safety
        semantics. ``on_progress`` is an alias for ``progress`` so the
        Go-shaped ``ExportOptions`` spelling also works here.
        """
        if progress is None:
            progress = on_progress
        return export(
            self.filter(**kwargs), dest, format=format, gzip=gzip,
            columns=columns, limit=limit, overwrite=overwrite,
            progress=progress, cancel=cancel)

    def aggregate(self, mode: AggMode = "avg", field: str = "dur", **kwargs: Any) -> "AggResult":
        return aggregate(self.filter(**kwargs), mode=mode, field=field)

    def aggregate_groups(
        self, mode: AggMode = "count", field: str = "dur",
        group_by: str = "event", top: int = 0, **kwargs: Any,
    ) -> "List[AggResult]":
        return aggregate_groups(
            self.filter(**kwargs), mode=mode, field=field,
            group_by=group_by, top=top)


@dataclass
class AggResult:
    """Result of ``count``/``sum``/``avg``/percentiles (``p50``/``p90``/``p95``/``p99``).

    ``group_by`` and ``group`` are empty for ungrouped aggregates and are
    omitted from ``to_dict``/JSON so the wire shape stays backward compatible.
    """

    agg: str
    field: str
    group_by: str = ""
    group: str = ""
    events: int = 0
    samples: int = 0
    skipped: int = 0
    value: float = 0.0

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {"agg": self.agg, "field": self.field}
        if self.group_by:
            out["group_by"] = self.group_by
            out["group"] = self.group
        out.update({
            "events": self.events,
            "samples": self.samples,
            "skipped": self.skipped,
            "value": self.value,
        })
        return out

    def to_json(self) -> str:
        return json.dumps(self.to_dict(), ensure_ascii=False, separators=(",", ":"))

    def to_csv_row(self) -> List[str]:
        return [
            self.agg,
            self.field,
            self.group_by,
            self.group,
            _format_number(self.value),
            str(self.events),
            str(self.samples),
            str(self.skipped),
        ]


AGG_CSV_HEADER = [
    "agg", "field", "group_by", "group", "value", "events", "samples", "skipped",
]


def agg_results_to_csv(results: Sequence[AggResult]) -> str:
    """Render aggregate rows as CSV, matching ``tracekit query --format csv``."""
    import csv
    import io

    buf = io.StringIO()
    writer = csv.writer(buf, lineterminator="\n")
    writer.writerow(AGG_CSV_HEADER)
    for result in results:
        writer.writerow(result.to_csv_row())
    return buf.getvalue()


def _format_number(value: float) -> str:
    if not math.isfinite(value):
        return "0"
    if value == int(value):
        return str(int(value))
    text = repr(float(value))
    if "e" in text or "E" in text:
        # Go formats with 'f' (never exponent); expand small magnitudes.
        text = format(value, ".17f").rstrip("0").rstrip(".")
    return text


_AGG_PERCENTILES = {"p50": 0.50, "p90": 0.90, "p95": 0.95, "p99": 0.99}
_AGG_MODES = ("count", "sum", "avg") + tuple(_AGG_PERCENTILES)


def _validate_aggregate(mode: str, field: str) -> str:
    if mode not in _AGG_MODES:
        raise QueryError(
            'unknown agg %s (want "count", "sum", "avg", "p50", "p90", '
            '"p95", or "p99")' % error_value(mode))
    if mode == "count":
        return ""
    if not field:
        raise QueryError(
            "agg field must not be empty (for durations use field='dur')")
    return field


def aggregate(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    mode: AggMode = "avg",
    field: str = "dur",
    **kwargs: Any,
) -> AggResult:
    """Aggregate one numeric kv field with ``sum``, ``avg`` or a percentile
    (``p50``/``p90``/``p95``/``p99``), or count matching events with ``count``."""
    field = _validate_aggregate(mode, field)
    result = AggResult(agg=mode, field=field)
    total = 0.0
    values: List[float] = []
    for event in scan(_coerce_filter(f, kwargs)):
        result.events += 1
        if mode == "count":
            result.samples += 1
            continue
        if field not in event.kv:
            result.skipped += 1
            continue
        number = _parse_kv_number(event.kv[field])
        if number is None or not math.isfinite(number):
            result.skipped += 1
            continue
        result.samples += 1
        total += number
        if mode in _AGG_PERCENTILES:
            values.append(number)
    if mode == "count":
        result.value = float(result.events)
    elif mode == "sum":
        result.value = total
    elif mode == "avg":
        result.value = total / result.samples if result.samples else 0.0
    else:
        result.value = _nearest_rank(values, _AGG_PERCENTILES[mode])
    return result


def aggregate_groups(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    mode: AggMode = "count",
    field: str = "dur",
    group_by: str = "event",
    top: int = 0,
    **kwargs: Any,
) -> List[AggResult]:
    """Aggregate per group, mirroring ``tracekit query --agg ... --group-by``.

    ``group_by`` accepts ``level``, ``event``, ``trace``, ``span``, ``parent``
    or ``kv:KEY``. Rows are sorted by value descending then group key ascending;
    ``top`` > 0 keeps only the leading rows.
    """
    field = _validate_aggregate(mode, field)
    group_by = _normalize_group_by(group_by)
    if top < 0:
        raise QueryError("top must be >= 0 (0 means all groups)")
    groups: Dict[str, AggResult] = {}
    sums: Dict[str, float] = {}
    values: Dict[str, List[float]] = {}
    for event in scan(_coerce_filter(f, kwargs)):
        key = _group_key(event, group_by)
        result = groups.get(key)
        if result is None:
            result = AggResult(agg=mode, field=field, group_by=group_by, group=key)
            groups[key] = result
            sums[key] = 0.0
            values[key] = []
        result.events += 1
        if mode == "count":
            result.samples += 1
            continue
        if field not in event.kv:
            result.skipped += 1
            continue
        number = _parse_kv_number(event.kv[field])
        if number is None or not math.isfinite(number):
            result.skipped += 1
            continue
        result.samples += 1
        sums[key] += number
        if mode in _AGG_PERCENTILES:
            values[key].append(number)
    results = list(groups.values())
    for result in results:
        key = result.group
        if mode == "count":
            result.value = float(result.events)
        elif mode == "sum":
            result.value = sums[key]
        elif mode == "avg":
            result.value = (sums[key] / result.samples) if result.samples else 0.0
        else:
            result.value = _nearest_rank(
                values[key], _AGG_PERCENTILES[mode])
    results.sort(key=lambda r: (-r.value, r.group))
    if top > 0:
        results = results[:top]
    return results


def _normalize_group_by(group_by: str) -> str:
    group_by = (group_by or "").strip()
    if not group_by:
        raise QueryError(
            "group_by must not be empty "
            "(want level|event|trace|span|parent|kv:KEY)")
    if group_by in ("level", "event", "trace", "span", "parent"):
        return group_by
    if group_by.startswith("kv:"):
        key = group_by[3:].strip()
        if not key:
            raise QueryError(
                "group_by %s: missing kv field name (want kv:KEY)"
                % error_value(group_by))
        return "kv:" + key
    raise QueryError(
        "group_by: unknown %s "
        "(want level|event|trace|span|parent|kv:KEY)"
        % error_value(group_by))


def _group_key(event: Event, group_by: str) -> str:
    if group_by == "level":
        return event.level.wire
    if group_by == "event":
        return event.name
    if group_by == "trace":
        return event.trace
    if group_by == "span":
        return event.span
    if group_by == "parent":
        return event.parent
    key = group_by[3:]
    if key not in event.kv:
        return "(missing)"
    return _format_kv_value(event.kv[key])


def _format_kv_value(value: Any) -> str:
    """Render a group key exactly like Go ``internal/agg.FormatValue``.

    This is shared with the text/table/logfmt renderers so ``kv:KEY`` group
    keys keep raw JSON number tokens (``1e6`` stays ``1e6``), format programmatic
    floats with Go's ``FormatFloat('g', -1, 64)``, quote ambiguous strings with
    Go ``strconv.Quote`` rules, and sort/HTML-escape composite values like
    ``encoding/json``.
    """
    return format_kv_value(value)


def _nearest_rank(values: List[float], percentile: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    rank = int(math.ceil(percentile * len(ordered)))
    rank = min(max(rank, 1), len(ordered))
    return ordered[rank - 1]
