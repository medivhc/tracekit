#!/usr/bin/env python3
"""Micro-benchmark for the Python read SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_read.py

Generates a deterministic 20k-event NDJSON corpus once, then reports warm-cache
``scan``/``query``/filter/``limit``/``aggregate`` throughput. Absolute numbers
are trend data for ``docs/benchmarks.md``, not CI thresholds.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import statistics
import tempfile
import time

from tracekit_embed import QueryFilter, aggregate, query, rfc3339_ns, scan

BASE_NS = 1_797_037_200_000_000_000  # 2026-12-12T02:00:00Z
LEVELS = (
    ("info", 16),
    ("warn", 2),
    ("error", 1),
    ("debug", 1),
)


def _level(index: int) -> str:
    # Rotate the level slot so warn/error are not correlated with the event
    # kind (both would otherwise use index % 20 / index % 10).
    slot = (index * 7) % 20
    upto = 0
    for name, weight in LEVELS:
        upto += weight
        if slot < upto:
            return name
    return "info"


def _event(index: int) -> tuple[str, dict]:
    kind = index % 10
    if kind < 6:
        return "http.request", {
            "status": 200 + (index % 5) * 100,
            "dur": (index % 1000 + 1) * 1000,
            "bytes": 512 + index % 4096,
            "len": index % 64,
        }
    if kind < 8:
        return "queue.drop", {
            "len": index % 64,
            "dropped": index % 3 == 0,
            "dur": (index % 500 + 1) * 1000,
        }
    return "db.query", {
        "rows": index % 100,
        "dur": (index % 2000 + 1) * 1000,
        "ok": index % 7 != 0,
    }


def write_corpus(directory: str, events: int) -> dict:
    """Write the same deterministic corpus shape used by the Go benchmarks."""
    os.makedirs(directory, exist_ok=True)
    path = os.path.join(directory, "tracekit-bench.ndjson")
    lines = []
    for index in range(events):
        event, kv = _event(index)
        ts_ns = BASE_NS + index * 1_000_000
        payload = {
            "v": 1,
            "ts": rfc3339_ns(ts_ns),
            "ts_ns": ts_ns,
            "level": _level(index),
            "trace": "0x%x" % (0x9F2C0000 + index // 16),
            "span": "0x%x" % (index + 1),
            "parent": "0",
            "event": event,
            "kv": kv,
        }
        lines.append(json.dumps(payload, ensure_ascii=False, separators=(",", ":")))
    body = ("\n".join(lines) + "\n").encode("utf-8")
    with open(path, "wb") as fh:
        fh.write(body)
    return {
        "dir": directory,
        "path": path,
        "events": events,
        "bytes": len(body),
        "sha256": hashlib.sha256(body).hexdigest(),
    }


def measure(fn, runs: int):
    fn()  # warm the page cache and imports
    times = []
    matched = 0
    for _ in range(runs):
        start = time.perf_counter()
        matched = fn()
        times.append(time.perf_counter() - start)
    return matched, statistics.median(times), min(times), max(times)


def _count_scan(f: QueryFilter) -> int:
    total = 0
    for _ in scan(f):
        total += 1
    return total


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--events", type=int, default=20_000)
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--dir", default="",
                        help="corpus directory (default: temporary directory)")
    parser.add_argument("--keep", action="store_true", help="keep the corpus")
    args = parser.parse_args()

    work = args.dir
    if not work:
        work = tempfile.mkdtemp(prefix="tracekit-python-bench-")
    spec = write_corpus(work, args.events)
    print("corpus events=%d bytes=%d sha256=%s"
          % (spec["events"], spec["bytes"], spec["sha256"]))
    print()
    print("| 场景 | 命中 | 中位耗时 | 吞吐 |")
    print("| --- | ---: | ---: | ---: |")

    cases = (
        ("scan-all", QueryFilter(dir=work), _count_scan, "events"),
        ("query-all", QueryFilter(dir=work),
         lambda f: len(query(f)), "events"),
        ("query-filtered", QueryFilter(dir=work, min_level="warn", event="http.*"),
         lambda f: len(query(f)), "events"),
        ("query-limit100", QueryFilter(dir=work, limit=100),
         lambda f: len(query(f)), "queries"),
        ("agg-p95-dur", QueryFilter(dir=work, event="http.*"),
         lambda f: aggregate(f, mode="p95", field="dur").events, "events"),
    )
    for name, filt, fn, unit in cases:
        matched, median, low, high = measure(lambda: fn(filt), args.runs)
        if unit == "events":
            # All non-limit cases scan the whole corpus, so throughput uses
            # input events (not only matches), matching docs/benchmarks §2.
            rate = args.events / median if median else float("inf")
            throughput = "%.0f events/s" % rate
        else:
            throughput = "%.0f queries/s" % (1.0 / median if median else float("inf"))
        print("| %s | %d | %.2f ms | %s |" % (
            name, matched, median * 1000, throughput))
        print("# range: %.2f–%.2f ms over %d runs" % (
            low * 1000, high * 1000, args.runs))

    if not args.keep and not args.dir:
        import shutil
        shutil.rmtree(work, ignore_errors=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
