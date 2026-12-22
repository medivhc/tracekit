"""Incremental NDJSON -> SQLite history bridge for the Python SDK.

The database schema, ``PRAGMA user_version`` and ingest cursor semantics are
shared with the Go ``medivhc/tracekit/bridge`` package and ``tracekit bridge``
CLI. A database created by Go can be queried or extended from Python, and a
Python-created database can be queried by Go/CLI.

The module uses only the standard library (``sqlite3``, ``json``, ...), like
the rest of ``tracekit_embed``. WAL mode allows one writer and concurrent
readers; callers still serialize ``sync`` calls for the same database.

Typical use::

    from tracekit_embed.bridge import Store

    with Store("./trace.db") as store:
        result = store.sync_dir("./out")
        for event in store.query(event="queue.*", kv="len>=64", limit=20):
            print(event.ts_ns, event.name, event.kv)
        print(store.stats().events)
        print(store.sources())
"""

from __future__ import annotations

import glob as _glob
import json
import math
import os
import sqlite3
import time
from dataclasses import dataclass, field as _dc_field
from typing import Any, BinaryIO, Dict, Iterator, List, Optional, Sequence, Tuple, Union

from ._display import _compact_json as _compact_kv_json
from ._errors import BridgeError, QueryError
from ._read import (
    MAX_LINE_BYTES,
    _RawFloat,
    _RawInt,
    AggResult,
    Event,
    QueryFilter,
    ScanStats,
    _AGG_MODES,
    _AGG_PERCENTILES,
    _coerce_filter,
    _format_kv_value,
    _group_key,
    _nearest_rank,
    _normalize_group_by,
    _parse_kv_number,
    decode_line,
)
from ._schema import wire_id

# AGG_MODES documents the accepted ``Store.aggregate`` modes; it matches
# ``tracekit query --agg`` and the Go ``bridge.AggModes`` set.
AGG_MODES = "|".join(_AGG_MODES)

# SchemaVersion is stored in PRAGMA user_version and shared with Go.
SCHEMA_VERSION = 1

# DefaultBatchSize is the number of events per SQLite transaction.
DEFAULT_BATCH_SIZE = 512

_CHUNK_SIZE = 64 << 10
_SQLITE_BUSY_RETRY_SECONDS = 5.0


def _sqlite_busy(exc: BaseException) -> bool:
    message = str(exc).lower()
    return (
        "database is locked" in message
        or "sqlite_busy" in message
        or "database table is locked" in message
    )


def _exec_pragma(conn: sqlite3.Connection, statement: str) -> None:
    """Run a PRAGMA, retrying a transient WAL transition lock like Go."""
    deadline = time.monotonic() + _SQLITE_BUSY_RETRY_SECONDS
    delay = 0.01
    while True:
        try:
            conn.execute(statement)
            return
        except sqlite3.OperationalError as exc:
            if not _sqlite_busy(exc) or time.monotonic() >= deadline:
                raise
            time.sleep(delay)
            if delay < 0.1:
                delay *= 2


@dataclass
class SyncResult:
    """Counters for one ingest pass over one source segment."""

    source: str
    offset: int = 0
    bytes: int = 0
    lines: int = 0
    inserted: int = 0
    duplicates: int = 0
    skipped: int = 0
    oversized: int = 0
    truncated: bool = False

    def to_dict(self) -> Dict[str, Any]:
        return {
            "source": self.source,
            "offset": self.offset,
            "bytes": self.bytes,
            "lines": self.lines,
            "inserted": self.inserted,
            "duplicates": self.duplicates,
            "skipped": self.skipped,
            "oversized": self.oversized,
            "truncated": self.truncated,
        }


@dataclass
class SourceInfo:
    """Persisted ingest state for one segment file."""

    source: str
    offset: int = 0
    size: int = 0
    line_no: int = 0
    updated_ns: int = 0

    def to_dict(self) -> Dict[str, Any]:
        return {
            "source": self.source,
            "offset": self.offset,
            "size": self.size,
            "line_no": self.line_no,
            "updated_ns": self.updated_ns,
        }


@dataclass
class Row:
    """One stored event plus its source location and original NDJSON line."""

    event: Event
    raw: str
    source: str
    line_no: int

    def to_dict(self) -> Dict[str, Any]:
        return {
            "event": self.event.to_dict(),
            "raw": self.raw,
            "source": self.source,
            "line_no": self.line_no,
        }


@dataclass
class BridgeStats:
    """Database-wide event/source summary, mirroring Go ``bridge.Stats``."""

    path: str = ""
    sources: int = 0
    events: int = 0
    bytes: int = 0
    from_ns: int = 0
    to_ns: int = 0
    levels: Dict[str, int] = _dc_field(default_factory=dict)
    events_by_name: Dict[str, int] = _dc_field(default_factory=dict)

    def to_dict(self) -> Dict[str, Any]:
        return {
            "path": self.path,
            "sources": self.sources,
            "events": self.events,
            "bytes": self.bytes,
            "from_ns": self.from_ns,
            "to_ns": self.to_ns,
            "levels": {key: self.levels[key] for key in sorted(self.levels)},
            "events_by_name": {
                key: self.events_by_name[key]
                for key in sorted(self.events_by_name)
            },
        }


