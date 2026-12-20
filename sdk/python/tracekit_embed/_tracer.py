"""Threaded, dependency-free Python implementation of the tracekit embed SDK.

The writer mirrors the Go tracer's two-tier design at a smaller scale: a
bounded in-memory ring (dropping oldest when full) plus a background writer
that appends NDJSON segments. Both languages produce compatible files, so a
Python service can be queried with the same ``tracekit`` CLI.
"""

from __future__ import annotations

import contextvars
import glob
import json
import os
import random
import re
import threading
import time
from collections import deque
from contextlib import contextmanager
from dataclasses import dataclass
from datetime import timedelta
from types import TracebackType
from typing import (
    Any,
    Deque,
    Dict,
    Iterable,
    Iterator,
    List,
    Optional,
    Tuple,
    Type,
)

from ._errors import ErrClosed, ErrInvalidConfig, error_value

# AggResult/Event/ExportStats/Reader are imported at runtime (not only under
# TYPE_CHECKING) so typing.get_type_hints() resolves Tracer return annotations
# on Python 3.11+.
from ._read import (  # noqa: F401
    AggMode,
    AggResult,
    Event,
    ExportStats,
    Reader,
    ScanStats,
)
from ._schema import (
    Bool,
    Dur,
    Field,
    Float,
    Int,
    Level,
    Span,
    Str,
    _encode_event_line,
    new_id,
    now_ns,
    try_parse_level,
)

DEFAULT_CAPACITY = 65536
DEFAULT_SEGMENT_BYTES = 8 << 20
DEFAULT_FLUSH_INTERVAL = 0.1
VERSION = "0.5.0"


@dataclass
class Config:
    """Tracer configuration. ``dir`` empty means memory-only."""

    dir: str = ""
    capacity: int = DEFAULT_CAPACITY
    segment_bytes: int = DEFAULT_SEGMENT_BYTES
    flush_interval: float = DEFAULT_FLUSH_INTERVAL
    min_level: Level = Level.TRACE
    service: str = "service"
    disabled: bool = False

    @classmethod
    def from_env(
        cls,
        prefix: str = "TRACEKIT",
        service: Optional[str] = None,
        **overrides: Any,
    ) -> "Config":
        """Build a configuration from ``<PREFIX>_TRACE*`` variables.

        Mirrors sdk/go/tracekitx.InitFromEnv:

            <PREFIX>_TRACE=off
            <PREFIX>_TRACE_DIR / <PREFIX>_TRACE_PATH
            <PREFIX>_TRACE_LEVEL
            <PREFIX>_TRACE_CAPACITY
            <PREFIX>_TRACE_SEGMENT_BYTES
            <PREFIX>_TRACE_FLUSH (seconds or Go-style duration such as 100ms)
            <PREFIX>_TRACE_SERVICE
        """
        env_prefix = (prefix or "TRACEKIT").strip().upper().rstrip("_")

        def get(suffix: str) -> str:
            return str(os.environ.get(env_prefix + suffix, "")).strip()

        cfg = cls()
        cfg.min_level = Level.INFO
        cfg.service = service or get("_TRACE_SERVICE") or "service"
        raw_off = get("_TRACE").lower()
        cfg.disabled = raw_off in ("off", "0", "false", "no", "disabled")
        if get("_TRACE_DIR"):
            cfg.dir = get("_TRACE_DIR")
        elif get("_TRACE_PATH"):
            cfg.dir = _resolve_dir(get("_TRACE_PATH"))
        else:
            cfg.dir = "./out"
        if cfg.dir == "-":
            cfg.dir = ""
        if get("_TRACE_LEVEL"):
            level = try_parse_level(get("_TRACE_LEVEL"))
            if level is None:
                raise ErrInvalidConfig(
                    "invalid %s_TRACE_LEVEL %s "
                    "(want trace|debug|info|warn|error|fatal)"
                    % (env_prefix, error_value(get("_TRACE_LEVEL")))
                )
            cfg.min_level = level
        if get("_TRACE_CAPACITY"):
            cfg.capacity = _parse_nonnegative_int(
                get("_TRACE_CAPACITY"), env_prefix + "_TRACE_CAPACITY")
        if get("_TRACE_SEGMENT_BYTES"):
            cfg.segment_bytes = _parse_nonnegative_int(
                get("_TRACE_SEGMENT_BYTES"), env_prefix + "_TRACE_SEGMENT_BYTES")
        if get("_TRACE_FLUSH"):
            raw = get("_TRACE_FLUSH")
            try:
                cfg.flush_interval = parse_duration(raw)
            except (TypeError, ValueError) as exc:
                raise ErrInvalidConfig(
                    "invalid %s_TRACE_FLUSH %s (want seconds or a duration such as 100ms)"
                    % (env_prefix, error_value(raw))) from exc
            if cfg.flush_interval <= 0:
                raise ErrInvalidConfig(
                    "invalid %s_TRACE_FLUSH %s (want a positive duration)"
                    % (env_prefix, error_value(raw)))
        for key, value in overrides.items():
            if value is not None:
                setattr(cfg, key, value)
        return cfg


