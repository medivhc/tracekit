"""Streaming batch export for the Python read SDK.

This mirrors the Go core ``tracekit.Export``/``ExportFile`` and the Go SDK
``tracekitx.Export``/``ExportFile`` wrappers:

* events are encoded one at a time, so memory does not grow with the result
  set;
* ``jsonl`` and ``json-array`` render events with Go ``Event.MarshalJSON``
  field rules (omitted empty ``kv``, ``trunc`` marker, RFC3339Nano
  timestamps), ``csv`` uses the shared stable column schema, and ``text``,
  ``table`` and ``logfmt`` mirror the CLI's human-readable formats;
* ``export_file`` writes a temporary file in the target directory and renames
  it only after a successful export, refusing to replace an existing path
  unless ``overwrite=True``;
* ``gzip=True`` wraps the whole stream, and ``cancel`` is checked between
  events so a long export can stop promptly.

The implementation is standard-library only, like the rest of the embed SDK.
"""

from __future__ import annotations

import csv as _csv
import gzip as _gzip
import io
import json
import os
import tempfile
import time
from typing import Any, Callable, Dict, List, Optional, Sequence, Union

from ._display import logfmt_event, table_event, table_header, text_event
from ._errors import ExportError, error_value
from ._read import (
    Event,
    ExportStats,
    QueryFilter,
    ScanStats,
    _coerce_filter,
    _scan,
)
from ._schema import rfc3339_ns

# Export formats accepted by EventEncoder, export and export_file. The aliases
# match ``tracekit query --format``.
EXPORT_JSONL = "jsonl"
EXPORT_JSON_ARRAY = "json-array"
EXPORT_CSV = "csv"
EXPORT_TEXT = "text"
EXPORT_TABLE = "table"
EXPORT_LOGFMT = "logfmt"

# The stable default CSV schema. Arbitrary kv fields cannot be mapped to fixed
# columns, so the whole kv map is exported as compact JSON in the last column.
EVENT_CSV_HEADER = [
    "ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv",
]

_FORMAT_ALIASES = {
    "": EXPORT_JSONL,
    "jsonl": EXPORT_JSONL,
    "ndjson": EXPORT_JSONL,
    "json": EXPORT_JSONL,
    "json-array": EXPORT_JSON_ARRAY,
    "array": EXPORT_JSON_ARRAY,
    "json-arr": EXPORT_JSON_ARRAY,
    "csv": EXPORT_CSV,
    "text": EXPORT_TEXT,
    "table": EXPORT_TABLE,
    "logfmt": EXPORT_LOGFMT,
}


def normalize_export_format(format: str) -> str:
    """Return the canonical format name or raise :class:`ExportError`."""
    name = str(format or "").strip().lower()
    try:
        return _FORMAT_ALIASES[name]
    except KeyError:
        raise ExportError(
            'unknown export format %s '
            '(want "jsonl", "json-array", "csv", "text", "table", or "logfmt")'
            % error_value(format)) from None


def normalize_csv_columns(columns: Optional[Sequence[str]]) -> List[str]:
    """Validate CSV column names, defaulting to :data:`EVENT_CSV_HEADER`."""
    if not columns:
        return list(EVENT_CSV_HEADER)
    seen = set()
    out: List[str] = []
    for column in columns:
        name = str(column)
        if name not in EVENT_CSV_HEADER:
            raise ExportError("unknown CSV column %s" % error_value(name))
        if name in seen:
            raise ExportError("duplicate CSV column %s" % error_value(name))
        seen.add(name)
        out.append(name)
    return out