@dataclass
class PruneResult:
    """Counters for one :meth:`Store.prune` pass, mirroring Go ``PruneResult``.

    ``events_before``/``events_after`` and ``sources_before``/``sources_after``
    describe the whole database, so a dry run and a real run over the same state
    agree on every "before" number and differ only in "after".
    """

    events_deleted: int = 0
    sources_deleted: int = 0
    events_before: int = 0
    events_after: int = 0
    sources_before: int = 0
    sources_after: int = 0
    vacuumed: bool = False
    dry_run: bool = False

    def to_dict(self) -> Dict[str, Any]:
        return {
            "events_deleted": self.events_deleted,
            "sources_deleted": self.sources_deleted,
            "events_before": self.events_before,
            "events_after": self.events_after,
            "sources_before": self.sources_before,
            "sources_after": self.sources_after,
            "vacuumed": self.vacuumed,
            "dry_run": self.dry_run,
        }


class _RecordReader:
    """Read complete newline-terminated records with Go bridge byte rules.

    The reader consumes at most ``limit`` bytes from the underlying binary
    stream. A trailing partial line is returned with ``complete=False`` so the
    caller can leave the persisted byte offset before it. Oversized lines are
    drained and reported with ``oversized=True``; like Go's ``readRecord`` an
    oversized final line at EOF counts as complete and is skipped.
    """

    def __init__(self, stream: BinaryIO, limit: int) -> None:
        self._stream = stream
        self._remaining = max(0, int(limit))
        self._buffer = bytearray()

    def _fill(self) -> bool:
        if self._remaining <= 0:
            return False
        chunk = self._stream.read(min(_CHUNK_SIZE, self._remaining))
        if not chunk:
            self._remaining = 0
            return False
        self._remaining -= len(chunk)
        self._buffer.extend(chunk)
        return True

    def read_record(
        self, max_bytes: int
    ) -> Optional[Tuple[bytes, int, bool, bool]]:
        """Return ``(line, consumed, complete, oversized)`` or None at EOF."""
        line = bytearray()
        consumed = 0
        oversized = False
        while True:
            if not self._buffer:
                if not self._fill():
                    if oversized:
                        return b"", consumed, True, True
                    if consumed == 0:
                        return None
                    return bytes(line), consumed, False, False
            newline = self._buffer.find(b"\n")
            if newline >= 0:
                fragment = bytes(self._buffer[: newline + 1])
                del self._buffer[: newline + 1]
                consumed += len(fragment)
                if oversized or len(line) + len(fragment) > max_bytes:
                    return b"", consumed, True, True
                line.extend(fragment)
                return bytes(line), consumed, True, False
            fragment = bytes(self._buffer)
            self._buffer.clear()
            consumed += len(fragment)
            if not oversized:
                if len(line) + len(fragment) > max_bytes:
                    oversized = True
                    line.clear()
                else:
                    line.extend(fragment)


