#!/usr/bin/env python3
"""Deterministic event fixture used by the Go interop test.

    python3 emit_fixture.py <segment-dir>

Writes one root event, one span pair with string/int/float/bool/duration
fields, and one error event, then exits. The Go test reads the segments with
tracekit.Query to prove both SDKs share the same wire format.
"""

from __future__ import annotations

import sys

from tracekit_embed import Bool, Config, Dur, Float, Int, Level, Str, Tracer


def main(argv) -> int:
    if len(argv) != 2:
        print("usage: emit_fixture.py <segment-dir>", file=sys.stderr)
        return 2
    tracer = Tracer(Config(dir=argv[1], service="python-fixture", capacity=256))
    try:
        tracer.emit(Level.INFO, "fixture.root", Str("lang", "python"))
        with tracer.span("fixture.job") as span:
            tracer.emit_span(span, Level.INFO, "fixture.job.done",
                             Str("domain", "edge.example"),
                             Int("len", 42),
                             Float("ratio", 0.5),
                             Bool("ok", True),
                             Dur("dur", 0.0015))
        try:
            raise RuntimeError("simulated failure")
        except RuntimeError as exc:
            tracer.emit_error("fixture.job.error", exc, Str("domain", "edge.example"))
    finally:
        tracer.close()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
