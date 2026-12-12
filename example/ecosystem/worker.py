#!/usr/bin/env python3
"""Python half of example/ecosystem.

Writes one job trace with the Python embed SDK. It uses the same NDJSON schema,
lifecycle events and ``sdk``/``version`` fields as the Go gateway, so both
project directories can be queried with the same ``tracekit`` CLI.

    PYTHONPATH=sdk/python python3 example/ecosystem/worker.py --dir ./out/ecosystem/worker
"""

from __future__ import annotations

import argparse
import time

from tracekit_embed import Config, Dur, Int, Level, Str, Tracer


def run(directory: str, service: str) -> None:
    tracer = Tracer(Config(
        dir=directory,
        service=service,
        capacity=1024,
        min_level=Level.INFO,
    ))
    try:
        with tracer.span("job") as span:
            tracer.emit_span(span, Level.INFO, "job.claim",
                             Str("queue", "outbound"), Int("jobs", 1))
            started = time.perf_counter()
            tracer.emit_span(span, Level.INFO, "job.done",
                             Str("queue", "outbound"),
                             Dur("dur", max(0.0, time.perf_counter() - started)))
    finally:
        tracer.close()


def main() -> int:
    parser = argparse.ArgumentParser(description="tracekit Python worker sample")
    parser.add_argument("--dir", default="./out/ecosystem/worker",
                        help="NDJSON segment directory")
    parser.add_argument("--service", default="worker", help="root span name")
    args = parser.parse_args()
    run(args.dir, args.service)
    print("worker: wrote NDJSON to %s" % args.dir)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
