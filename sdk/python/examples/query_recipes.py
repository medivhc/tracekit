#!/usr/bin/env python3
"""Runnable query cookbook for the Python read SDK.

The script writes a small, deterministic dataset and then runs the query
shapes a service usually needs first: event globs, numeric kv filters, level
filters, limits, trace correlation and streaming.

    PYTHONPATH=sdk/python python3 sdk/python/examples/query_recipes.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/query_recipes.py --dir ./out

Without ``--dir`` the script uses a temporary directory and removes it on exit.
All filters use the same semantics as ``tracekit query``; see
``docs/query-cli-guide.md`` for the CLI spelling.
"""

from __future__ import annotations

import argparse
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import Bool, Config, Dur, Int, Level, Reader, Str, Tracer

# The reader also sees span.start/span.end/trace.* lifecycle events. These
# prefixes isolate the application events written by this example.
CUSTOM_PREFIXES = ("http.", "db.", "queue.", "cache.", "worker.")


@contextmanager
def segment_dir(path):
    if path:
        yield path
    else:
        with tempfile.TemporaryDirectory() as tmp:
            yield tmp


def write_demo(directory: str) -> None:
    tracer = Tracer(Config(
        dir=directory,
        service="query-recipes",
        capacity=256,
        flush_interval=0.01,
    ))
    try:
        with tracer.span("http.request") as req:
            tracer.emit_span(
                req, Level.INFO, "http.request.end",
                Str("method", "GET"), Str("path", "/health"),
                Int("status", 200), Dur("dur", 0.005), Int("bytes", 512))
            with tracer.span("db.query") as db:
                tracer.emit_span(
                    db, Level.INFO, "db.query.end",
                    Str("table", "users"), Int("rows", 10), Dur("dur", 0.003))
            tracer.emit_span(
                req, Level.INFO, "queue.enqueue",
                Str("queue", "inbound"), Int("len", 64), Dur("dur", 0.001))

        with tracer.span("http.request") as req:
            tracer.emit_span(
                req, Level.WARN, "http.request.end",
                Str("method", "POST"), Str("path", "/orders"),
                Int("status", 404), Dur("dur", 0.012), Int("bytes", 128))
            with tracer.span("db.query") as db:
                tracer.emit_span(
                    db, Level.ERROR, "db.query.end",
                    Str("table", "orders"), Int("rows", 0),
                    Dur("dur", 0.080), Bool("ok", False))
            tracer.emit_span(
                req, Level.WARN, "queue.drop",
                Str("queue", "outbound"), Int("len", 8),
                Str("reason", "overflow"))

        with tracer.span("worker.job") as job:
            tracer.emit_span(
                job, Level.DEBUG, "cache.miss", Str("key", "user:42"))
            tracer.emit_span(
                job, Level.INFO, "worker.done",
                Int("items", 3), Dur("dur", 0.020))
    finally:
        tracer.close()


def is_custom(event) -> bool:
    return event.name.startswith(CUSTOM_PREFIXES)


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        write_demo(directory)
        reader = Reader(directory)

        # Iterating a Reader is equivalent to reader.scan(); it streams events
        # instead of allocating a list.
        custom = [event for event in reader if is_custom(event)]
        print("dataset events=%d segments=%d" % (len(custom), len(reader.files())))
        print("http.*: %d" % reader.count(event="http.*"))
        print("status>=400: %d" % reader.count(kv="status>=400"))
        print("warn or above: %d" % reader.count(min_level="warn"))
        print("exactly error: %d" % reader.count(levels=["error"]))
        print("queue.* len>=32: %d" % reader.count(
            event="queue.*", kv="len>=32"))
        print("limit 2 http.*: %d" % len(
            reader.query(event="http.*", limit=2)))
        print("events alias queue.*: %d" % len(
            reader.events(event="queue.*")))

        # Correlate from one failing child event back to its whole trace.
        failing = reader.query(event="db.query.end", levels=["error"])[0]
        trace_names = [
            event.name for event in reader.query(trace=failing.trace_id)
            if is_custom(event)
        ]
        print("trace events: %d [%s]" % (
            len(trace_names), ", ".join(trace_names)))

        # scan() returns an iterator, so the first match does not read ahead.
        first = next(reader.scan(event="http.*"))
        print("stream first http: %s" % first.name)
    return 0


if __name__ == "__main__":
    sys.exit(main())
