#!/usr/bin/env python3
"""Micro-benchmark for the Python embed SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py --quick --json

Reports emit throughput for the memory-only and NDJSON-backed paths. The
Python SDK is convenience-first; hot data-plane services should use the Go
SDK's allocation-free path instead. The ``--json`` document is consumed by
dashboards and contract tests, so keep its shape stable.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import sys
import tempfile
import time

from tracekit_embed import Bool, Config, Int, Level, Str, Tracer

FIELDS = (Str("queue", "inbound"), Int("len", 42), Bool("sampled", False))

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def run(label: str, count: int, config: Config) -> dict:
    tracer = Tracer(config)
    base = tracer.stats().emitted  # internal trace.start/span.start events
    start = time.perf_counter()
    for _ in range(count):
        tracer.emit(Level.INFO, "queue.enqueue", *FIELDS)
    elapsed = time.perf_counter() - start
    tracer.flush()
    tracer.close()
    stats = tracer.stats()
    rate = count / elapsed if elapsed else 0.0
    result = {
        "label": label,
        "count": count,
        "median_us_per_event": elapsed / count * 1e6 if count else 0.0,
        "events_per_second": rate,
        "min_s": elapsed,
        "max_s": elapsed,
        "emitted": stats.emitted - base,
        "internal_events": base,
        "dropped": stats.dropped,
        "written": stats.written,
        "write_errors": stats.write_errors,
    }
    _say("%-12s n=%-8d %8.0f events/s  %6.2f us/event  dropped=%d written=%d" % (
        label, count, rate, result["median_us_per_event"],
        stats.dropped, stats.written))
    return result


def _fail(problems, condition: bool, message: str) -> None:
    if not condition:
        problems.append(message)


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke")
    parser.add_argument("--count", type=int, default=100_000)
    parser.add_argument("--persist-count", type=int, default=50_000)
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary")
    args = parser.parse_args()

    if args.json:
        _LOG = sys.stderr
    if args.count < 1:
        parser.error("--count must be >= 1")
    if args.persist_count < 1:
        parser.error("--persist-count must be >= 1")
    if args.quick:
        args.count = min(args.count, 20_000)
        args.persist_count = min(args.persist_count, 10_000)

    problems = []
    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "cases": {},
    }
    summary["cases"]["memory"] = run(
        "memory", args.count, Config(capacity=65536))
    with tempfile.TemporaryDirectory(prefix="tracekit-pyemit-bench-") as tmp:
        summary["cases"]["persist"] = run(
            "persist", args.persist_count,
            Config(dir=os.path.join(tmp, "out"), capacity=65536,
                   segment_bytes=64 << 20))

    memory = summary["cases"]["memory"]
    persist = summary["cases"]["persist"]
    _fail(problems, memory["emitted"] >= args.count,
          "memory emitted=%d want >= %d" % (memory["emitted"], args.count))
    _fail(problems, persist["write_errors"] == 0,
          "persist write_errors=%d" % persist["write_errors"])
    _fail(problems, persist["written"] >= args.persist_count,
          "persist written=%d want >= %d"
          % (persist["written"], args.persist_count))

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True, allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_emit: FAIL: %s" % problem, file=sys.stderr)
        return 1
    if args.json:
        _say("bench_emit: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
