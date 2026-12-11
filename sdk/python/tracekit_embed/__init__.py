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
from ._tracer import (
    VERSION,
    Config,
    ErrClosed,
    Stats,
    Tracer,
    load_events,
    new,
    parse_duration,
)

__all__ = [
    "Bool",
    "Config",
    "Dur",
    "ErrClosed",
    "Field",
    "Float",
    "Int",
    "Level",
    "Span",
    "Stats",
    "Str",
    "Tracer",
    "Uint",
    "VERSION",
    "decode_events",
    "encode_event",
    "load_events",
    "new",
    "parse_duration",
    "parse_level",
    "rfc3339_ns",
    "try_parse_level",
    "wire_id",
]

__version__ = VERSION