class EventEncoder:
    """Render events in the same bytes as the Python query/export path.

    Encoding is streaming: create one encoder, call :meth:`encode` per event
    and finally :meth:`close`. ``close`` is what terminates a ``json-array``
    with ``]\\n``; it is idempotent.
    """

    def __init__(
        self,
        stream: Any,
        format: str = EXPORT_JSONL,
        columns: Optional[Sequence[str]] = None,
    ) -> None:
        if stream is None:
            raise ExportError("nil stream")
        self.stream = stream
        self.format = normalize_export_format(format)
        self.columns: List[str] = []
        self._first = True
        self._closed = False
        self._csv_writer: Optional[Any] = None
        self._csv_sink: Optional[_TextSink] = None

        if self.format == EXPORT_CSV:
            self.columns = normalize_csv_columns(columns)
            self._csv_sink = _TextSink(self)
            self._csv_writer = _csv.writer(
                self._csv_sink, lineterminator="\n")
            self._csv_writer.writerow(self.columns)
            self._csv_sink.flush()
        elif self.format == EXPORT_JSON_ARRAY:
            self._write_text("[")
        elif self.format == EXPORT_TABLE:
            self._write_text(table_header())

    def encode(self, event: Event) -> None:
        """Write one event."""
        if self._closed:
            raise ExportError("encoder is closed")
        if event is None:
            raise ExportError("nil event")
        if self.format == EXPORT_JSONL:
            self._write_text(_event_json(event) + "\n")
        elif self.format == EXPORT_JSON_ARRAY:
            payload = _event_json(event)
            if not self._first:
                self._write_text(",")
            self._first = False
            self._write_text(payload)
        elif self.format == EXPORT_CSV:
            row = [event_csv_value(column, event) for column in self.columns]
            self._csv_writer.writerow(row)
            # Flush every row so a long export can be tailed and a later error
            # is reported at the row that failed, matching Go.
            self._csv_sink.flush()
        elif self.format == EXPORT_TEXT:
            self._write_text(text_event(event))
        elif self.format == EXPORT_TABLE:
            self._write_text(table_event(event))
        elif self.format == EXPORT_LOGFMT:
            self._write_text(logfmt_event(event))
        else:  # pragma: no cover - normalize_export_format is exhaustive
            raise ExportError("unsupported format %s" % error_value(self.format))

    def close(self) -> None:
        """Flush buffered data and close a JSON array. Idempotent."""
        if self._closed:
            return
        self._closed = True
        if self.format == EXPORT_JSON_ARRAY:
            self._write_text("]\n")
        elif self.format == EXPORT_CSV and self._csv_sink is not None:
            self._csv_sink.flush()

    def _write_text(self, text: str) -> None:
        try:
            self.stream.write(text)
        except TypeError:
            self.stream.write(text.encode("utf-8"))


class _TextSink(io.TextIOBase):
    """Text facade over an :class:`EventEncoder` for :mod:`csv`."""

    def __init__(self, encoder: EventEncoder) -> None:
        self._encoder = encoder

    def write(self, text: str) -> int:  # type: ignore[override]
        self._encoder._write_text(text)
        return len(text)

    def flush(self) -> None:
        return None


class _CountingWriter:
    """Count bytes handed to the destination, accepting text or binary."""

    def __init__(self, stream: Any) -> None:
        self.stream = stream
        self.n = 0

    def write(self, data: Union[bytes, bytearray]) -> int:
        payload = bytes(data)
        self.n += len(payload)
        try:
            self.stream.write(payload)
        except TypeError:
            try:
                self.stream.write(payload.decode("utf-8"))
            except UnicodeDecodeError as exc:
                raise ExportError(
                    "gzip export requires a binary stream") from exc
        return len(payload)

    def flush(self) -> None:
        flush = getattr(self.stream, "flush", None)
        if flush is not None:
            flush()


