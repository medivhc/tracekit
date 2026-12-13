"""tracekit embed SDK for Python.

A dependency-free writer for the same NDJSON event schema as the Go tracer, so
Python services can share the fleet trace pipeline and the ``tracekit`` query
CLI.

    from tracekit_embed import Tracer, Config, Level, Str, Dur

    tracer = Tracer(Config(dir="./out", service="certwarden-agent"))
    try:
        with tracer.span("cert.renew") as sp:
            tracer.emit(Level.INFO, "cert.renew.start", Str("domain", "a.example"))
            tracer.emit_span(sp, Level.INFO, "cert.renew.done", Dur("dur", 0.012))
    finally:
        tracer.close()

See sdk/python/README.md for the environment-variable form and the
compatibility matrix with sdk/go/tracekitx.
"""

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
from ._errors import (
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
    AggMode,
    AggResult,
    Event,
    KVFilter,
    QueryFilter,
    Reader,
    ScanStats,
    agg_results_to_csv,
    aggregate,
    aggregate_groups,
    decode_line,
    match_event,
    match_event_name,
    match_kv,
    parse_go_duration,
    parse_id,
    parse_kv_filter,
    parse_time,
    query,
    scan,
    select_files,
)
from ._index import (
    SEGMENT_INDEX_FILENAME,
    SEGMENT_INDEX_VERSION,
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
    EventEncoder,
    ExportStats,
    event_csv_value,
    export,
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

__all__ = [
    "AGG_CSV_HEADER",
    "AggMode",
    "AggResult",
    "Bool",
    "BudgetIssue",
    "CatalogEvent",
    "CatalogProject",
    "Config",
    "Dur",
    "EVENT_CSV_HEADER",
    "EXPORT_CSV",
    "EXPORT_JSONL",
    "EXPORT_JSON_ARRAY",
    "ErrClosed",
    "ErrInvalidConfig",
    "Event",
    "EventCatalog",
    "EventEncoder",
    "ExportError",
    "ExportStats",
    "Field",
    "FieldBudget",
    "Float",
    "Int",
    "KVFilter",
    "Level",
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
    "decode_events",
    "decode_line",
    "default_budget",
    "default_segment_index_path",
    "encode_event",
    "encoded_kv_bytes",
    "event_csv_value",
    "export",
    "export_file",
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
    "rfc3339_ns",
    "scan",
    "select_files",
    "try_parse_level",
    "wire_id",
]

__version__ = VERSION
