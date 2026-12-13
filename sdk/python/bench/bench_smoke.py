#!/usr/bin/env python3
"""Lightweight key-path benchmark for the Python embed SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_smoke.py --quick

Covers the three paths a Python caller actually hits:

* ``emit``  - ``Tracer.emit`` into the bounded ring (memory + NDJSON sink);
* ``query`` - ``scan``/``query``/``limit``/``aggregate`` over a deterministic
  corpus, using the same generator as ``bench_read.py``;
* ``stats`` - ``Tracer.stats()`` at empty and full ring occupancy.

Defaults are sized to finish in a few seconds and every run asserts basic
counter invariants, so this doubles as a benchmark smoke test. Absolute
numbers are trend data for ``docs/benchmarks.md``, never CI thresholds.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import statistics
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
if HERE not in sys.path:
    sys.path.insert(0, HERE)

from bench_read import _count_scan, measure, write_corpus  # noqa: E402

from tracekit_embed import (  # noqa: E402
    Bool,
    Config,
    Int,
    Level,
    QueryFilter,
    Str,
    Tracer,
    aggregate,
    query,
)

FIELDS = (Str("queue", "inbound"), Int("len", 42), Bool("sampled", False))

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def _emit_once(count: int, config: Config):
    tracer = Tracer(config)
    try:
        base = tracer.stats().emitted  # internal trace.start/span.start events
        start = time.perf_counter()
        for _ in range(count):
            tracer.emit(Level.INFO, "queue.enqueue", *FIELDS)
        elapsed = time.perf_counter() - start
    finally:
        tracer.flush()
        tracer.close()
    return elapsed, tracer.stats(), base


def bench_emit(label: str, count: int, runs: int, persist_dir: str = "") -> dict:
    if persist_dir:
        config = Config(dir=persist_dir, capacity=65536, segment_bytes=64 << 20)
    else:
        config = Config(capacity=65536)

    elapsed, stats, base = _emit_once(count, config)  # warm-up
    samples = []
    for _ in range(runs):
        elapsed, stats, base = _emit_once(count, config)
        samples.append(elapsed)

    median = statistics.median(samples)
    result = {
        "label": label,
        "count": count,
        "median_us_per_event": median / count * 1e6 if count else 0.0,
        "events_per_second": count / median if median else float("inf"),
        "min_s": min(samples),
        "max_s": max(samples),
        "emitted": stats.emitted - base,
        "internal_events": base,
        "dropped": stats.dropped,
        "written": stats.written,
        "write_errors": stats.write_errors,
    }
    _say("%-8s n=%-7d %8.2f us/event  %10.0f events/s  dropped=%-6d written=%d"
         % (label, count, result["median_us_per_event"],
            result["events_per_second"], stats.dropped, stats.written))
    return result


def bench_query(events: int, runs: int, work: str, keep: bool) -> dict:
    spec = write_corpus(work, events)
    _say("corpus  events=%d bytes=%d sha256=%s"
         % (spec["events"], spec["bytes"], spec["sha256"]))
    _say()
    _say("%-18s %8s %12s %16s" % ("case", "hits", "median", "input throughput"))

    cases = (
        ("scan-all", QueryFilter(dir=work), _count_scan, "events"),
        ("query-filtered", QueryFilter(dir=work, min_level="warn", event="http.*"),
         lambda f: len(query(f)), "events"),
        ("query-limit100", QueryFilter(dir=work, limit=100),
         lambda f: len(query(f)), "queries"),
        ("agg-p95-dur", QueryFilter(dir=work, event="http.*"),
         lambda f: aggregate(f, mode="p95", field="dur").events, "events"),
    )
    results = {}
    for name, filt, fn, unit in cases:
        matched, median, low, high = measure(lambda: fn(filt), runs)
        if unit == "events":
            rate = events / median if median else float("inf")
            display = "%.0f events/s" % rate
        else:
            rate = 1.0 / median if median else float("inf")
            display = "%.0f queries/s" % rate
        results[name] = {
            "hits": matched,
            "median_ms": median * 1000,
            "min_ms": low * 1000,
            "max_ms": high * 1000,
            "throughput": rate,
            "unit": unit,
        }
        _say("%-18s %8d %9.2f ms %16s"
             % (name, matched, median * 1000, display))

    if not keep:
        import shutil
        shutil.rmtree(work, ignore_errors=True)
    return {"corpus": spec, "cases": results}


def _stats_once(capacity: int, occupancy: int, calls: int):
    tracer = Tracer(Config(capacity=capacity))
    try:
        base = tracer.stats().emitted
        for _ in range(occupancy):
            tracer.emit(Level.INFO, "queue.enqueue", *FIELDS)
        start = time.perf_counter()
        stats = None
        for _ in range(calls):
            stats = tracer.stats()
        elapsed = time.perf_counter() - start
    finally:
        tracer.close()
    return elapsed / calls if calls else 0.0, stats, base


def bench_stats(capacity: int, calls: int, runs: int) -> dict:
    results = {}
    _say()
    _say("%-30s %10s %14s" % ("stats()", "median", "calls/s"))
    for label, occupancy in (("empty", 0), ("full", capacity)):
        def once(occupancy=occupancy):
            elapsed, stats, base = _stats_once(capacity, occupancy, calls)
            return elapsed, stats, base

        elapsed, stats, base = once()  # warm-up
        samples = []
        for _ in range(runs):
            elapsed, stats, base = once()
            samples.append(elapsed)

        median = statistics.median(samples)
        results[label] = {
            "occupancy": occupancy,
            "calls": calls,
            "median_us_per_call": median * 1e6,
            "calls_per_second": 1.0 / median if median else float("inf"),
            "ring_len": stats.ring_len,
            "emitted": stats.emitted - base,
        }
        # ``ring_len`` is the observed occupancy, not the requested one: even an
        # "empty" tracer holds the internal trace.start/span.start events.
        _say("%-30s %9.2f us %14.0f"
             % ("%s (occupancy=%d, ring_len=%d)"
                % (label, occupancy, results[label]["ring_len"]),
                median * 1e6, results[label]["calls_per_second"]))
    return {"capacity": capacity, "calls": calls, "cases": results}


def _fail(problems, condition: bool, message: str) -> None:
    if not condition:
        problems.append(message)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--emit-count", type=int, default=100_000)
    parser.add_argument("--persist-count", type=int, default=50_000)
    parser.add_argument("--events", type=int, default=20_000)
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--stats-capacity", type=int, default=4096)
    parser.add_argument("--stats-calls", type=int, default=2_000)
    parser.add_argument("--dir", default="",
                        help="corpus directory (default: temporary directory)")
    parser.add_argument("--keep", action="store_true", help="keep the corpus")
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary")
    parser.add_argument("--skip-persist", action="store_true",
                        help="skip the NDJSON sink emit case")
    args = parser.parse_args()

    global _LOG
    if args.json:
        _LOG = sys.stderr

    if args.runs < 1:
        parser.error("--runs must be >= 1")
    if args.stats_calls < 1:
        parser.error("--stats-calls must be >= 1")
    if args.emit_count < 0 or args.persist_count < 0 or args.events < 1:
        parser.error("--emit-count/--persist-count must be >= 0 and --events >= 1")

    if args.quick:
        args.emit_count = min(args.emit_count, 20_000)
        args.persist_count = min(args.persist_count, 10_000)
        args.events = min(args.events, 2_000)
        args.stats_calls = min(args.stats_calls, 200)
        args.runs = 1

    work = args.dir or tempfile.mkdtemp(prefix="tracekit-pysdk-smoke-")
    problems = []
    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "emit": {},
        "query": {},
        "stats": {},
    }

    _say("== emit ==")
    memory = bench_emit("memory", args.emit_count, args.runs)
    summary["emit"]["memory"] = memory
    _fail(problems, args.emit_count <= memory["emitted"] <= args.emit_count + 2,
          "memory emitted=%d want %d..%d"
          % (memory["emitted"], args.emit_count, args.emit_count + 2))

    if not args.skip_persist:
        with tempfile.TemporaryDirectory(prefix="tracekit-pysdk-smoke-out-") as out:
            persist = bench_emit("persist", args.persist_count, args.runs, out)
        summary["emit"]["persist"] = persist
        _fail(problems, persist["write_errors"] == 0,
              "persist write_errors=%d" % persist["write_errors"])
        _fail(problems, persist["written"] >= persist["count"],
              "persist written=%d want >= %d"
              % (persist["written"], persist["count"]))

    _say()
    _say("== query ==")
    query_summary = bench_query(args.events, args.runs, work,
                                keep=args.keep or bool(args.dir))
    summary["query"] = query_summary
    cases = query_summary["cases"]
    _fail(problems, cases["scan-all"]["hits"] == args.events,
          "scan-all hits=%d want %d" % (cases["scan-all"]["hits"], args.events))
    _fail(problems,
          cases["query-limit100"]["hits"] == min(100, args.events),
          "query-limit100 hits=%d" % cases["query-limit100"]["hits"])
    _fail(problems, cases["agg-p95-dur"]["hits"] > 0,
          "agg-p95-dur produced no samples")

    _say()
    _say("== stats ==")
    stats_summary = bench_stats(args.stats_capacity, args.stats_calls, args.runs)
    summary["stats"] = stats_summary
    full = stats_summary["cases"]["full"]
    _fail(problems, full["ring_len"] == args.stats_capacity,
          "stats full ring_len=%d want %d"
          % (full["ring_len"], args.stats_capacity))
    _fail(problems, full["emitted"] == args.stats_capacity,
          "stats full emitted=%d" % full["emitted"])

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True))
    if problems:
        for problem in problems:
            print("bench_smoke: FAIL: %s" % problem, file=sys.stderr)
        return 1
    _say()
    _say("bench_smoke: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