def export(
    stream: Any,
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    *,
    format: str = EXPORT_JSONL,
    gzip: bool = False,
    columns: Optional[Sequence[str]] = None,
    limit: int = 0,
    overwrite: bool = False,
    on_progress: Optional[Callable[[ExportStats], None]] = None,
    cancel: Any = None,
    **filter_kwargs: Any,
) -> ExportStats:
    """Stream matching events to ``stream`` without collecting them.

    ``f`` accepts the same forms as :func:`tracekit_embed.scan`; remaining
    keyword arguments are read filters. ``limit`` overrides the filter's limit
    when positive, and ``cancel`` may be a callable, a ``threading.Event`` or
    any object with ``is_set()``.

    For compatibility with the documented source-first form, a path-like first
    argument is treated as the segment source and ``f`` as the destination:
    ``export("./out", "./out/events.jsonl", event="job.*")``.
    """
    if isinstance(stream, (str, os.PathLike)):
        from ._read import export as _export_from_source

        if f is None:
            raise ExportError("export destination is required")
        return _export_from_source(
            stream,
            f,
            format=format,
            gzip=gzip,
            columns=columns,
            limit=limit,
            overwrite=overwrite,
            progress=on_progress,
            **filter_kwargs,
        )
    start = time.monotonic()
    stats = ExportStats()
    if stream is None:
        raise ExportError("nil stream")

    query_filter = _coerce_filter(f, filter_kwargs)
    if limit > 0:
        query_filter = _coerce_filter(query_filter, {"limit": limit})
    # Validate before creating the gzip wrapper so a bad format/column does
    # not leave a half-initialized stream behind.
    format = normalize_export_format(format)
    if format == EXPORT_CSV:
        columns = normalize_csv_columns(columns)
    if _is_cancelled(cancel):
        stats.elapsed = time.monotonic() - start
        raise ExportError("export canceled")

    counter = _CountingWriter(stream)
    sink: Any = counter
    gz: Optional[_gzip.GzipFile] = None
    if gzip:
        # mtime=0 keeps repeated exports reproducible. Go's gzip.Writer also
        # leaves the header modification time at the zero value by default.
        gz = _gzip.GzipFile(fileobj=counter, mode="wb", mtime=0)
        sink = gz

    encoder = EventEncoder(sink, format=format, columns=columns)
    scan_stats = ScanStats()
    primary_error: Optional[BaseException] = None
    try:
        for event in _scan(query_filter, scan_stats):
            if _is_cancelled(cancel):
                raise ExportError("export canceled")
            stats.matched += 1
            try:
                encoder.encode(event)
            except BaseException:
                stats.errors += 1
                raise
            stats.written += 1
            if on_progress is not None:
                # Go passes ExportStats by value; snapshot so callbacks that
                # retain the argument do not observe later events.
                on_progress(ExportStats(**stats.to_dict()))
    except BaseException as exc:
        primary_error = exc
        raise
    finally:
        close_error: Optional[BaseException] = None
        try:
            encoder.close()
        except BaseException as exc:
            close_error = exc
        if gz is not None:
            try:
                gz.close()
            except BaseException as exc:
                if close_error is None:
                    close_error = exc
        stats.skipped = scan_stats.skipped
        stats.bytes = counter.n
        stats.elapsed = time.monotonic() - start
        if close_error is not None:
            stats.errors += 1
            # A close error only becomes the reported failure when the scan
            # itself completed; otherwise keep the original exception, like Go.
            if primary_error is None:
                raise close_error
    return stats


