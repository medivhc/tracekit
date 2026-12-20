"""Wire schema shared by the Python embed SDK.

The on-disk format is the NDJSON event schema written by the Go tracer:

    {"v":1,"ts":"...","ts_ns":...,"level":"info","trace":"0x...",
     "span":"0x...","parent":"0x...","event":"module.action","kv":{...}}

Keeping this module dependency-free makes it safe to vendor into a service.
"""

from __future__ import annotations

import json
import math
import random
import time
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from enum import IntEnum
from typing import Any, Dict, Iterable, List, Optional, Tuple, Union

# Runtime slot limits mirrored from the Go tracer's ring.go. Event names and
# the compact JSON kv object body are capped at emit time; records over either
# budget carry the additive trunc_name / trunc_kv markers.
MAX_EVENT_NAME_BYTES = 48
MAX_KV_BYTES = 256


class Level(IntEnum):
    """Severity levels, ordered like the Go tracer."""

    TRACE = 0
    DEBUG = 1
    INFO = 2
    WARN = 3
    ERROR = 4
    FATAL = 5

    @property
    def wire(self) -> str:
        return _LEVEL_NAMES[int(self)]


_LEVEL_NAMES: Tuple[str, ...] = ("trace", "debug", "info", "warn", "error", "fatal")


def try_parse_level(value: "Level | str | int | None") -> Optional[Level]:
    """Parse a level name or number, returning None when invalid."""
    if value is None or value == "":
        return None
    if isinstance(value, Level):
        return value
    if isinstance(value, int):
        try:
            return Level(value)
        except ValueError:
            return None
    name = str(value).strip().lower()
    aliases = {"warning": "warn", "err": "error", "critical": "fatal", "crit": "fatal"}
    name = aliases.get(name, name)
    try:
        return Level(_LEVEL_NAMES.index(name))
    except ValueError:
        return None


def parse_level(value: "Level | str | int | None", default: Level = Level.TRACE) -> Level:
    """Parse a level name or number. Invalid values return *default*."""
    parsed = try_parse_level(value)
    return default if parsed is None else parsed


@dataclass(frozen=True)
class Field:
    """One structured key/value pair."""

    key: str
    value: Any


def Str(key: str, value: str) -> Field:
    return Field(key, value)


def Int(key: str, value: int) -> Field:
    return Field(key, int(value))


def Uint(key: str, value: int) -> Field:
    return Field(key, int(value))


def Bool(key: str, value: bool) -> Field:
    return Field(key, bool(value))


def Float(key: str, value: float) -> Field:
    return Field(key, float(value))


def Dur(key: str, value: Union[float, timedelta]) -> Field:
    """Build a duration field from seconds (float) or ``datetime.timedelta``.

    The wire format stores durations as integer nanoseconds, matching
    tracekit.Dur in Go.
    """
    if hasattr(value, "total_seconds"):
        seconds = value.total_seconds()
    else:
        seconds = float(value)
    return Field(key, int(round(seconds * 1_000_000_000)))


@dataclass
class Span:
    """Identifies a unit of work; and is safe to pass across threads."""

    trace_id: int
    id: int
    parent_id: int = 0
    start_ns: int = 0

    def is_zero(self) -> bool:
        return self.id == 0


def wire_id(value: int) -> str:
    """Render an id as decimal zero or 0x-prefixed lowercase hex."""
    if not value:
        return "0"
    return "0x%x" % (value & 0xFFFFFFFFFFFFFFFF)


def now_ns() -> int:
    return time.time_ns()


def rfc3339_ns(ns: int) -> str:
    """Format Unix nanoseconds as RFC3339 with a 9-digit fraction."""
    seconds, nanos = divmod(int(ns), 1_000_000_000)
    dt = datetime.fromtimestamp(seconds, timezone.utc)
    return dt.strftime("%Y-%m-%dT%H:%M:%S") + ".%09dZ" % nanos


def new_id(rng: random.Random) -> int:
    value = rng.getrandbits(64)
    return value or 1


def _jsonable(value: Any) -> Any:
    if isinstance(value, bool) or isinstance(value, (int, str)):
        return value
    if isinstance(value, float):
        return value if math.isfinite(value) else str(value)
    if value is None:
        return None
    return str(value)


def _truncate_event_name(event: str) -> Tuple[str, bool]:
    """Cap an event name at MAX_EVENT_NAME_BYTES without splitting UTF-8."""
    if not isinstance(event, str):
        return event, False
    raw = event.encode("utf-8")
    if len(raw) <= MAX_EVENT_NAME_BYTES:
        return event, False
    # Go slices by raw byte; Python drops any incomplete trailing rune so the
    # emitted NDJSON always remains valid UTF-8.
    return raw[:MAX_EVENT_NAME_BYTES].decode("utf-8", "ignore"), True


def _encode_event_line(
    span: Span, level: Level, event: str, fields: Iterable[Field]
) -> Tuple[str, bool, bool]:
    """Encode one event and report (kv_truncated, name_truncated)."""
    ns = now_ns()
    kv: Dict[str, Any] = {}
    for field in fields:
        kv[field.key] = _jsonable(field.value)

    kept: Dict[str, Any] = {}
    used = 0
    kv_truncated = False
    for key, value in kv.items():
        key_json = json.dumps(key, ensure_ascii=False, separators=(",", ":"))
        value_json = json.dumps(value, ensure_ascii=False, separators=(",", ":"))
        chunk = key_json + ":" + value_json
        added = len(chunk.encode("utf-8")) + (1 if kept else 0)
        if used + added > MAX_KV_BYTES:
            # Fields are appended in order; roll back the field that would
            # not fit and stop instead of splitting the pair.
            kv_truncated = True
            break
        kept[key] = value
        used += added

    name, name_truncated = _truncate_event_name(event)
    payload: Dict[str, Any] = {
        "v": 1,
        "ts": rfc3339_ns(ns),
        "ts_ns": ns,
        "level": level.wire,
        "trace": wire_id(span.trace_id),
        "span": wire_id(span.id),
        "parent": wire_id(span.parent_id),
        "event": name,
        "kv": kept,
    }
    if kv_truncated:
        payload["trunc_kv"] = True
    if name_truncated:
        payload["trunc_name"] = True
    line = json.dumps(payload, ensure_ascii=False, separators=(",", ":"))
    return line, kv_truncated, name_truncated


def encode_event(span: Span, level: Level, event: str, fields: Iterable[Field]) -> str:
    """Render one event as a compact NDJSON line (without the newline).

    Event names over 48 UTF-8 bytes are clipped and marked with
    ``trunc_name``; kv fields are appended in order up to 256 encoded bytes,
    dropping the first overflowing field and every later field with
    ``trunc_kv``. Clipping matches the Go writer's runtime budget.
    """
    return _encode_event_line(span, level, event, fields)[0]


def decode_events(lines: Iterable[str]) -> List[Dict[str, Any]]:
    """Decode NDJSON lines, skipping blank and malformed ones."""
    out: List[Dict[str, Any]] = []
    for line in lines:
        line = line.strip()
        if not line:
            continue
        try:
            out.append(json.loads(line))
        except ValueError:
            continue
    return out
