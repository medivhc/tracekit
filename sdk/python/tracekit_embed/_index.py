"""Segment index cache for the Python read SDK.

The on-disk shape is shared with the Go core and CLI (``tracekit index``):
``.tracekit-index.json`` with ``version: 1``. It is a pure optimization. A
missing, stale or unreadable entry falls back to scanning the segment, so
removing the cache can never change query results.
"""

from __future__ import annotations

import json
import os
import tempfile
import time
from dataclasses import dataclass, field as _dc_field
from typing import Any, Dict, List, Optional, Sequence, Union

from ._errors import QueryError
from ._read import (
    QueryFilter,
    _coerce_filter,
    _read_lines,
    decode_line,
    match_event_name,
    select_files,
)
from ._schema import rfc3339_ns, try_parse_level

# SegmentIndexVersion is the on-disk schema version. Readers reject unknown
# versions instead of silently skipping files.
SEGMENT_INDEX_VERSION = 1

# SegmentIndexFilename deliberately does not end in .ndjson, so segment
# discovery never treats the cache as trace data.
SEGMENT_INDEX_FILENAME = ".tracekit-index.json"

_EVENT_GLOB_CHARS = "*?["


def default_segment_index_path(directory: str) -> str:
    """Return the default cache path for a segment directory."""
    return os.path.join(os.fspath(directory), SEGMENT_INDEX_FILENAME)


@dataclass
class SegmentInfo:
    """Cached metadata for one NDJSON segment.

    The absolute ``path`` doubles as the index key. ``size``/``mtime_ns``
    invalidate stale entries; ``lines``/``bad_lines``/``min_ts``/``max_ts``,
    ``events`` and ``levels`` let a filter skip the whole file.
    """

    path: str
    size: int = 0
    mtime_ns: int = 0
    bytes: int = 0
    lines: int = 0
    bad_lines: int = 0
    min_ts: int = 0
    max_ts: int = 0
    schema: int = 0
    events: Dict[str, int] = _dc_field(default_factory=dict)
    levels: Dict[str, int] = _dc_field(default_factory=dict)

    @classmethod
    def from_dict(cls, raw: Any) -> "SegmentInfo":
        if not isinstance(raw, dict):
            raise QueryError(
                "segment index entry must be a JSON object, got %s"
                % type(raw).__name__)
        return cls(
            path=str(raw.get("path") or ""),
            size=_int_field(raw, "size"),
            mtime_ns=_int_field(raw, "mtime_ns"),
            bytes=_int_field(raw, "bytes"),
            lines=_int_field(raw, "lines"),
            bad_lines=_int_field(raw, "bad_lines"),
            min_ts=_int_field(raw, "min_ts"),
            max_ts=_int_field(raw, "max_ts"),
            schema=_int_field(raw, "schema"),
            events=_count_map(raw.get("events"), "events"),
            levels=_count_map(raw.get("levels"), "levels"),
        )

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {
            "path": self.path,
            "size": self.size,
            "mtime_ns": self.mtime_ns,
            "bytes": self.bytes,
            "lines": self.lines,
        }
        # Match Go's omitempty tags so the index stays compact and stable.
        if self.bad_lines:
            out["bad_lines"] = self.bad_lines
        if self.min_ts:
            out["min_ts"] = self.min_ts
        if self.max_ts:
            out["max_ts"] = self.max_ts
        if self.schema:
            out["schema"] = self.schema
        if self.events:
            out["events"] = {key: self.events[key] for key in sorted(self.events)}
        if self.levels:
            out["levels"] = {key: self.levels[key] for key in sorted(self.levels)}
        return out


@dataclass(frozen=True)
class IndexEntry:
    """One cache entry classification from :meth:`SegmentIndex.check`."""

    path: str
    status: str
    reason: str = ""

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {"path": self.path, "status": self.status}
        if self.reason:
            out["reason"] = self.reason
        return out


@dataclass
class IndexCheck:
    """Summary of whether a cache still matches the selected segments.

    Mirrors Go ``tracekit.IndexCheck``. ``ok`` is True when no entry is stale,
    missing or untracked, so a query would not need the fallback scan for a
    cache-related reason.
    """

    fresh: int = 0
    stale: int = 0
    missing: int = 0
    untracked: int = 0
    entries: List[IndexEntry] = _dc_field(default_factory=list)

    @property
    def ok(self) -> bool:
        return not (self.stale or self.missing or self.untracked)

    def to_dict(self) -> Dict[str, Any]:
        return {
            "fresh": self.fresh,
            "stale": self.stale,
            "missing": self.missing,
            "untracked": self.untracked,
            "ok": self.ok,
            "entries": [entry.to_dict() for entry in self.entries],
        }


