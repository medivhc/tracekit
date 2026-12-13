#!/usr/bin/env python3
"""Build a segment index, then stream filtered events to jsonl/csv/gzip.

The dataset is deterministic so the printed counters are stable. The script
shows the Python equivalents of the Go SDK's ``BuildIndex``/``LoadIndex`` and
``Export``/``ExportFile``:

    PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/cache_export.py --dir ./out

Without ``--dir`` both the segments and the exports live in temporary
directories that are removed on exit.
"""

from __future__ import annotations

import argparse
import os
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import (
    Config,
    Dur,
    Int,
    Level,
    Reader,
    Str,
    Tracer,
    default_segment_index_path,
)

EVENTS = (
    (Level.INFO, "queue.enqueue",
     (Str("queue", "inbound"), Int("len", 32), Dur("dur", 0.001))),
    (Level.WARN, "queue.drop",
     (Str("queue", "inbound"), Int("len", 64), Dur("dur", 0.002))),
    (Level.ERROR, "http.fail",
     (Str("route", "/items"), Int("status", 500), Dur("dur", 0.500))),
)


@contextmanager
def segment_dir(path):
    if path:
        yield path
    else:
        with tempfile.TemporaryDirectory() as tmp:
            yield tmp


def write_events(directory: str) -> None:
    tracer = Tracer(Config(
        dir=directory,
        service="cache-export-demo",
        capacity=128,
        flush_interval=0.01,
    ))
    try:
        for level, event, fields in EVENTS:
            tracer.emit(level, event, *fields)
    finally:
        tracer.close()


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    parser.add_argument("--out", default=None,
                        help="write exports here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory, segment_dir(args.out) as out_dir:
        write_events(directory)
        reader = Reader(directory)

        # Index every *.ndjson segment. BuildIndex only reads; save() persists
        # the cache atomically, and the CLI can reuse the same file with
        # ``tracekit query --index auto``.
        index = reader.build_index()
        index_path = default_segment_index_path(directory)
        index.save(index_path)
        loaded = reader.load_index(index_path)

        plain = reader.query(event="queue.*")
        indexed = reader.query(event="queue.*", index=loaded)
        print("indexed=%d path=%s" % (len(loaded.segments), index_path))
        print("plain=%d indexed=%d" % (len(plain), len(indexed)))

        jsonl_path = os.path.join(out_dir, "queue.jsonl")
        jsonl = reader.export_file(
            jsonl_path, event="queue.*", index=loaded, overwrite=True)
        print("jsonl written=%d bytes=%d path=%s" % (
            jsonl.written, jsonl.bytes, jsonl_path))

        csv_path = os.path.join(out_dir, "events.csv")
        csv_stats = reader.export_file(
            csv_path, event="queue.*", index=loaded, format="csv",
            overwrite=True, columns=["ts_ns", "level", "event", "kv"])
        print("csv written=%d bytes=%d path=%s" % (
            csv_stats.written, csv_stats.bytes, csv_path))

        gzip_path = os.path.join(out_dir, "queue.jsonl.gz")
        gzip_stats = reader.export_file(
            gzip_path, event="queue.*", index=loaded, gzip=True,
            overwrite=True)
        print("gzip written=%d bytes=%d path=%s" % (
            gzip_stats.written, gzip_stats.bytes, gzip_path))

    return 0


if __name__ == "__main__":
    sys.exit(main())
