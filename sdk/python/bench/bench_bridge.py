#!/usr/bin/env python3
"""Micro-benchmark for the Python SQLite history bridge.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_bridge.py --quick --json

Builds the same deterministic 20k-event corpus as ``bench_read.py``, then
measures cold ingest into a fresh SQLite database plus warm queries over a
seeded database. ``query-filtered`` exercises event glob matching,
``query-exact`` exercises exact-event pushdown into SQL, and ``query-levels``
covers the exact level set. Each query shape also has a ``-stats`` variant
that calls ``query_with_stats`` and verifies the returned ``ScanStats``
candidate/match counters against the same corpus. Absolute numbers are trend
data for ``docs/benchmarks.md``, never CI thresholds. The ``--json`` document
is consumed by dashboards and contract tests, so keep its shape stable.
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
from typing import Any, Dict, List

from bench_read import _event, _level, measure, write_corpus
from tracekit_embed.bridge import Store

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout

_LEVEL_RANK = {"trace": 0, "debug": 1, "info": 2, "warn": 3, "error": 4, "fatal": 5}


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def _remove_db(path: str) -> None:
    for suffix in ("", "-wal", "-shm"):
        try:
            os.remove(path + suffix)
        except FileNotFoundError:
            pass


def _expected_counts(events: int) -> Dict[str, Dict[str, int]]:
    """Return expected (hits, candidate lines) for each query shape."""
    warn_glob = 0
    warn_exact = 0
    warn_plus = 0
    exact_levels = 0
    for index in range(events):
        level = _level(index)
        name, _ = _event(index)
        is_warn_plus = _LEVEL_RANK[level] >= _LEVEL_RANK["warn"]
        if is_warn_plus:
            warn_plus += 1
            if name.startswith("http."):
                warn_glob += 1
        if name == "http.request":
            warn_exact += 1
        if level in ("warn", "error"):
            exact_levels += 1
    limited = min(100, events)
    return {
        "query-all": {"hits": events, "lines": events},
        # min_level=warn is pushed to SQL, so every warn+ row is a candidate;
        # the event glob is applied after decode.
        "query-filtered": {"hits": warn_glob, "lines": warn_plus},
        # Exact event and exact levels sets are pushed to SQL, so candidate
        # lines equal delivered matches.
        "query-exact": {"hits": warn_exact, "lines": warn_exact},
        "query-levels": {"hits": exact_levels, "lines": exact_levels},
        "query-limit100": {"hits": limited, "lines": limited},
    }


def _check_stats(
    problems: List[str],
    name: str,
    hits: int,
    stats: Any,
    want: Dict[str, int],
) -> None:
    payload = stats.to_dict()
    _fail(problems, hits == want["hits"],
          "%s hits=%d want %d" % (name, hits, want["hits"]))
    _fail(problems, payload.get("matched") == want["hits"],
          "%s stats.matched=%r want %d"
          % (name, payload.get("matched"), want["hits"]))
    _fail(problems, payload.get("lines") == want["lines"],
          "%s stats.lines=%r want %d"
          % (name, payload.get("lines"), want["lines"]))
    for field in ("files", "index_skipped", "skipped", "bad_lines"):
        _fail(problems, payload.get(field) == 0,
              "%s stats.%s=%r want 0"
              % (name, field, payload.get(field)))


def _ingest_case(
    corpus_path: str,
    events: int,
    work: str,
    runs: int,
    keep: bool,
    problems: List[str],
) -> Dict[str, Any]:
    """Measure open+sync on fresh databases, excluding close from the timer."""
    times: List[float] = []
    last = None
    for index in range(runs + 1):
        db_path = os.path.join(work, "bridge-ingest-%d.db" % index)
        _remove_db(db_path)
        store = Store(db_path)
        try:
            started = time.perf_counter()
            last = store.sync(corpus_path)
            elapsed = time.perf_counter() - started
        finally:
            store.close()
        if not keep:
            _remove_db(db_path)
        if last.inserted != events or last.duplicates != 0 or last.skipped != 0:
            problems.append(
                "ingest-sync inserted=%d duplicates=%d skipped=%d"
                % (last.inserted, last.duplicates, last.skipped)
            )
        if index == 0:
            continue  # warm the import/code paths like measure()
        times.append(elapsed)

    median = statistics.median(times)
    _say("| ingest-sync | %d | %.2f ms | %.0f events/s |" % (
        last.inserted, median * 1000, events / median if median else 0.0))
    _say("# range: %.2f–%.2f ms over %d runs" % (
        min(times) * 1000, max(times) * 1000, runs))
    return {
        "hits": last.inserted,
        "median_ms": median * 1000,
        "min_ms": min(times) * 1000,
        "max_ms": max(times) * 1000,
        "throughput": events / median if median else 0.0,
        "unit": "events",
    }


def _fail(problems, condition: bool, message: str) -> None:
    if not condition:
        problems.append(message)


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--events", type=int, default=20_000)
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--dir", default="",
                        help="work directory (default: temporary directory)")
    parser.add_argument("--keep", action="store_true",
                        help="keep the generated corpus and databases")
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary")
    args = parser.parse_args()

    if args.json:
        _LOG = sys.stderr
    if args.runs < 1:
        parser.error("--runs must be >= 1")
    if args.events < 1:
        parser.error("--events must be >= 1")
    if args.quick:
        args.events = min(args.events, 2_000)
        args.runs = 1

    work = args.dir
    if not work:
        work = tempfile.mkdtemp(prefix="tracekit-bridge-bench-")
    corpus_dir = os.path.join(work, "corpus")
    spec = write_corpus(corpus_dir, args.events)
    _say("corpus events=%d bytes=%d sha256=%s"
         % (spec["events"], spec["bytes"], spec["sha256"]))
    _say()
    _say("| 场景 | 命中 | 中位耗时 | 吞吐 |")
    _say("| --- | ---: | ---: | ---: |")

    problems: List[str] = []
    expected = _expected_counts(args.events)
    cases: Dict[str, Dict[str, Any]] = {}
    query_db = os.path.join(work, "bridge-query.db")
    _remove_db(query_db)
    seed = Store(query_db)
    try:
        seeded = seed.sync(spec["path"])
    finally:
        seed.close()
    _fail(problems, seeded.inserted == args.events,
          "seed inserted=%d want %d" % (seeded.inserted, args.events))
    _fail(problems, seeded.skipped == 0,
          "seed skipped=%d want 0" % seeded.skipped)

    summary: Dict[str, Any] = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "events": args.events,
        "runs": args.runs,
        "corpus": spec,
        "cases": cases,
    }

    cases["ingest-sync"] = _ingest_case(
        spec["path"], args.events, work, args.runs, args.keep, problems)

    store = Store(query_db)
    try:
        measurements = (
            ("query-all", lambda: len(store.query()), "events", None),
            ("query-all-stats", lambda: store.query_with_stats(), "events",
             "query-all"),
            ("query-filtered",
             lambda: len(store.query(min_level="warn", event="http.*")),
             "events", None),
            ("query-filtered-stats",
             lambda: store.query_with_stats(min_level="warn", event="http.*"),
             "events", "query-filtered"),
            ("query-exact", lambda: len(store.query(event="http.request")),
             "events", None),
            ("query-exact-stats",
             lambda: store.query_with_stats(event="http.request"),
             "events", "query-exact"),
            ("query-levels",
             lambda: len(store.query(levels=["warn", "error"])), "events",
             None),
            ("query-levels-stats",
             lambda: store.query_with_stats(levels=["warn", "error"]),
             "events", "query-levels"),
            ("query-limit100", lambda: len(store.query(limit=100)), "queries",
             None),
            ("query-limit100-stats",
             lambda: store.query_with_stats(limit=100), "queries",
             "query-limit100"),
            ("stats", lambda: store.stats().events, "queries", None),
        )
        for name, fn, unit, stats_key in measurements:
            holder: Dict[str, Any] = {}
            if stats_key is not None:
                def measure_fn(fn=fn, holder=holder):
                    events, stats = fn()
                    holder["stats"] = stats
                    return len(events)
            else:
                measure_fn = fn
            hits, median, low, high = measure(measure_fn, args.runs)
            rate = (args.events / median if unit == "events" else 1.0 / median) \
                if median else 0.0
            throughput = ("%.0f events/s" if unit == "events"
                          else "%.0f queries/s") % rate
            cases[name] = {
                "hits": hits,
                "median_ms": median * 1000,
                "min_ms": low * 1000,
                "max_ms": high * 1000,
                "throughput": rate,
                "unit": unit,
            }
            if stats_key is not None:
                _check_stats(problems, name, hits, holder["stats"],
                             expected[stats_key])
            _say("| %s | %d | %.2f ms | %s |" % (
                name, hits, median * 1000, throughput))
            _say("# range: %.2f–%.2f ms over %d runs" % (
                low * 1000, high * 1000, args.runs))
    finally:
        store.close()

    _fail(problems, cases["ingest-sync"]["hits"] == args.events,
          "ingest-sync hits=%d want %d"
          % (cases["ingest-sync"]["hits"], args.events))
    for name, counts in expected.items():
        _fail(problems, cases[name]["hits"] == counts["hits"],
              "%s hits=%d want %d"
              % (name, cases[name]["hits"], counts["hits"]))
    _fail(problems, cases["stats"]["hits"] == args.events,
          "stats hits=%d want %d" % (cases["stats"]["hits"], args.events))

    if not args.keep and not args.dir:
        import shutil
        shutil.rmtree(work, ignore_errors=True)

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True, allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_bridge: FAIL: %s" % problem, file=sys.stderr)
        return 1
    _say("bench_bridge: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