class Store:
    """SQLite bridge database handle.

    ``Store(path)`` creates the parent directory and schema on demand. It is
    safe to query concurrently from other processes while a single writer runs
    ``sync``/``sync_dir``. Close the store (or use ``with Store(...) as s``)
    when done. ``:memory:`` and ``file:`` SQLite URIs are accepted.
    """

    def __init__(self, path: "Union[str, os.PathLike[str]]") -> None:
        raw_path = os.fspath(path)
        if not isinstance(raw_path, str):
            raise BridgeError("bridge: database path must be text")
        db_path = raw_path.strip()
        if not db_path:
            raise BridgeError("bridge: empty database path")
        self._path = db_path
        self._closed = False
        uri = db_path.startswith("file:")
        if db_path != ":memory:" and not uri:
            parent = os.path.dirname(os.path.abspath(db_path))
            if parent:
                try:
                    os.makedirs(parent, exist_ok=True)
                except OSError as exc:
                    raise BridgeError(
                        "bridge: create %s: %s" % (parent, exc)
                    ) from exc
        try:
            self._conn = sqlite3.connect(
                db_path,
                timeout=_SQLITE_BUSY_RETRY_SECONDS,
                isolation_level=None,
                uri=uri,
            )
        except sqlite3.Error as exc:
            raise BridgeError(
                "bridge: open %s: %s" % (db_path, exc)
            ) from exc
        try:
            for pragma in (
                "PRAGMA busy_timeout=5000",
                "PRAGMA journal_mode=WAL",
                "PRAGMA synchronous=NORMAL",
                "PRAGMA foreign_keys=ON",
            ):
                try:
                    _exec_pragma(self._conn, pragma)
                except sqlite3.Error as exc:
                    raise BridgeError(
                        "bridge: %s: %s" % (pragma, exc)
                    ) from exc
            self._ensure_schema()
        except BaseException:
            self._conn.close()
            self._closed = True
            raise

    @classmethod
    def open(cls, path: "Union[str, os.PathLike[str]]") -> "Store":
        """Explicit constructor matching Go ``bridge.Open``."""
        return cls(path)

    @property
    def path(self) -> str:
        """Database path as supplied to the constructor."""
        return self._path

    def _require_open(self) -> sqlite3.Connection:
        if self._closed:
            raise BridgeError("bridge: store is closed")
        return self._conn

    def close(self) -> None:
        """Close the database. Idempotent."""
        if self._closed:
            return
        self._closed = True
        self._conn.close()

    def __enter__(self) -> "Store":
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()

    def _ensure_schema(self) -> None:
        conn = self._conn
        try:
            row = conn.execute("PRAGMA user_version").fetchone()
        except sqlite3.Error as exc:
            raise BridgeError(
                "bridge: read schema version: %s" % exc
            ) from exc
        version = int(row[0]) if row is not None else 0
        if version > SCHEMA_VERSION:
            raise BridgeError(
                "bridge: database schema v%d is newer than supported v%d"
                % (version, SCHEMA_VERSION)
            )
        if version == SCHEMA_VERSION:
            return
        statements = [
            """CREATE TABLE IF NOT EXISTS events (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                ts_ns INTEGER NOT NULL,
                level INTEGER NOT NULL,
                level_name TEXT NOT NULL,
                trace TEXT NOT NULL,
                span TEXT NOT NULL,
                parent TEXT NOT NULL,
                event TEXT NOT NULL,
                kv TEXT NOT NULL,
                raw TEXT NOT NULL,
                source TEXT NOT NULL,
                line_offset INTEGER NOT NULL,
                line_no INTEGER NOT NULL,
                ingested_ns INTEGER NOT NULL,
                UNIQUE(source, line_offset)
            )""",
            "CREATE INDEX IF NOT EXISTS events_ts ON events(ts_ns)",
            "CREATE INDEX IF NOT EXISTS events_level_ts ON events(level, ts_ns)",
            "CREATE INDEX IF NOT EXISTS events_event_ts ON events(event, ts_ns)",
            "CREATE INDEX IF NOT EXISTS events_trace ON events(trace)",
            "CREATE INDEX IF NOT EXISTS events_span ON events(span)",
            """CREATE TABLE IF NOT EXISTS ingest_state (
                source TEXT PRIMARY KEY,
                offset INTEGER NOT NULL,
                size INTEGER NOT NULL,
                line_no INTEGER NOT NULL,
                updated_ns INTEGER NOT NULL
            )""",
        ]
        try:
            conn.execute("BEGIN")
        except sqlite3.Error as exc:
            raise BridgeError("bridge: begin schema: %s" % exc) from exc
        try:
            for statement in statements:
                conn.execute(statement)
            conn.execute("PRAGMA user_version=%d" % SCHEMA_VERSION)
            conn.execute("COMMIT")
        except sqlite3.Error as exc:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise BridgeError("bridge: create schema: %s" % exc) from exc
        except BaseException:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise

    def _state(self, source: str) -> Optional[Tuple[int, int, int]]:
        conn = self._require_open()
        try:
            row = conn.execute(
                "SELECT offset, size, line_no FROM ingest_state WHERE source=?",
                (source,),
            ).fetchone()
        except sqlite3.Error as exc:
            raise BridgeError(
                "bridge: read state %s: %s" % (source, exc)
            ) from exc
        if row is None:
            return None
        return int(row[0]), int(row[1]), int(row[2])

    def _set_state(
        self, source: str, offset: int, size: int, line_no: int
    ) -> None:
        conn = self._require_open()
        try:
            conn.execute(
                """INSERT INTO ingest_state(source, offset, size, line_no, updated_ns)
                   VALUES (?,?,?,?,?)
                   ON CONFLICT(source) DO UPDATE SET
                       offset=excluded.offset,
                       size=excluded.size,
                       line_no=excluded.line_no,
                       updated_ns=excluded.updated_ns""",
                (source, offset, size, line_no, time.time_ns()),
            )
        except sqlite3.Error as exc:
            raise BridgeError(
                "bridge: update state %s: %s" % (source, exc)
            ) from exc

    def _reset_source(self, source: str) -> None:
        conn = self._require_open()
        try:
            conn.execute("BEGIN")
            conn.execute("DELETE FROM events WHERE source=?", (source,))
            conn.execute("DELETE FROM ingest_state WHERE source=?", (source,))
            conn.execute("COMMIT")
        except sqlite3.Error as exc:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise BridgeError(
                "bridge: reset source %s: %s" % (source, exc)
            ) from exc
        except BaseException:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise

    def _flush_batch(
        self,
        source: str,
        batch: List[Tuple[int, int, Event, bytes]],
        offset: int,
        size: int,
        line_no: int,
    ) -> Tuple[int, int]:
        conn = self._require_open()
        now = time.time_ns()
        inserted = 0
        duplicates = 0
        try:
            conn.execute("BEGIN")
            for line_offset, row_line_no, event, _raw in batch:
                # Match Go's json.Marshal(event.KV): sorted object keys,
                # HTML escaping and raw json.Number tokens preserved verbatim
                # so kv:KEY group keys stay identical across both bridges.
                kv_text = _compact_kv_json(event.kv)
                cursor = conn.execute(
                    """INSERT OR IGNORE INTO events
                       (ts_ns, level, level_name, trace, span, parent, event,
                        kv, raw, source, line_offset, line_no, ingested_ns)
                       VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)""",
                    (
                        event.ts_ns,
                        int(event.level),
                        event.level.wire,
                        wire_id(event.trace_id),
                        wire_id(event.span_id),
                        wire_id(event.parent_id),
                        event.name,
                        kv_text,
                        _raw.decode("utf-8"),
                        source,
                        line_offset,
                        row_line_no,
                        now,
                    ),
                )
                if cursor.rowcount > 0:
                    inserted += 1
                else:
                    duplicates += 1
            conn.execute(
                """INSERT INTO ingest_state(source, offset, size, line_no, updated_ns)
                   VALUES (?,?,?,?,?)
                   ON CONFLICT(source) DO UPDATE SET
                       offset=excluded.offset,
                       size=excluded.size,
                       line_no=excluded.line_no,
                       updated_ns=excluded.updated_ns""",
                (source, offset, size, line_no, now),
            )
            conn.execute("COMMIT")
        except sqlite3.Error as exc:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise BridgeError(
                "bridge: flush %s: %s" % (source, exc)
            ) from exc
        except BaseException:
            try:
                conn.execute("ROLLBACK")
            except sqlite3.Error:
                pass
            raise
        return inserted, duplicates

    def sync(
        self,
        source: "Union[str, os.PathLike[str]]",
        *,
        batch_size: int = DEFAULT_BATCH_SIZE,
        seek_end: bool = False,
    ) -> SyncResult:
        """Ingest complete new lines from one segment into SQLite.

        Offsets advance only over complete newline-terminated records (or
        drained oversized records), and each batch's rows plus ingest state
        commit in one transaction. Re-running is idempotent. If the file
        shrinks below the persisted offset it is treated as rotated/replaced:
        old rows for that source are removed and the file is replayed from
        zero. ``seek_end=True`` skips the existing contents only for a source
        that has no stored state yet.
        """
        self._require_open()
        try:
            display_source = os.fspath(source)
        except TypeError as exc:
            raise BridgeError("bridge: source path must be text") from exc
        if not isinstance(display_source, str):
            raise BridgeError("bridge: source path must be text")
        absolute = os.path.abspath(display_source)
        result = SyncResult(source=absolute)
        try:
            info = os.stat(absolute)
        except OSError as exc:
            raise BridgeError("bridge: stat %s: %s" % (absolute, exc)) from exc

        state = self._state(absolute)
        reset = False
        if state is not None and info.st_size < state[0]:
            result.truncated = True
            self._reset_source(absolute)
            state = None
            reset = True
        if state is None and not reset and seek_end:
            self._set_state(absolute, info.st_size, info.st_size, 0)
            result.offset = info.st_size
            return result
        current_offset = state[0] if state is not None else 0
        current_line_no = state[2] if state is not None else 0
        if info.st_size == current_offset:
            result.offset = current_offset
            return result

        try:
            fh = open(absolute, "rb")
        except OSError as exc:
            raise BridgeError(
                "bridge: open %s: %s" % (absolute, exc)
            ) from exc
        try:
            fh.seek(current_offset, os.SEEK_SET)
            reader = _RecordReader(fh, info.st_size - current_offset)
            pos = current_offset
            line_no = current_line_no
            offset = current_offset
            pending_line = line_no
            size_for_batch = info.st_size
            effective_batch = (
                batch_size if batch_size and batch_size > 0 else DEFAULT_BATCH_SIZE
            )
            batch: List[Tuple[int, int, Event, bytes]] = []
            while True:
                record = reader.read_record(MAX_LINE_BYTES)
                if record is None:
                    break
                line_bytes, consumed, complete, oversized = record
                if not complete:
                    break
                line_start = pos
                pos += consumed
                result.bytes += consumed
                line_no += 1
                pending_line = line_no
                offset = pos
                if oversized:
                    result.oversized += 1
                    result.skipped += 1
                    continue
                trimmed = line_bytes.rstrip(b"\r\n")
                if len(trimmed) == 0:
                    continue
                result.lines += 1
                try:
                    event = decode_line(trimmed)
                except QueryError:
                    result.skipped += 1
                    continue
                batch.append((line_start, line_no, event, trimmed))
                if len(batch) >= effective_batch:
                    inserted, duplicates = self._flush_batch(
                        absolute, batch, offset, size_for_batch, pending_line
                    )
                    result.inserted += inserted
                    result.duplicates += duplicates
                    batch.clear()
            if batch:
                inserted, duplicates = self._flush_batch(
                    absolute, batch, offset, size_for_batch, pending_line
                )
                result.inserted += inserted
                result.duplicates += duplicates
            else:
                self._set_state(
                    absolute, offset, size_for_batch, pending_line
                )
        except OSError as exc:
            raise BridgeError(
                "bridge: read %s: %s" % (absolute, exc)
            ) from exc
        finally:
            fh.close()
        result.offset = offset
        return result

    def sync_dir(
        self,
        directory: "Union[str, os.PathLike[str]]",
        *,
        batch_size: int = DEFAULT_BATCH_SIZE,
        seek_end: bool = False,
    ) -> List[SyncResult]:
        """Ingest every ``*.ndjson`` segment in *directory*, in name order."""
        self._require_open()
        try:
            directory_path = os.fspath(directory)
        except TypeError as exc:
            raise BridgeError("bridge: directory path must be text") from exc
        if not isinstance(directory_path, str):
            raise BridgeError("bridge: directory path must be text")
        matches = sorted(_glob.glob(os.path.join(directory_path, "*.ndjson")))
        results: List[SyncResult] = []
        for path in matches:
            results.append(
                self.sync(path, batch_size=batch_size, seek_end=seek_end)
            )
        return results

    def rows(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> Iterator[Row]:
        """Yield stored rows matching *f* in ``(ts_ns, id)`` order.

        Selection uses the same :class:`QueryFilter` fields and matching rules
        as the NDJSON SDK. ``files``/``dir``/``index``/``skip_bad`` are ignored
        because the SQLite database is the source. ``raw`` is the original
        NDJSON line and can be rendered directly. Exact event names and exact
        ``levels`` sets are pre-filtered by SQL before decoding; glob event
        patterns and ``kv`` filters run in ``QueryFilter.match``.
        """
        return self._rows(f, filter_kwargs)

    def _rows(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]",
        filter_kwargs: Dict[str, Any],
        stats: "Optional[ScanStats]" = None,
    ) -> Iterator[Row]:
        conn = self._require_open()
        qf = _coerce_filter(f, filter_kwargs)
        clauses = ["1=1"]
        args: List[Any] = []
        if qf.since_ns is not None:
            clauses.append("ts_ns >= ?")
            args.append(qf.since_ns)
        if qf.until_ns is not None:
            clauses.append("ts_ns <= ?")
            args.append(qf.until_ns)
        if qf.min_level_value is not None:
            clauses.append("level >= ?")
            args.append(int(qf.min_level_value))
        if qf.trace_id is not None:
            clauses.append("trace = ?")
            args.append(wire_id(qf.trace_id))
        if qf.span_id is not None:
            clauses.append("span = ?")
            args.append(wire_id(qf.span_id))
        if qf.parent_id is not None:
            clauses.append("parent = ?")
            args.append(wire_id(qf.parent_id))
        # Exact filters use the stored indexed columns. Glob patterns stay on
        # the decoded QueryFilter.match path because SQLite GLOB and the SDK's
        # Go path.Match-style matcher differ.
        if qf.event and not any(ch in qf.event for ch in "*?["):
            clauses.append("event = ?")
            args.append(qf.event)
        if qf.levels_value:
            clauses.append(
                "level IN (%s)" % ",".join("?" for _ in qf.levels_value)
            )
            args.extend(int(level) for level in qf.levels_value)
        sql = (
            "SELECT raw, source, line_no FROM events WHERE "
            + " AND ".join(clauses)
            + " ORDER BY ts_ns, id"
        )
        try:
            cursor = conn.execute(sql, args)
        except sqlite3.Error as exc:
            raise BridgeError("bridge: query: %s" % exc) from exc
        matched = 0
        try:
            for raw, source, line_no in cursor:
                if stats is not None:
                    stats.lines += 1
                raw_text = str(raw)
                location = int(line_no)
                try:
                    event = decode_line(
                        raw_text, source=str(source), line_no=location
                    )
                except QueryError:
                    if stats is not None:
                        stats.bad_lines += 1
                    raise
                if not qf.match(event):
                    continue
                yield Row(
                    event=event,
                    raw=raw_text,
                    source=str(source),
                    line_no=location,
                )
                matched += 1
                if stats is not None:
                    stats.matched += 1
                if qf.limit > 0 and matched >= qf.limit:
                    break
        except sqlite3.Error as exc:
            raise BridgeError("bridge: scan: %s" % exc) from exc
        finally:
            cursor.close()

    def scan(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> Iterator[Event]:
        """Yield matching stored :class:`Event` values."""
        for row in self.rows(f, **filter_kwargs):
            yield row.event

    def query(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> List[Event]:
        """Return all matching stored events as a list."""
        return list(self.scan(f, **filter_kwargs))

    def rows_with_stats(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> "Tuple[Iterator[Row], ScanStats]":
        """Return ``(rows, stats)``; stats update lazily as rows are consumed."""
        stats = ScanStats()
        return self._rows(f, filter_kwargs, stats), stats

    def scan_with_stats(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> "Tuple[Iterator[Event], ScanStats]":
        """Yield ``(events, stats)`` with counters updated as events are read."""
        stats = ScanStats()
        rows = self._rows(f, filter_kwargs, stats)
        return (row.event for row in rows), stats

    def query_with_stats(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **filter_kwargs: Any,
    ) -> "Tuple[List[Event], ScanStats]":
        """Return all matching stored events plus that pass's ScanStats."""
        stats = ScanStats()
        events = [row.event for row in self._rows(f, filter_kwargs, stats)]
        return events, stats

    def aggregate(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        mode: str = "count",
        field: str = "dur",
        **filter_kwargs: Any,
    ) -> "Tuple[AggResult, ScanStats]":
        """Aggregate the stored rows matching *f*, mirroring Go ``Store.Aggregate``.

        ``mode`` accepts ``count``, ``sum``, ``avg``, ``p50``, ``p90``, ``p95``
        and ``p99``; ``count`` ignores ``field``. Filters and ``limit`` follow
        :meth:`rows`, so the reduced set matches ``bridge query`` and the NDJSON
        path. The returned ``ScanStats`` describes the same pass (``files`` and
        ``index_skipped`` stay ``0``).
        """
        mode, field = _normalize_aggregate(mode, field)
        result = AggResult(agg=mode, field=field)
        sums: Dict[str, float] = {"": 0.0}
        values: Dict[str, List[float]] = {"": []}
        rows, stats = self.rows_with_stats(f, **filter_kwargs)
        for row in rows:
            _fold_aggregate(result, mode, field, sums, values, row.event)
        _finish_aggregate(result, mode, sums, values)
        return result, stats

    def aggregate_groups(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        mode: str = "count",
        field: str = "dur",
        group_by: str = "event",
        top: int = 0,
        **filter_kwargs: Any,
    ) -> "Tuple[List[AggResult], ScanStats]":
        """Aggregate per group, mirroring Go ``Store.AggregateGroups``.

        ``group_by`` accepts ``level``, ``event``, ``trace``, ``span``,
        ``parent`` or ``kv:KEY``; keys come from the shared ``_group_key``
        renderer, so they match ``query --agg --group-by`` and
        ``group_counts``. Rows sort by value descending then group key ascending
        and ``top`` > 0 keeps the leading rows.
        """
        mode, field = _normalize_aggregate(mode, field)
        group_by = normalize_aggregate_group_by(group_by)
        if top < 0:
            raise BridgeError("top must be >= 0 (0 means all groups)")
        groups: Dict[str, AggResult] = {}
        sums: Dict[str, float] = {}
        values: Dict[str, List[float]] = {}
        rows, stats = self.rows_with_stats(f, **filter_kwargs)
        for row in rows:
            key = _group_key(row.event, group_by)
            result = groups.get(key)
            if result is None:
                result = AggResult(agg=mode, field=field, group_by=group_by,
                                   group=key)
                groups[key] = result
                sums[key] = 0.0
                values[key] = []
            _fold_aggregate(result, mode, field, sums, values, row.event)
        results = list(groups.values())
        for result in results:
            _finish_aggregate(result, mode, sums, values)
        results.sort(key=lambda r: (-r.value, r.group))
        if top > 0:
            results = results[:top]
        return results, stats

    def sources(self) -> List[SourceInfo]:
        """Return persisted ingest state for every known segment."""
        conn = self._require_open()
        try:
            cursor = conn.execute(
                """SELECT source, offset, size, line_no, updated_ns
                   FROM ingest_state ORDER BY source"""
            )
        except sqlite3.Error as exc:
            raise BridgeError("bridge: list sources: %s" % exc) from exc
        try:
            return [
                SourceInfo(
                    source=str(row[0]),
                    offset=int(row[1]),
                    size=int(row[2]),
                    line_no=int(row[3]),
                    updated_ns=int(row[4]),
                )
                for row in cursor
            ]
        except sqlite3.Error as exc:
            raise BridgeError("bridge: scan source: %s" % exc) from exc
        finally:
            cursor.close()

    def stats(self) -> BridgeStats:
        """Aggregate row counts, byte totals, time range and level/event maps."""
        conn = self._require_open()
        stats = BridgeStats(path=self._path)
        try:
            row = conn.execute(
                """SELECT COUNT(*), COALESCE(MIN(ts_ns),0),
                          COALESCE(MAX(ts_ns),0) FROM events"""
            ).fetchone()
            if row is not None:
                stats.events = int(row[0])
                stats.from_ns = int(row[1])
                stats.to_ns = int(row[2])
            row = conn.execute(
                "SELECT COUNT(*), COALESCE(SUM(size),0) FROM ingest_state"
            ).fetchone()
            if row is not None:
                stats.sources = int(row[0])
                stats.bytes = int(row[1])
            for name, count in conn.execute(
                "SELECT level_name, COUNT(*) FROM events GROUP BY level_name"
            ):
                stats.levels[str(name)] = int(count)
            for name, count in conn.execute(
                """SELECT event, COUNT(*) FROM events
                   GROUP BY event ORDER BY COUNT(*) DESC, event"""
            ):
                stats.events_by_name[str(name)] = int(count)
        except sqlite3.Error as exc:
            raise BridgeError("bridge: stats: %s" % exc) from exc
        return stats

    def group_counts(self, by: str = "event") -> Optional[Dict[str, int]]:
        """Count stored events per ``by`` group, mirroring Go ``GroupCounts``.

        ``by`` accepts the same set as ``tracekit stats --by`` and
        ``query --agg --group-by``: ``level``, ``event``, ``span``, ``trace``,
        ``parent``, ``kv:KEY`` and ``none``. ``level``/``event`` reuse the maps
        already returned by :meth:`stats`; the id columns store the wire
        spelling, and ``kv:KEY`` decodes the compact kv object and renders
        values through the shared group-key rules, so keys match the NDJSON
        path byte for byte. ``none`` (or an empty string) returns ``None``,
        meaning "no group rows".
        """
        conn = self._require_open()
        dim = normalize_group_dimension(by)
        if dim in ("", "none"):
            return None
        try:
            if dim == "level":
                rows = conn.execute(
                    "SELECT level_name, COUNT(*) FROM events GROUP BY level_name"
                )
            elif dim in ("event", "span", "trace", "parent"):
                rows = conn.execute(
                    "SELECT %s, COUNT(*) FROM events GROUP BY %s" % (dim, dim)
                )
            else:
                key = dim[3:]
                counts: Dict[str, int] = {}
                for (text,) in conn.execute("SELECT kv FROM events"):
                    kv = (
                        json.loads(
                            text, parse_int=_RawInt, parse_float=_RawFloat)
                        if text else {}
                    )
                    if not isinstance(kv, dict):
                        kv = {}
                    group = _format_kv_value(kv[key]) if key in kv else "(missing)"
                    counts[group] = counts.get(group, 0) + 1
                return counts
            counts = {}
            for name, count in rows:
                counts[str(name)] = int(count)
            return counts
        except sqlite3.Error as exc:
            raise BridgeError("bridge: group by %s: %s" % (dim, exc)) from exc


    def prune(
        self,
        *,
        before_ns: Optional[int] = None,
        before: Any = None,
        sources: "Sequence[str]" = (),
        drop_empty_sources: bool = False,
        vacuum: bool = False,
        dry_run: bool = False,
    ) -> PruneResult:
        """Apply the documented retention policy without hand-written SQL.

        Deletes events whose ``ts_ns`` is below ``before_ns`` (or ``before``,
        an absolute timestamp accepted by :func:`parse_time`), optionally
        restricted to ``sources``. ``drop_empty_sources`` also removes
        ``ingest_state`` rows whose source no longer has events — the documented
        cleanup for deleted segments. ``vacuum`` rewrites the file afterwards so
        freed pages return to disk. ``dry_run`` reports the same counts and
        changes nothing.

        Mirrors Go ``Store.Prune``: same predicate, same counters, same
        ``ingest_state`` policy. Offsets of surviving sources are preserved, so
        the next ``sync`` neither re-reads retained history nor resurrects the
        pruned lines. This takes the write path, so callers must keep the
        single-writer rule.

        ``before_ns`` defaults to ``None`` (no time bound) so that an explicit
        ``before_ns=0`` means "delete everything below the Unix epoch". With
        ``0`` as the default, an explicit epoch bound would be silently read as
        "no bound" and, combined with ``sources``, delete a whole segment
        instead of nothing.
        """
        if before is not None:
            if before_ns is not None:
                raise BridgeError(
                    "bridge: prune: before_ns cannot be combined with before")
            before_ns = _prune_before_ns(before)
        if before_ns is not None and before_ns < 0:
            raise BridgeError(
                "bridge: prune: before must be >= 0, got %d" % before_ns)
        has_bound = before_ns is not None
        wanted = _prune_sources(sources)
        if not has_bound and not wanted and not drop_empty_sources:
            raise BridgeError(
                "bridge: prune: nothing to do (set a time bound, sources, "
                "or drop_empty_sources)")

        conn = self._require_open()
        if wanted:
            # A typo'd --source must fail loudly instead of pruning nothing.
            known = {str(row[0]) for row in
                     conn.execute("SELECT source FROM ingest_state")}
            for name in wanted:
                if name not in known:
                    raise BridgeError(
                        'bridge: prune: unknown source %s (see "bridge info")'
                        % json.dumps(name))
        result = PruneResult(dry_run=bool(dry_run))
        try:
            result.events_before = int(
                conn.execute("SELECT COUNT(*) FROM events").fetchone()[0])
            result.sources_before = int(
                conn.execute("SELECT COUNT(*) FROM ingest_state").fetchone()[0])
            where, args = _prune_where(has_bound, before_ns or 0, wanted)
            if has_bound or wanted:
                result.events_deleted = int(conn.execute(
                    "SELECT COUNT(*) FROM events WHERE " + where, args
                ).fetchone()[0])
            if drop_empty_sources and result.dry_run:
                # Apply the same event predicate in the projection: sources
                # emptied by this pass' delete count as deleted, not only rows
                # that were already empty before the pass.
                projected_where, projected_args = _prune_where(
                    has_bound, before_ns or 0, wanted, alias="e")
                result.sources_deleted = int(conn.execute(
                    """SELECT COUNT(*) FROM ingest_state AS s
                       WHERE NOT EXISTS (
                           SELECT 1 FROM events AS e
                           WHERE e.source = s.source
                             AND NOT (""" + projected_where + """))""",
                    projected_args).fetchone()[0])
            result.events_after = result.events_before - result.events_deleted
            result.sources_after = (result.sources_before
                                    - result.sources_deleted)
            if result.dry_run:
                return result

            # One explicit transaction for both deletes, like Go: the source
            # cleanup runs after the event delete so segments emptied by this
            # pass are included and counted.
            conn.execute("BEGIN IMMEDIATE")
            try:
                if has_bound or wanted:
                    conn.execute("DELETE FROM events WHERE " + where, args)
                if drop_empty_sources:
                    result.sources_deleted = int(conn.execute(
                        """SELECT COUNT(*) FROM ingest_state
                           WHERE source NOT IN
                                 (SELECT DISTINCT source FROM events)"""
                    ).fetchone()[0])
                    conn.execute(
                        """DELETE FROM ingest_state
                           WHERE source NOT IN
                                 (SELECT DISTINCT source FROM events)"""
                    )
                conn.execute("COMMIT")
            except BaseException:
                try:
                    conn.execute("ROLLBACK")
                except sqlite3.Error:
                    pass
                raise
            result.sources_after = (result.sources_before
                                    - result.sources_deleted)
            if vacuum:
                conn.execute("VACUUM")
                result.vacuumed = True
        except sqlite3.Error as exc:
            raise BridgeError("bridge: prune: %s" % exc) from exc
        return result


def _prune_before_ns(value: Any) -> int:
    """Turn an absolute timestamp into Unix nanoseconds for ``prune``."""
    from ._read import parse_time

    try:
        parsed = parse_time(value)
    except ValueError as exc:
        raise BridgeError("bridge: prune: invalid before: %s" % exc) from exc
    if parsed is None:
        raise BridgeError(
            "bridge: prune: invalid before %s (want RFC3339/date/unix)"
            % json.dumps(str(value)))
    return int(parsed)


def _prune_sources(sources: "Sequence[str]") -> List[str]:
    """Normalize a source list; an empty result means "every source"."""
    if isinstance(sources, str):
        sources = [sources]
    out: List[str] = []
    seen = set()
    for raw in sources or ():
        name = str(raw).strip()
        if not name:
            raise BridgeError("bridge: prune: source must not be empty")
        if name in seen:
            continue
        seen.add(name)
        out.append(name)
    return out


def _prune_where(has_bound: bool, before_ns: int,
                 sources: "Sequence[str]",
                 alias: str = "") -> "Tuple[str, List[Any]]":
    """Build the shared DELETE/COUNT predicate used by the Python prune path.

    ``has_bound`` separates an explicit epoch bound from an unset one, matching
    Go ``PruneOptions.HasBefore``. ``alias`` qualifies columns when the
    predicate is reused inside the dry-run source projection subquery.
    """
    prefix = alias + "." if alias else ""
    clauses: List[str] = []
    args: List[Any] = []
    if has_bound:
        clauses.append(prefix + "ts_ns < ?")
        args.append(int(before_ns))
    if sources:
        clauses.append(
            prefix + "source IN (" + ",".join("?" for _ in sources) + ")")
        args.extend(sources)
    if not clauses:
        return "0", []
    return " AND ".join(clauses), args


# GROUP_DIMENSIONS documents the accepted `group_counts` / `bridge stats --by`
# dimensions; it matches `tracekit stats --by` after T-61.
GROUP_DIMENSIONS = "level|event|span|trace|parent|kv:KEY|none"


def _agg_mode_list() -> str:
    return ", ".join('"%s"' % mode for mode in _AGG_MODES)


def normalize_aggregate_mode(mode: str) -> str:
    """Validate an aggregate mode, mirroring Go ``bridge.NormalizeAggMode``."""
    mode = (mode or "").strip()
    if mode in _AGG_MODES:
        return mode
    raise BridgeError(
        "unknown agg %s (want %s)" % (json.dumps(mode), _agg_mode_list()))


def normalize_aggregate_group_by(group_by: str) -> str:
    """Validate an aggregate group dimension.

    Mirrors Go ``bridge.NormalizeAggGroupBy``: an empty dimension is an error
    because ungrouped aggregates use :meth:`Store.aggregate`.
    """
    try:
        return _normalize_group_by(group_by)
    except QueryError as exc:
        raise BridgeError(str(exc)) from exc


def _normalize_aggregate(mode: str, field: str) -> "Tuple[str, str]":
    mode = normalize_aggregate_mode(mode)
    if mode == "count":
        return mode, ""
    field = (field or "").strip()
    if not field:
        raise BridgeError(
            'field must not be empty (for durations use field="dur")')
    return mode, field


def _fold_aggregate(result: AggResult, mode: str, field: str,
                    sums: Dict[str, float], values: Dict[str, List[float]],
                    event: Event) -> None:
    """Fold one event into ``result``; shared by ungrouped/grouped paths."""
    result.events += 1
    if mode == "count":
        result.samples += 1
        return
    if field not in event.kv:
        result.skipped += 1
        return
    number = _parse_kv_number(event.kv[field])
    if number is None or not math.isfinite(number):
        result.skipped += 1
        return
    result.samples += 1
    sums[result.group] += number
    if mode in _AGG_PERCENTILES:
        values[result.group].append(number)


def _finish_aggregate(result: AggResult, mode: str,
                      sums: Dict[str, float],
                      values: Dict[str, List[float]]) -> None:
    if mode == "count":
        result.value = float(result.events)
    elif mode == "sum":
        result.value = sums[result.group]
    elif mode == "avg":
        result.value = (sums[result.group] / result.samples
                        if result.samples else 0.0)
    else:
        result.value = _nearest_rank(values[result.group],
                                     _AGG_PERCENTILES[mode])


def normalize_group_dimension(dim: str) -> str:
    """Validate a bridge grouping dimension and return its canonical spelling."""
    dim = (dim or "").strip()
    if dim in ("", "none", "level", "event", "span", "trace", "parent"):
        return dim
    if dim.startswith("kv:"):
        key = dim[3:].strip()
        if not key:
            raise BridgeError(
                "unknown group dimension %s (want %s)"
                % (json.dumps(dim), GROUP_DIMENSIONS))
        return "kv:" + key
    raise BridgeError(
        "unknown group dimension %s (want %s)"
        % (json.dumps(dim), GROUP_DIMENSIONS))


__all__ = [
    "BridgeError",
    "BridgeStats",
    "DEFAULT_BATCH_SIZE",
    "AGG_MODES",
    "GROUP_DIMENSIONS",
    "PruneResult",
    "Row",
    "SCHEMA_VERSION",
    "SourceInfo",
    "Store",
    "SyncResult",
    "normalize_aggregate_group_by",
    "normalize_aggregate_mode",
    "normalize_group_dimension",
]
