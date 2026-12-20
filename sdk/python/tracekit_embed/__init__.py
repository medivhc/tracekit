"""tracekit embed SDK for Python.

A dependency-free writer for the same NDJSON event schema as the Go tracer, so
Python services can share the fleet trace pipeline and the ``tracekit`` query
CLI.

    from tracekit_embed import Tracer, Config, Level, Str, Dur

    tracer = Tracer(Config(dir="./out", service="certwarden-agent"))
    try:
        with tracer.span("acme.issue") as sp:
            tracer.emit(Level.INFO, "acme.issue.start", Str("domain", "a.example"))
            tracer.emit_span(sp, Level.INFO, "acme.issue.done", Dur("dur", 0.012))
    finally:
        tracer.close()

See sdk/python/README.md for the environment-variable form and the
compatibility matrix with sdk/go/tracekitx.
"""

from __future__ import annotations

from typing import Any

from ._budget import (
    BudgetIssue,
    CatalogEvent,
    CatalogProject,
    EventCatalog,
    FieldBudget,
    default_budget,
    encoded_kv_bytes,
    load_event_catalog,
    parse_event_catalog,
)
from . import bridge as bridge
from ._errors import (
    BridgeError,
    ErrClosed,
    ErrInvalidConfig,
    ExportError,
    QueryError,
    TracekitError,
)
from ._schema import (
    Bool,
    Dur,
    Field,
    Float,
    Int,
    Level,
    MAX_EVENT_NAME_BYTES,
    MAX_KV_BYTES,
    Span,
    Str,
    Uint,
    decode_events,
    encode_event,
    parse_level,
    rfc3339_ns,
    try_parse_level,
    wire_id,
)
from ._read import (
    MAX_LINE_BYTES,
    AGG_CSV_HEADER,
    EVENT_CSV_HEADER,
    AggMode,
    AggResult,
    Event,
    ExportStats,
    KVFilter,
    QueryFilter,
    Reader,
    ScanStats,
    agg_results_to_csv,
    aggregate,
    aggregate_groups,
    decode_line,
    export as _legacy_export,
    match_event,
    match_event_name,
    match_kv,
    parse_go_duration,
    parse_id,
    parse_kv_filter,
    parse_time,
    query,
    query_with_stats,
    scan,
    scan_with_stats,
    select_files,
)
from ._index import (
    SEGMENT_INDEX_FILENAME,
    SEGMENT_INDEX_VERSION,
    IndexCheck,
    IndexEntry,
    SegmentIndex,
    SegmentInfo,
    build_index,
    build_segment_index,
    default_segment_index_path,
    load_index,
    load_segment_index,
)
from ._export import (
    EVENT_CSV_HEADER,
    EXPORT_CSV,
    EXPORT_JSON_ARRAY,
    EXPORT_JSONL,
    EXPORT_LOGFMT,
    EXPORT_TABLE,
    EXPORT_TEXT,
    EventEncoder,
    event_csv_value,
    export as _export_events,
    export_file,
    normalize_csv_columns,
    normalize_export_format,
)
from ._tracer import (
    VERSION,
    Config,
    Stats,
    Tracer,
    load_events,
    new,
    parse_duration,
)


def export(first: Any, second: Any = None, **kwargs: Any) -> ExportStats:
    """Stream matching events to a destination.

    Two call shapes are supported so the T-30 Python align and parity branches
    remain source compatible:

    * ``export(stream, filter_or_dir, ...)`` mirrors Go ``Export`` and accepts
      any writable text/binary stream;
    * ``export(filter_or_dir, dest, ...)`` is the older reader-era form and
      also accepts a filesystem path for ``dest`` (atomic, ``overwrite=``).

    Paths are only treated as destinations in the older form. Use
    :func:`export_file` when the destination is a path and the source is given
    first.
    """
    writable = first is None or hasattr(first, "write")
    if writable:
        return _export_events(first, second, **kwargs)
    return _legacy_export(first, second, **kwargs)


__all__ = [
    "AGG_CSV_HEADER",
    "AggMode",
    "AggResult",
    "Bool",
    "BridgeError",
    "BudgetIssue",
    "CatalogEvent",
    "CatalogProject",
    "Config",
    "Dur",
    "EVENT_CSV_HEADER",
    "EXPORT_CSV",
    "EXPORT_JSON_ARRAY",
    "EXPORT_JSONL",
    "EXPORT_LOGFMT",
    "EXPORT_TABLE",
    "EXPORT_TEXT",
    "ErrClosed",
    "ErrInvalidConfig",
    "Event",
    "EventCatalog",
    "ExportError",
    "ExportStats",
    "Field",
    "FieldBudget",
    "Float",
    "IndexCheck",
    "IndexEntry",
    "Int",
    "KVFilter",
    "Level",
    "MAX_EVENT_NAME_BYTES",
    "MAX_KV_BYTES",
    "MAX_LINE_BYTES",
    "QueryError",
    "QueryFilter",
    "Reader",
    "SEGMENT_INDEX_FILENAME",
    "SEGMENT_INDEX_VERSION",
    "ScanStats",
    "SegmentIndex",
    "SegmentInfo",
    "Span",
    "Stats",
    "Str",
    "TracekitError",
    "Tracer",
    "Uint",
    "VERSION",
    "aggregate",
    "aggregate_groups",
    "agg_results_to_csv",
    "build_index",
    "build_segment_index",
    "bridge",
    "decode_events",
    "decode_line",
    "default_budget",
    "default_segment_index_path",
    "encode_event",
    "encoded_kv_bytes",
    "export",
    "load_event_catalog",
    "load_events",
    "load_index",
    "load_segment_index",
    "match_event",
    "match_event_name",
    "match_kv",
    "new",
    "normalize_csv_columns",
    "normalize_export_format",
    "parse_duration",
    "parse_event_catalog",
    "parse_go_duration",
    "parse_id",
    "parse_kv_filter",
    "parse_level",
    "parse_time",
    "query",
    "query_with_stats",
    "rfc3339_ns",
    "scan",
    "scan_with_stats",
    "select_files",
    "try_parse_level",
    "wire_id",
]

__version__ = VERSION