@dataclass
class SegmentIndex:
    """Read-only cache of segment metadata, shared with Go/CLI.

    ``save`` writes atomically and ``load`` rejects unknown versions. Attach an
    instance to ``QueryFilter.index`` (or pass ``index=`` to ``Reader.query``,
    ``scan``, ``aggregate`` and ``export``) to skip clearly irrelevant files.
    """

    version: int = SEGMENT_INDEX_VERSION
    generated: str = ""
    segments: Dict[str, SegmentInfo] = _dc_field(default_factory=dict)

    @classmethod
    def load(cls, path: str) -> "SegmentIndex":
        """Load a cache written by ``save``, the Go SDK or ``tracekit index``."""
        try:
            with open(path, "r", encoding="utf-8") as fh:
                raw = json.load(fh)
        except OSError as exc:
            raise QueryError("load segment index %s: %s" % (path, exc)) from exc
        except ValueError as exc:
            raise QueryError(
                "decode segment index %s: %s" % (path, exc)) from exc
        if not isinstance(raw, dict):
            raise QueryError(
                "segment index %s must be a JSON object, got %s"
                % (path, type(raw).__name__))
        version = raw.get("version")
        if (isinstance(version, bool) or not isinstance(version, int)
                or version != SEGMENT_INDEX_VERSION):
            raise QueryError(
                "segment index %s has version %r, want %d"
                % (path, version, SEGMENT_INDEX_VERSION))
        raw_segments = raw.get("segments")
        if raw_segments is None:
            raw_segments = {}
        if not isinstance(raw_segments, dict):
            raise QueryError(
                "segment index %s segments must be a JSON object" % (path,))
        segments: Dict[str, SegmentInfo] = {}
        for key, value in raw_segments.items():
            segments[str(key)] = SegmentInfo.from_dict(value)
        return cls(
            version=SEGMENT_INDEX_VERSION,
            generated=str(raw.get("generated") or ""),
            segments=segments,
        )

    def save(self, path: str) -> None:
        """Write the index atomically (temp file + rename)."""
        if not path:
            raise QueryError("segment index path must not be empty")
        if os.path.splitext(os.fspath(path))[1].lower() == ".ndjson":
            raise QueryError(
                "segment index path %s must not end in .ndjson" % (path,))
        self.version = SEGMENT_INDEX_VERSION
        if not self.generated:
            self.generated = rfc3339_ns(time.time_ns())
        payload = json.dumps(
            self.to_dict(), ensure_ascii=False, indent=2, sort_keys=False,
        ) + "\n"
        target = os.fspath(path)
        directory = os.path.dirname(os.path.abspath(target))
        os.makedirs(directory, exist_ok=True)
        fd, tmp = tempfile.mkstemp(
            prefix="." + os.path.basename(target) + ".tmp-", dir=directory)
        try:
            with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
                fh.write(payload)
            os.chmod(tmp, 0o644)
            os.replace(tmp, target)
        except BaseException:
            try:
                os.unlink(tmp)
            except OSError:
                pass
            raise

    def to_dict(self) -> Dict[str, Any]:
        return {
            "version": int(self.version),
            "generated": self.generated,
            "segments": {
                key: self.segments[key].to_dict()
                for key in sorted(self.segments)
            },
        }

    def allows(self, f: QueryFilter, name: str) -> bool:
        """Return whether cached metadata permits scanning ``name``.

        Missing, stale or inconclusive entries return True so an index can
        only ever skip files that cannot match.
        """
        if not self.segments:
            return True
        key = os.path.normpath(os.path.abspath(name))
        info = self.segments.get(key)
        if info is None:
            return True
        try:
            st = os.stat(name)
        except OSError:
            return True
        if st.st_size != info.size or st.st_mtime_ns != info.mtime_ns:
            return True
        if info.bad_lines > 0 and not f.skip_bad:
            # Scanning would stop on the corrupt line; do not hide it.
            return True
        if info.lines == 0:
            return False
        if (f.since_ns is not None and info.max_ts != 0
                and f.since_ns > info.max_ts):
            return False
        if (f.until_ns is not None and info.min_ts != 0
                and f.until_ns < info.min_ts):
            return False
        if f.event and not _event_allows(f.event, info.events):
            return False
        if ((f.min_level_value is not None or f.levels_value)
                and not _level_allows(f, info.levels)):
            return False
        return True

    def filter_files(self, f: QueryFilter, files: Sequence[str]) -> List[str]:
        """Drop files that the index proves cannot match ``f``."""
        if not self.segments:
            return list(files)
        return [name for name in files if self.allows(f, name)]

    def check(
        self,
        f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
        **kwargs: Any,
    ) -> "IndexCheck":
        """Compare the cache with the selected segments without modifying either.

        Mirrors Go ``SegmentIndex.Check``: one entry per discovered file plus
        one ``missing`` entry per cached segment that disappeared. Files outside
        the selected directories are ignored, so one cache may cover several
        directories safely.
        """
        query_filter = _coerce_filter(f, kwargs)
        if not query_filter.dir and not query_filter.files:
            raise QueryError("index check: provide dir or files")
        result = IndexCheck()
        files = select_files(query_filter)

        scope = set()
        if query_filter.dir:
            scope.add(os.path.abspath(os.fspath(query_filter.dir)))
        for item in query_filter.files:
            path = os.fspath(item)
            scope.add(os.path.abspath(
                path if os.path.isdir(path) else (os.path.dirname(path) or ".")))

        seen = set()
        for name in files:
            key = os.path.abspath(name)
            seen.add(key)
            info = self.segments.get(key)
            if info is None:
                result.untracked += 1
                result.entries.append(IndexEntry(key, "untracked", "no cache entry"))
                continue
            try:
                st = os.stat(key)
            except OSError as exc:
                result.stale += 1
                result.entries.append(IndexEntry(key, "stale", str(exc)))
                continue
            reason = ""
            if st.st_size != info.size:
                reason = "size %d != cached %d" % (st.st_size, info.size)
            elif st.st_mtime_ns != info.mtime_ns:
                reason = "mtime_ns %d != cached %d" % (st.st_mtime_ns, info.mtime_ns)
            if reason:
                result.stale += 1
                result.entries.append(IndexEntry(key, "stale", reason))
            else:
                result.fresh += 1
                result.entries.append(IndexEntry(key, "fresh"))

        for key in self.segments:
            if key in seen:
                continue
            if os.path.dirname(key) not in scope:
                continue
            result.missing += 1
            result.entries.append(
                IndexEntry(key, "missing", "cached segment no longer exists"))
        result.entries.sort(key=lambda entry: entry.path)
        return result


