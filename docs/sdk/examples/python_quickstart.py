#!/usr/bin/env python3
"""Runnable Python companion to docs/sdk/python.md.

It writes the same four demo.* business events as the Go example, closes the
tracer, then reads the segments back with Reader and prints an aggregate plus
CSV:

    PYTHONPATH=sdk/python \
      python3 docs/sdk/examples/python_quickstart.py --dir /tmp/tracekit-py-demo
"""

from __future__ import annotations

import argparse
import sys

from tracekit_embed import (
    Config,
    Dur,
    Int,
    Level,
    Reader,
    Str,
    Tracer,
    agg_results_to_csv,
)


def run(directory: str) -> int:
    tracer = Tracer(Config(
        dir=directory,
        service="sdk-docs-python",
        capacity=1024,
        flush_interval=0.01,
    ))
    try:
        with tracer.span("demo.request") as span:
            tracer.emit_span(span, Level.INFO, "demo.request.start",
                             Str("route", "/checkout"))
            tracer.emit_span(span, Level.INFO, "demo.request.end",
                             Str("route", "/checkout"), Int("status", 200),
                             Dur("dur", 0.012))
            tracer.emit_span(span, Level.WARN, "demo.queue.drop",
                             Str("queue", "outbound"),
                             Str("reason", "overflow"), Int("len", 8))
            tracer.emit_error("demo.upstream.error",
                              TimeoutError("upstream timeout"),
                              Str("target", "payments"), Dur("dur", 0.005))
    finally:
        tracer.close()

    reader = Reader(directory)
    events = reader.query()
    demo = reader.query(event="demo.*")
    p95 = reader.aggregate(mode="p95", field="dur", event="demo.*")
    print("dir=%s events=%d demo_events=%d" %
          (directory, len(events), len(demo)))
    print("p95 events=%d samples=%d skipped=%d value=%d" %
          (p95.events, p95.samples, p95.skipped, int(p95.value)))
    sys.stdout.write(agg_results_to_csv([p95]))
    return 0


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default="./out",
                        help="NDJSON segment directory")
    args = parser.parse_args(argv)
    return run(args.dir)


if __name__ == "__main__":
    sys.exit(main())
