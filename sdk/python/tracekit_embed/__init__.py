"""tracekit embed SDK for Python.

A dependency-free writer for the same NDJSON event schema as the Go tracer, so
Python services can share the fleet trace pipeline and the ``tracekit`` query
CLI.

    from tracekit_embed import Tracer, Config, Level, Str, Dur, span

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
from ._tracer import Config, Stats, Tracer, load_events, parse_duration

__all__ = [
    "Bool",
    "Config",
    "Dur",
    "Field",
    "Float",
    "Int",
    "Level",
    "Span",
    "Stats",
    "Str",
    "Tracer",
    "Uint",
    "decode_events",
    "encode_event",
    "load_events",
    "parse_duration",
    "parse_level",
    "rfc3339_ns",
    "try_parse_level",
    "wire_id",
]

__version__ = "0.1.0"