def build_segment_index(
    f: "Union[QueryFilter, str, os.PathLike[str], Sequence[Any], None]" = None,
    **kwargs: Any,
) -> SegmentIndex:
    """Build metadata for the files selected by ``f``.

    Mirrors Go ``BuildSegmentIndex``: it does not write the cache; call
    ``index.save(path)`` or use ``tracekit index``.
    """
    query_filter = _coerce_filter(f, kwargs)
    files = select_files(query_filter)
    index = SegmentIndex(generated=rfc3339_ns(time.time_ns()))
    for name in files:
        info = _build_segment_info(name)
        index.segments[info.path] = info
    return index


def load_segment_index(path: str) -> SegmentIndex:
    """Load a segment index written by Python, Go or ``tracekit index``."""
    return SegmentIndex.load(path)


# Short aliases mirroring the Go SDK wrappers BuildIndex/LoadIndex.
build_index = build_segment_index
load_index = load_segment_index


def _build_segment_info(name: str) -> SegmentInfo:
    absolute = os.path.normpath(os.path.abspath(name))
    try:
        st = os.stat(absolute)
    except OSError as exc:
        raise QueryError("index %s: %s" % (name, exc)) from exc
    info = SegmentInfo(
        path=absolute,
        size=st.st_size,
        mtime_ns=st.st_mtime_ns,
        bytes=st.st_size,
    )
    first = True
    for _line_no, raw, too_long in _read_lines(absolute):
        if too_long:
            info.bad_lines += 1
            continue
        if raw is None or not raw.strip():
            continue
        try:
            event = decode_line(raw)
        except QueryError:
            info.bad_lines += 1
            continue
        info.lines += 1
        if first or event.ts_ns < info.min_ts:
            info.min_ts = event.ts_ns
        if first or event.ts_ns > info.max_ts:
            info.max_ts = event.ts_ns
        first = False
        if event.version > info.schema:
            info.schema = event.version
        info.events[event.name] = info.events.get(event.name, 0) + 1
        info.levels[event.level.wire] = info.levels.get(event.level.wire, 0) + 1
    return info


def _event_allows(pattern: str, events: Dict[str, int]) -> bool:
    if not events:
        return True
    if any(ch in pattern for ch in _EVENT_GLOB_CHARS):
        return any(match_event_name(pattern, name) for name in events)
    return events.get(pattern, 0) > 0


def _level_allows(f: QueryFilter, levels: Dict[str, int]) -> bool:
    if not levels:
        return True
    for name in levels:
        level = try_parse_level(name)
        if level is None:
            continue
        if f.min_level_value is not None and level < f.min_level_value:
            continue
        if f.levels_value and level not in f.levels_value:
            continue
        return True
    return False


def _int_field(raw: Dict[str, Any], key: str) -> int:
    value = raw.get(key, 0)
    if isinstance(value, bool) or not isinstance(value, int):
        return 0
    return int(value)


def _count_map(value: Any, key: str) -> Dict[str, int]:
    if value is None:
        return {}
    if not isinstance(value, dict):
        raise QueryError("segment index %s must be a JSON object" % key)
    out: Dict[str, int] = {}
    for name, count in value.items():
        if isinstance(count, bool) or not isinstance(count, int):
            continue
        out[str(name)] = int(count)
    return out
