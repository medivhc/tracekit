#!/usr/bin/env python3
"""Read one trace and render its span hierarchy.

This is the correlation workflow behind ``--trace``: find an interesting
event, ask the reader for every event with the same trace id, then rebuild the
parent/child tree from ``span`` and ``parent`` ids.

    PYTHONPATH=sdk/python python3 sdk/python/examples/trace_timeline.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/trace_timeline.py --dir ./out

The timeline omits ``trace.start``/``trace.stop`` bookkeeping events and the
real duration on ``span.end`` so the output stays deterministic; business
events keep the ``dur`` values written by the example.
"""

from __future__ import annotations

import argparse
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import Config, Dur, Int, Level, Reader, Str, Tracer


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
        service="trace-timeline",
        capacity=256,
        flush_interval=0.01,
    ))
    try:
        with tracer.span("http.request", parent=tracer.root) as request:
            tracer.emit_span(
                request, Level.INFO, "http.request.end",
                Str("method", "GET"), Str("path", "/api/items"),
                Int("status", 200), Dur("dur", 0.012), Int("bytes", 2048))
            with tracer.span("db.query") as db:
                tracer.emit_span(
                    db, Level.INFO, "db.query.end",
                    Str("table", "items"), Int("rows", 10),
                    Dur("dur", 0.008))
            with tracer.span("cache.lookup") as cache:
                tracer.emit_span(
                    cache, Level.INFO, "cache.miss",
                    Str("key", "items:list"))
            tracer.emit_span(
                request, Level.INFO, "http.response",
                Int("status", 200), Int("bytes", 2048))
    finally:
        tracer.close()


def depth_of(event, parents) -> int:
    depth = 0
    parent = event.parent_id
    seen = set()
    while parent and parent not in seen:
        seen.add(parent)
        depth += 1
        parent = parents.get(parent, 0)
    return depth


def describe(event) -> str:
    if event.name == "span.start":
        return "span.start name=%s" % event.kv.get("name", "")
    if event.name == "span.end":
        # The context manager records real wall-clock elapsed time here, which
        # differs on every run; the hierarchy is the interesting part.
        return "span.end"
    parts = [event.name]
    for key in ("status", "table", "rows", "key", "bytes"):
        if key in event.kv:
            parts.append("%s=%s" % (key, event.kv[key]))
    if "dur" in event.kv:
        parts.append("dur=%gms" % (float(event.kv["dur"]) / 1e6))
    return " ".join(parts)


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        write_demo(directory)
        reader = Reader(directory)

        request = reader.query(event="http.request.end")[0]
        events = [
            event for event in reader.query(trace=request.trace_id)
            if event.name not in ("trace.start", "trace.stop")
        ]
        parents = {
            event.span_id: event.parent_id
            for event in events if event.name == "span.start"
        }
        spans = sum(1 for event in events if event.name == "span.start")
        print("trace timeline: events=%d spans=%d" % (len(events), spans))
        for event in events:
            print("  " + "  " * depth_of(event, parents) + describe(event))
    return 0


if __name__ == "__main__":
    sys.exit(main())