def _parse_nonnegative_int(raw: str, name: str) -> int:
    try:
        value = int(raw)
    except ValueError:
        raise ErrInvalidConfig(
            "invalid %s %s (want an integer >= 0; 0 selects the default)"
            % (name, error_value(raw)))
    if value < 0:
        raise ErrInvalidConfig(
            "invalid %s %s (want an integer >= 0; 0 selects the default)"
            % (name, error_value(raw)))
    return value


_DURATION_UNITS = {
    "ns": 1e-9,
    "us": 1e-6,
    "µs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}
# Longest unit first so "ms" wins over "m" at the same position.
_DURATION_RE = re.compile(r"(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)")


def parse_duration(value: "str | float | int") -> float:
    """Parse seconds or a Go-style duration (``100ms``, ``1.5s``, ``1h30m``).

    Bare numbers are seconds (the Python SDK's historical spelling); a string
    with unit suffixes accepts compound forms such as ``1h30m`` and ``1m30s``
    to match ``time.ParseDuration`` used by the Go tracer and CLI.

    >>> parse_duration("100ms")
    0.1
    >>> parse_duration(2)
    2.0
    """
    if isinstance(value, (int, float)):
        return float(value)
    text = str(value).strip().lower()
    if not text:
        raise ValueError(
            "empty duration (want seconds or a duration such as 100ms)")
    try:
        return float(text)
    except ValueError:
        pass
    sign = 1.0
    if text[0] in "+-":
        if text[0] == "-":
            sign = -1.0
        text = text[1:]
    if not text:
        raise ValueError(
            "invalid duration %s (want a duration such as 100ms or 1h30m)"
            % error_value(value))
    total = 0.0
    index = 0
    while index < len(text):
        match = _DURATION_RE.match(text, index)
        if match is None:
            raise ValueError(
                "invalid duration %s (want a duration such as 100ms or 1h30m)"
                % error_value(value))
        total += float(match.group(1)) * _DURATION_UNITS[match.group(2)]
        index = match.end()
    return sign * total


def _resolve_dir(path: str) -> str:
    if path == "-":
        return ""
    if os.path.isdir(path) or os.path.splitext(path)[1] == "":
        return path
    return os.path.dirname(path) or "."


@dataclass
class Stats:
    capacity: int = 0
    emitted: int = 0
    dropped: int = 0
    written: int = 0
    write_errors: int = 0
    segments: int = 0
    ring_len: int = 0
    persist: bool = False
    rejected: int = 0
    closed: bool = False
    last_error: Optional[BaseException] = None
    truncated: int = 0


class _Ring:
    """Bounded queue with condition-variable handoff to the writer."""

    def __init__(self, capacity: int) -> None:
        self.capacity = max(1, capacity)
        self.items: Deque[str] = deque()
        self.cond = threading.Condition()
        self.closing = False
        self.busy = False

    def append(self, line: str) -> bool:
        with self.cond:
            if len(self.items) >= self.capacity:
                self.items.popleft()
                dropped = True
            else:
                dropped = False
            self.items.append(line)
            self.cond.notify_all()
            return dropped

    def wait_batch(self, timeout: float) -> Tuple[List[str], bool]:
        with self.cond:
            if not self.items and not self.closing:
                self.cond.wait(timeout)
            batch = list(self.items)
            self.items.clear()
            return batch, self.closing

    def mark_busy(self, busy: bool) -> None:
        with self.cond:
            self.busy = busy
            self.cond.notify_all()

    def close(self) -> None:
        with self.cond:
            self.closing = True
            self.cond.notify_all()

    def wait_idle(self, timeout: float) -> bool:
        deadline = time.monotonic() + timeout
        with self.cond:
            self.cond.notify_all()
            while self.items or self.busy:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    return False
                self.cond.wait(remaining)
            return True

    def snapshot(self) -> List[str]:
        with self.cond:
            return list(self.items)


class _Sink:
    """Appends NDJSON lines to rotating segment files."""

    def __init__(self, directory: str, segment_bytes: int) -> None:
        self.dir = directory
        self.segment_bytes = segment_bytes or DEFAULT_SEGMENT_BYTES
        self._mu = threading.Lock()
        self._file = None
        self._seg_bytes = 0
        self._seq = 0
        self._start_ns = 0
        self.written = 0
        self.write_errors = 0
        self.segments = 0
        self.last_error: Optional[BaseException] = None
        os.makedirs(directory, exist_ok=True)

    def _open_locked(self) -> None:
        if self._file is not None:
            return
        self._start_ns = time.time_ns()
        self._seg_bytes = 0
        self._seq += 1
        name = "tracekit-%020d-%06d.ndjson" % (self._start_ns, self._seq)
        self._file = open(os.path.join(self.dir, name), "w", encoding="utf-8", newline="\n")
        self.segments += 1

    def _close_locked(self) -> None:
        if self._file is not None:
            try:
                self._file.flush()
                self._file.close()
            finally:
                self._file = None

    def write(self, lines: Iterable[str]) -> None:
        with self._mu:
            lines = list(lines)
            written_before = self.written
            try:
                self._open_locked()
                for line in lines:
                    raw = line + "\n"
                    size = len(raw.encode("utf-8"))
                    if self._seg_bytes > 0 and self._seg_bytes + size > self.segment_bytes:
                        self._close_locked()
                        self._open_locked()
                    if self._file is None:
                        raise RuntimeError("segment file is not open")
                    self._file.write(raw)
                    self._seg_bytes += size
                    self.written += 1
                self._file.flush()
            except BaseException as exc:  # keep the emit path non-fatal
                self.write_errors += max(1, len(lines) - (self.written - written_before))
                self.last_error = exc
                self._close_locked()

    def flush(self) -> None:
        with self._mu:
            if self._file is not None:
                try:
                    self._file.flush()
                except BaseException as exc:
                    self.write_errors += 1
                    self.last_error = exc

    def close(self) -> None:
        with self._mu:
            self._close_locked()


class _Writer(threading.Thread):
    def __init__(self, ring: _Ring, sink: _Sink, interval: float) -> None:
        super().__init__(name="tracekit-writer", daemon=True)
        self.ring = ring
        self.sink = sink
        self.interval = max(0.001, interval)

    def run(self) -> None:
        while True:
            batch, closing = self.ring.wait_batch(self.interval)
            if batch:
                self.ring.mark_busy(True)
                try:
                    self.sink.write(batch)
                finally:
                    self.ring.mark_busy(False)
            if closing and not batch:
                break
        self.sink.flush()


_current_span: "contextvars.ContextVar[Optional[Span]]" = contextvars.ContextVar(
    "tracekit_span", default=None
)


class Tracer:
    """Process tracer. ``emit`` is safe to call from multiple threads."""

    def __init__(self, config: Optional[Config] = None) -> None:
        self.config = config or Config()
        self._validate_config()
        self._enabled = not self.config.disabled
        self._rng = random.Random()
        self._rng_lock = threading.Lock()
        self._stats_lock = threading.Lock()
        self._close_lock = threading.Lock()
        self._closed = False
        self._closing = False
        self._emitted = 0
        self._dropped = 0
        self._rejected = 0
        self._truncated = 0
        self._root = Span(0, 0, 0, now_ns())
        self._ring: Optional[_Ring] = None
        self._sink: Optional[_Sink] = None
        self._writer: Optional[_Writer] = None
        self._dir = "" if self.config.dir in ("", "-") else self.config.dir
        self._service = (self.config.service or "service").strip() or "service"

        if not self._enabled:
            return

        capacity = self.config.capacity or DEFAULT_CAPACITY
        self._ring = _Ring(capacity)
        if self._dir:
            if os.path.exists(self._dir) and not os.path.isdir(self._dir):
                raise ErrInvalidConfig(
                    "tracekit_embed: invalid config: Config.dir %r is not a "
                    "directory (pass a directory; use Reader(files=[...]) "
                    "for a single segment)" % (self._dir,))
            self._sink = _Sink(self._dir, self.config.segment_bytes)
            self._writer = _Writer(
                self._ring,
                self._sink,
                self.config.flush_interval or DEFAULT_FLUSH_INTERVAL,
            )
            self._writer.start()
        self._root = Span(self._new_id(), self._new_id(), 0, now_ns())
        # Match Go SDK Init: the process root span starts before trace.start.
        self.emit_span(self._root, Level.INFO, "span.start", name=self._service)
        self.emit_root(
            Level.INFO,
            "trace.start",
            service=self._service,
            dir=self._dir,
            persist=bool(self._dir),
            sdk="python",
            version=VERSION,
        )

    def _validate_config(self) -> None:
        raw_level = self.config.min_level
        level = Level.TRACE if raw_level is None or raw_level == "" else try_parse_level(raw_level)
        if level is None:
            raise ErrInvalidConfig(
                "tracekit_embed: invalid config: Config.min_level %s is not a "
                "valid level (want trace|debug|info|warn|error|fatal)"
                % error_value(raw_level))
        self.config.min_level = level
        if self.config.capacity < 0:
            raise ErrInvalidConfig(
                "tracekit_embed: invalid config: Config.capacity must be >= 0 "
                "(0 selects the default %d), got %s"
                % (DEFAULT_CAPACITY, error_value(self.config.capacity)))
        if self.config.segment_bytes < 0:
            raise ErrInvalidConfig(
                "tracekit_embed: invalid config: Config.segment_bytes must be "
                ">= 0 (0 selects the default %d), got %s"
                % (DEFAULT_SEGMENT_BYTES, error_value(self.config.segment_bytes)))
        if self.config.flush_interval < 0:
            raise ErrInvalidConfig(
                "tracekit_embed: invalid config: Config.flush_interval must be "
                ">= 0 (0 selects the default %gs), got %s"
                % (DEFAULT_FLUSH_INTERVAL, self.config.flush_interval))

    # -- identity ---------------------------------------------------------

    def _new_id(self) -> int:
        with self._rng_lock:
            return new_id(self._rng)

    def new_span(self, parent: Optional[Span] = None) -> Span:
        """Create a span value without emitting anything or touching context."""
        if not self.enabled:
            return Span(0, 0, 0)
        if parent is None or parent.is_zero():
            parent = Span(0, 0, 0)
        trace_id = parent.trace_id or self._new_id()
        parent_id = parent.id
        return Span(trace_id, self._new_id(), parent_id, now_ns())

    def child(self, parent: Span, name: str) -> Span:
        """Create a child span. A zero parent uses the process root span."""
        if not self.enabled:
            return Span(0, 0, 0)
        if parent is None or parent.is_zero():
            parent = self._root
        span = self.new_span(parent)
        self.emit_span(span, Level.INFO, "span.start", name=name)
        return span

    @contextmanager
    def span(self, name: str, parent: Optional[Span] = None) -> Iterator[Span]:
        """Context manager that starts a span and emits span.start/end."""
        if not self.enabled:
            yield Span(0, 0, 0)
            return
        base = parent if parent is not None else _current_span.get()
        span = self.new_span(base)
        token = _current_span.set(span)
        self.emit_span(span, Level.INFO, "span.start", name=name)
        start = span.start_ns or now_ns()
        try:
            yield span
        finally:
            self.emit_span(span, Level.INFO, "span.end",
                           Dur("dur", (now_ns() - start) / 1e9))
            _current_span.reset(token)

    # -- emit -------------------------------------------------------------

    @property
    def enabled(self) -> bool:
        return self._enabled and not self._closed and not self._closing

    @property
    def root(self) -> Span:
        return self._root

    @property
    def service(self) -> str:
        return self._service

    @property
    def closed(self) -> bool:
        return self._closed

    @property
    def dir(self) -> str:
        return self._dir if self._enabled else ""

    @property
    def last_error(self) -> Optional[BaseException]:
        """Last background write error, or ``None`` when writes are healthy."""
        if self._sink is None:
            return None
        return self._sink.last_error

    @staticmethod
    def _emit_level(level: "Level | int | str") -> Level:
        """Validate an emit level instead of silently downgrading typos."""
        if level is None or level == "":
            return Level.INFO
        parsed = try_parse_level(level)
        if parsed is None:
            raise ValueError(
                "tracekit_embed: invalid level %s "
                "(want trace|debug|info|warn|error|fatal)"
                % error_value(level))
        return parsed

    def _append(self, span: Span, level: Level, event: str,
                fields: Iterable[Any]) -> None:
        if not self._enabled:
            return
        if int(level) < int(self.config.min_level):
            return
        if self._closed or self._closing:
            with self._stats_lock:
                self._rejected += 1
            return
        if not isinstance(event, str) or not event:
            raise ValueError(
                "tracekit_embed: event name must be a non-empty string, got "
                "%s: %s (use 'module.action', for example 'queue.enqueue')"
                % (type(event).__name__, error_value(event)))
        prepared = []
        seen = set()
        for item in fields:
            if item is None:
                continue
            if not isinstance(item, Field):
                raise TypeError(
                    "tracekit_embed: emit fields must be Field values; use "
                    "Str/Int/Uint/Bool/Float/Dur or **kwargs, got %s: %s"
                    % (type(item).__name__, error_value(item)))
            if not isinstance(item.key, str) or not item.key:
                raise ValueError(
                    "tracekit_embed: field key must be a non-empty string, "
                    "got %s: %s" % (type(item.key).__name__, error_value(item.key)))
            if item.key in seen:
                raise ValueError(
                    "tracekit_embed: duplicate field key %s; positional "
                    "Field values and **kwargs must not repeat a key"
                    % error_value(item.key))
            seen.add(item.key)
            prepared.append(item)
        line, kv_truncated, _ = _encode_event_line(
            span if not span.is_zero() else self._root, level, event, prepared)
        with self._stats_lock:
            self._emitted += 1
            if kv_truncated:
                # Mirrors Go Stats.Truncated: kv payload truncation increments
                # the counter; a name-only clip is visible on the event.
                self._truncated += 1
        if self._ring is not None and self._ring.append(line):
            with self._stats_lock:
                self._dropped += 1

    def emit(self, level: "Level | int | str", event: str, *fields: Any, **kv: Any) -> None:
        """Emit under the current context's span, or the process root span."""
        span = _current_span.get() or self._root
        prepared = self._merge_fields(fields, kv)
        self._append(span, self._emit_level(level), event, prepared)

    def emit_span(self, span: Span, level: "Level | int | str", event: str,
                  *fields: Any, **kv: Any) -> None:
        prepared = self._merge_fields(fields, kv)
        self._append(span, self._emit_level(level), event, prepared)

    def emit_root(self, level: "Level | int | str", event: str,
                  *fields: Any, **kv: Any) -> None:
        self.emit_span(self._root, level, event, *fields, **kv)

    def emit_error(self, event: str, error: Optional[BaseException],
                   *fields: Any, **kv: Any) -> None:
        """Emit an error event on the current context span or process root."""
        span = _current_span.get() or self._root
        self.emit_error_span(span, event, error, *fields, **kv)

    def emit_error_root(self, event: str, error: Optional[BaseException],
                        *fields: Any, **kv: Any) -> None:
        """Emit an error event on the process root span."""
        self.emit_error_span(self._root, event, error, *fields, **kv)

    def emit_error_span(self, span: Span, event: str,
                        error: Optional[BaseException],
                        *fields: Any, **kv: Any) -> None:
        """Emit an error event on an explicit span (zero span -> root).

        Appends a clipped ``error`` field (160 UTF-8 bytes), matching Go
        ``tracekitx.EmitError``. A clipped message also gets
        ``trunc_error = True``. A nil error still emits the event without an
        ``error`` field; an explicit ``error`` field is not duplicated.
        """
        prepared = list(fields)
        has_error = "error" in kv or any(
            isinstance(item, Field) and item.key == "error" for item in prepared)
        has_trunc = "trunc_error" in kv or any(
            isinstance(item, Field) and item.key == "trunc_error"
            for item in prepared)
        if error is not None and not has_error:
            text = str(error)
            prepared.append(Field("error", _clip(text, 160)))
            if len(text.encode("utf-8")) > 160 and not has_trunc:
                prepared.append(Field("trunc_error", True))
        self.emit_span(span, Level.ERROR, event, *prepared, **kv)

    @staticmethod
    def _merge_fields(fields: Iterable[Any], kv: Dict[str, Any]) -> List[Any]:
        prepared: List[Any] = list(fields)
        for key, value in kv.items():
            if isinstance(value, Field):
                # Already typed (for example Dur(...) -> integer nanoseconds).
                # Reusing it avoids the ``Field(...)`` stringification bug that
                # made --agg report samples=0. If the caller used a different
                # keyword name, keep the kwarg key but the typed value.
                prepared.append(value if value.key == key else Field(key, value.value))
            elif isinstance(value, bool):
                prepared.append(Bool(key, value))
            elif isinstance(value, int):
                prepared.append(Int(key, value))
            elif isinstance(value, float):
                prepared.append(Float(key, value))
            elif isinstance(value, timedelta):
                prepared.append(Dur(key, value))
            elif value is not None:
                prepared.append(Str(key, str(value)))
        return prepared

    # -- lifecycle --------------------------------------------------------

    def end(self, span: Optional[Span]) -> None:
        """End a span created by new_span/child/span, emitting span.end."""
        if span is None or span.is_zero():
            return
        start = span.start_ns or now_ns()
        self.emit_span(span, Level.INFO, "span.end",
                       Dur("dur", (now_ns() - start) / 1e9))

    def flush(self) -> None:
        """Drain the ring and flush the current segment.

        Raises ErrClosed after close() starts, matching tracekitx.Flush.
        """
        if not self._enabled:
            return
        if self._closed or self._closing:
            raise ErrClosed("tracekit: closed (call flush() before close())")
        self._flush_ring()

    def _flush_ring(self) -> None:
        if self._sink is None:
            return
        if self._ring is not None:
            self._ring.wait_idle(5.0)
        self._sink.flush()

    def snapshot(self) -> List[Dict[str, Any]]:
        if not self._enabled or self._ring is None:
            return []
        out = []
        for line in self._ring.snapshot():
            try:
                out.append(json.loads(line))
            except ValueError:
                continue
        return out

    def stats(self) -> Stats:
        if not self._enabled:
            return Stats()
        with self._stats_lock:
            emitted = self._emitted
            dropped = self._dropped
            rejected = self._rejected
            truncated = self._truncated
        stats = Stats(
            capacity=self.config.capacity or DEFAULT_CAPACITY,
            emitted=emitted,
            dropped=dropped,
            truncated=truncated,
            persist=bool(self._dir),
            rejected=rejected,
            closed=self._closed,
        )
        if self._ring is not None:
            stats.ring_len = len(self._ring.snapshot())
        if self._sink is not None:
            stats.written = self._sink.written
            stats.write_errors = self._sink.write_errors
            stats.segments = self._sink.segments
            stats.last_error = self._sink.last_error
        return stats

    def close(self) -> None:
        """Flush pending events and stop the writer. Safe to call twice."""
        with self._close_lock:
            if self._closed or self._closing or not self._enabled:
                self._closed = True
                return
            try:
                self.emit_root(Level.INFO, "trace.stop", service=self._service)
                # Close watermark: from here on new emits are rejected and
                # counted. trace.stop above is intentionally still accepted.
                self._closing = True
                self._flush_ring()
            finally:
                self._closed = True
                if self._ring is not None:
                    self._ring.close()
                if self._writer is not None:
                    self._writer.join(timeout=5.0)
                if self._sink is not None:
                    self._sink.flush()
                    self._sink.close()

    # -- minimal Go-SDK-style level helpers --------------------------------

    def trace(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.TRACE, event, *fields, **kv)

    def debug(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.DEBUG, event, *fields, **kv)

    def info(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.INFO, event, *fields, **kv)

    def warn(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.WARN, event, *fields, **kv)

    def error(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.ERROR, event, *fields, **kv)

    def fatal(self, event: str, *fields: Any, **kv: Any) -> None:
        self.emit(Level.FATAL, event, *fields, **kv)

    # -- read side ---------------------------------------------------------

    def reader(self) -> "Reader":
        """Return a :class:`tracekit_embed.Reader` bound to this tracer's dir.

        Reads work after close(), matching Go ``Runtime.Query``. A memory-only
        tracer has no segments, so queries return an empty result.
        """
        from ._read import Reader

        return Reader(self._dir)

    def query(self, **kwargs: Any) -> List["Event"]:
        """Read persisted events; mirrors Go ``Runtime.Query``."""
        return self.reader().query(**kwargs)

    def query_with_stats(self, **kwargs: Any) -> Tuple[List["Event"], ScanStats]:
        """Read persisted events plus counters; mirrors Go ``QueryWithStats``."""
        return self.reader().query_with_stats(**kwargs)

    def scan(self, **kwargs: Any) -> Iterator["Event"]:
        """Stream persisted events from this tracer's segment directory."""
        return self.reader().scan(**kwargs)

    def scan_with_stats(self, **kwargs: Any) -> Tuple[Iterator["Event"], ScanStats]:
        """Stream persisted events and return counters for that scan pass."""
        return self.reader().scan_with_stats(**kwargs)

    def count(self, **kwargs: Any) -> int:
        """Count persisted events matching the filters."""
        return self.reader().count(**kwargs)

    def export(self, dest: Any, **kwargs: Any) -> "ExportStats":
        """Stream persisted events to a path or writable stream."""
        return self.reader().export(dest, **kwargs)

    def aggregate(self, mode: AggMode = "avg", field: str = "dur",
                  **kwargs: Any) -> "AggResult":
        """Aggregate one numeric kv field from this tracer's segments."""
        return self.reader().aggregate(mode=mode, field=field, **kwargs)

    def aggregate_groups(
        self, mode: AggMode = "count", field: str = "dur",
        group_by: str = "event", top: int = 0, **kwargs: Any,
    ) -> "List[AggResult]":
        """Grouped aggregate, mirroring ``Reader.aggregate_groups``."""
        return self.reader().aggregate_groups(
            mode=mode, field=field, group_by=group_by, top=top, **kwargs)

    def __enter__(self) -> "Tracer":
        return self

    def __exit__(self, exc_type: Optional[Type[BaseException]],
                 exc: Optional[BaseException],
                 tb: Optional[TracebackType]) -> None:
        self.close()


def load_events(directory: str) -> List[Dict[str, Any]]:
    """Read every ``*.ndjson`` segment in *directory*, in name order."""
    out: List[Dict[str, Any]] = []
    for name in sorted(glob.glob(os.path.join(directory, "*.ndjson"))):
        try:
            with open(name, "r", encoding="utf-8") as fh:
                for line in fh:
                    line = line.strip()
                    if not line:
                        continue
                    try:
                        out.append(json.loads(line))
                    except ValueError:
                        continue
        except OSError:
            continue
    return out


def new(service: str = "service", directory: str = "./out") -> Tracer:
    """Minimal constructor mirroring Go tracekitx.New(service, dir)."""
    return Tracer(Config(service=service, dir=directory))


def _clip(value: str, limit: int) -> str:
    """Truncate to at most *limit* UTF-8 bytes without splitting a rune."""
    if limit <= 0:
        return ""
    raw = value.encode("utf-8")
    if len(raw) <= limit:
        return value
    return raw[:limit].decode("utf-8", "ignore")
