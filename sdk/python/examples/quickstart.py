#!/usr/bin/env python3
"""Runnable companion to docs/sdk-quickstart.md (Python side).

It follows the same five steps as example/sdk-quickstart/main.go and emits the
same event names, so the Go CLI can query both SDKs identically.

    PYTHONPATH=sdk/python python3 sdk/python/examples/quickstart.py --dir ./out
"""

from __future__ import annotations

import argparse
import sys
import time

from tracekit_embed import Config, Dur, Int, Level, Str, Tracer


def traced_work(tracer: Tracer) -> None:
    # Step 3: one span per request/job; contextvars propagate it to emit().
    with tracer.span("job.handle") as span:
        started = time.perf_counter()
        # Step 4: key events. Dur() is integer nanoseconds on the wire.
        tracer.emit_span(span, Level.INFO, "queue.enqueue",
                         Str("queue", "inbound"), Int("len", 64))
        tracer.emit_span(span, Level.INFO, "queue.dequeue",
                         Str("queue", "inbound"), Dur("sojourn", 0.00025))
        tracer.emit_span(span, Level.WARN, "queue.drop",
                         Str("queue", "outbound"), Str("reason", "overflow"),
                         Int("len", 8))
        tracer.emit_span(span, Level.INFO, "pipeline.stage.end",
                         Str("stage", "acceptance"), Str("task", "login"),
                         Dur("dur", time.perf_counter() - started))
        tracer.emit_span(span, Level.INFO, "http.request.end",
                         Str("method", "POST"), Str("path", "/api/items"),
                         Int("status", 200),
                         Dur("dur", time.perf_counter() - started))
        tracer.emit_error("ext.call.error", TimeoutError("upstream timeout"),
                          Str("target", "upstream"), Dur("dur", 0.005))

    # Background work hangs off the process root: same trace, new span.
    worker = tracer.child(tracer.root, "worker")
    tracer.emit_span(worker, Level.INFO, "acme.issue",
                     Str("domain", "edge.example"), Dur("dur", 0.012))
    tracer.emit_span(worker, Level.INFO, "udp.deliver",
                     Str("proto", "udp"), Int("packets", 3))
    tracer.emit_span(worker, Level.INFO, "tool.call",
                     Str("tool", "search"), Int("calls", 1))
    tracer.end(worker)


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default="./out",
                        help="NDJSON segment directory")
    args = parser.parse_args(argv)

    # Step 2: initialize once. from_env reads TRACEKIT_TRACE*; --dir wins.
    cfg = Config.from_env("TRACEKIT", service="sdk-quickstart", dir=args.dir)
    tracer = Tracer(cfg)
    try:
        traced_work(tracer)
    finally:
        # Step 5: close before reading; close() is idempotent.
        tracer.close()

    events = tracer.query()  # reads remain available after close()
    tracer.info("late.event")  # rejected and counted, never raises
    rejected = tracer.stats().rejected
    if not events:
        print("sdk-quickstart: no events persisted; pass a writable --dir",
              file=sys.stderr)
        return 1
    print("dir=%s events=%d rejected_after_close=%d" %
          (cfg.dir or "<memory>", len(events), rejected))
    return 0


if __name__ == "__main__":
    sys.exit(main())