def export_file(
    path: "Union[str, os.PathLike[str]]",
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    *,
    format: str = EXPORT_JSONL,
    gzip: bool = False,
    columns: Optional[Sequence[str]] = None,
    limit: int = 0,
    overwrite: bool = False,
    on_progress: Optional[Callable[[ExportStats], None]] = None,
    cancel: Any = None,
    **filter_kwargs: Any,
) -> ExportStats:
    """Write a streaming export to ``path`` atomically.

    The export runs into a temporary file in the target directory and is
    renamed only after it succeeds. An existing target is an error unless
    ``overwrite=True``. Gzip does not change the path, so callers that want a
    ``.gz`` suffix should include it themselves.
    """
    target = os.fspath(path) if path is not None else ""
    if not target:
        raise ExportError("empty path")
    if not overwrite and os.path.exists(target):
        raise ExportError(
            "%s exists (set overwrite=True to replace it)" % (target,))
    directory = os.path.dirname(os.path.abspath(target)) or "."
    try:
        os.makedirs(directory, exist_ok=True)
    except OSError as exc:
        raise ExportError("create export dir: %s" % (exc,)) from exc

    try:
        fd, tmp = tempfile.mkstemp(
            prefix="." + os.path.basename(target) + ".tmp-", dir=directory)
    except OSError as exc:
        raise ExportError("create export temp: %s" % (exc,)) from exc
    try:
        with os.fdopen(fd, "wb") as fh:
            stats = export(
                fh,
                f,
                format=format,
                gzip=gzip,
                columns=columns,
                limit=limit,
                on_progress=on_progress,
                cancel=cancel,
                **filter_kwargs,
            )
        os.chmod(tmp, 0o644)
        os.replace(tmp, target)
        return stats
    except OSError as exc:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise ExportError("publish %s: %s" % (target, exc)) from exc
    except BaseException:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def event_csv_value(column: str, event: Event) -> str:
    """Render one CSV cell exactly like Go ``eventCSVValue``."""
    if column == "ts":
        return _go_rfc3339(event.ts_ns)
    if column == "ts_ns":
        return str(int(event.ts_ns))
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
        if not event.kv:
            return "{}"
        return _compact_json(event.kv)
    return ""


def _event_json(event: Event) -> str:
    """Render one event like Go ``Event.MarshalJSON``.

    Go's export encoder uses ``json.Marshal(Event)``: the empty ``kv`` map is
    omitted, truncation is written as ``trunc`` and the timestamp is formatted
    with RFC3339Nano. Matching that shape keeps Python exports directly
    comparable with the Go SDK/CLI while still decoding through either reader.
    """
    ts_ns = int(event.ts_ns)
    payload: Dict[str, Any] = {
        "v": event.version,
        "ts": _go_rfc3339(ts_ns),
        "ts_ns": ts_ns,
        "level": event.level.wire,
        "trace": event.trace,
        "span": event.span,
        "parent": event.parent,
        "event": event.name,
    }
    if event.kv:
        payload["kv"] = _sort_maps(event.kv)
    if event.truncated:
        payload["trunc"] = True
    return _go_json_dumps(payload)


def _compact_json(value: Any) -> str:
    return _go_json_dumps(_sort_maps(value))


def _go_rfc3339(ns: int) -> str:
    """Format Unix nanoseconds like Go ``time.RFC3339Nano``.

    Go trims trailing fractional zeros; ``rfc3339_ns`` always writes 9 digits
    for the wire writer. Export uses the Go form so timestamps match the CLI.
    """
    text = rfc3339_ns(ns)
    head, fraction = text[:-1].split(".", 1)
    fraction = fraction.rstrip("0")
    if fraction:
        return head + "." + fraction + "Z"
    return head + "Z"


def _sort_maps(value: Any) -> Any:
    """Recursively sort map keys, matching Go's ``encoding/json``."""
    if isinstance(value, dict):
        return {key: _sort_maps(value[key]) for key in sorted(value, key=str)}
    if isinstance(value, (list, tuple)):
        return [_sort_maps(item) for item in value]
    return value


def _go_json_dumps(value: Any) -> str:
    """Compact JSON with Go's HTML escaping (``<``, ``>``, ``&``)."""
    text = json.dumps(value, ensure_ascii=False, separators=(",", ":"))
    for raw, escaped in (
        ("<", "\\u003c"),
        (">", "\\u003e"),
        ("&", "\\u0026"),
        ("\u2028", "\\u2028"),
        ("\u2029", "\\u2029"),
    ):
        text = text.replace(raw, escaped)
    return text


def _is_cancelled(cancel: Any) -> bool:
    if cancel is None:
        return False
    if callable(cancel):
        return bool(cancel())
    is_set = getattr(cancel, "is_set", None)
    if callable(is_set):
        return bool(is_set())
    cancelled = getattr(cancel, "cancelled", None)
    if callable(cancelled):
        return bool(cancelled())
    if cancelled is not None:
        return bool(cancelled)
    return bool(cancel)
