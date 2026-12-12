#!/usr/bin/env python3
"""End-to-end Python SDK demo: write events, then read them back.

    PYTHONPATH=sdk/python python3 sdk/python/examples/query_demo.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/query_demo.py --dir ./out

Without ``--dir`` the demo uses a temporary directory and removes it on exit.
The same calls work for segments written by the Go SDK because both languages
share the NDJSON wire format.
"""

from __future__ import annotations

import argparse
import json
import os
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


def write_demo(directory: str) -> Tracer:
    tracer = Tracer(Config(dir=directory, service="query-demo", capacity=256))
    tracer.emit(Level.INFO, "demo.start", Str("lang", "python"))
    with tracer.span("queue.batch") as span:
        tracer.emit_span(span, Level.INFO, "queue.enqueue",
                         Str("queue", "inbound"), Int("len", 32),
                         Dur("dur", 0.0008))
        tracer.emit_span(span, Level.INFO, "queue.enqueue",
                         Str("queue", "inbound"), Int("len", 128),
                         Dur("dur", 0.0032))
        tracer.emit_span(span, Level.WARN, "queue.drop",
                         Str("queue", "outbound"), Int("len", 8))
    tracer.emit(Level.INFO, "demo.stop")
    tracer.close()
    return tracer


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        tracer = write_demo(directory)
        stats = tracer.stats()
        print("wrote events=%d segments=%d dir=%s" %
              (stats.written, stats.segments, directory))
        print()

        reader = Reader(directory)
        print("segments:", [os.path.basename(name) for name in reader.files()])
        print("all events:", reader.count())
        print("queue.*:",
              [ev.name for ev in reader.query(event="queue.*")])
        print("queue.* len>=64:",
              [(ev.name, ev.kv["len"])
               for ev in reader.query(event="queue.*", kv="len>=64")])
        print("warn or above:",
              [ev.name for ev in reader.query(min_level="warn")])

        avg = reader.aggregate(mode="avg", field="dur", event="queue.enqueue")
        p95 = reader.aggregate(mode="p95", field="dur", event="queue.enqueue")
        print("avg dur:", json.dumps(avg.to_dict(), separators=(",", ":")))
        print("p95 dur:", json.dumps(p95.to_dict(), separators=(",", ":")))
        print()

        first = reader.query(event="queue.*", limit=1)[0]
        print("trace correlation:")
        for event in reader.query(trace=first.trace_id):
            print(" ", event.name, event.trace, "span=" + event.span)
    return 0


if __name__ == "__main__":
    sys.exit(main())
