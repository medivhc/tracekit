#!/usr/bin/env python3
"""Runnable example for the Python SQLite history bridge (T-47).

Writes a small deterministic NDJSON segment, ingests it with the shared Go
SQLite schema, then queries and summarizes it through ``tracekit_embed.bridge``.
"""

from __future__ import annotations

import argparse
import json
import os

from tracekit_embed import rfc3339_ns
from tracekit_embed.bridge import Store


def _line(ts_ns, level, event, kv):
    return json.dumps({
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x1",
        "span": "0x2",
        "parent": "0",
        "event": event,
        "kv": kv,
    }, separators=(",", ":"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default="./tracekit-bridge-demo")
    args = parser.parse_args()

    os.makedirs(args.dir, exist_ok=True)
    segment = os.path.join(args.dir, "seg-0001.ndjson")
    db_path = os.path.join(args.dir, "bridge.db")
    base = 1_700_000_000_000_000_000
    with open(segment, "w", encoding="utf-8", newline="\n") as fh:
        for line in (
            _line(base, "info", "http.request", {"path": "/a", "status": 200}),
            _line(base + 1_000_000, "warn", "http.request",
                  {"path": "/b", "status": 404}),
            _line(base + 2_000_000, "info", "queue.enqueue", {"len": 32}),
            _line(base + 3_000_000, "error", "queue.drop",
                  {"len": 64, "reason": "overflow"}),
        ):
            fh.write(line + "\n")

    with Store(db_path) as store:
        result = store.sync(segment)
        http = store.query(event="http.*")
        warn = store.query(min_level="warn")
        stats = store.stats()
        print("synced=%d inserted=%d duplicates=%d skipped=%d" % (
            result.lines, result.inserted, result.duplicates, result.skipped))
        print("http.*=%d" % len(http))
        print("warn+=%d names=%s" % (
            len(warn), ",".join(event.name for event in warn)))
        print("db=%s events=%d sources=%d bytes=%d" % (
            stats.path, stats.events, stats.sources, stats.bytes))
        print("source_offset=%d line_no=%d" % (
            store.sources()[0].offset, store.sources()[0].line_no))


if __name__ == "__main__":
    main()
