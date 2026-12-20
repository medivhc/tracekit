#!/usr/bin/env python3
"""Micro-benchmark for the Python read-side group aggregation (T-61).

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_agg_groups.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_agg_groups.py --quick --json

Generates a deterministic 20k-event NDJSON corpus, then measures
``aggregate_groups`` shapes that stress different parts of the grouping path: a
handful of level/event groups, one percentile slice per group, and many distinct
``kv:path`` keys. Every case is validated against an independent tally of the
generator before it is timed, so a wrong accumulator cannot make the benchmark
look fast.

Absolute numbers are trend data for ``docs/benchmarks.md``, not CI thresholds.
The ``--json`` document is consumed by dashboards and contract tests, so keep
its shape stable.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import statistics
import sys
import tempfile
import time
from typing import Callable, Dict, List, Tuple

from tracekit_embed import QueryFilter, aggregate_groups, rfc3339_ns, scan

BASE_NS = 1_797_037_200_000_000_000  # 2026-12-12T02:00:00Z

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def level_of(index: int) -> str:
    """Rotate warn/error/debug independently of the event family."""
    slot = (index * 7) % 20
    upto = 0
    for name, weight in (("info", 16), ("warn", 2), ("error", 1), ("debug", 1)):
        upto += weight
        if slot < upto:
            return name
    return "info"


def path_of(index: int) -> str:
    return "/api/v1/items/%d" % (index % 1000)


def event_of(index: int) -> Tuple[str, dict]:
    kind = index % 10
    dur = (index % 1000 + 1) * 1000
    if kind < 6:
        return "http.request", {
            "path": path_of(index),
            "status": 200 + (index % 5) * 100,
            "dur": dur,
            "bytes": 512 + index % 4096,
        }
    if kind < 8:
        return "queue.drop", {
            "len": index % 64,
            "dropped": index % 3 == 0,
            "dur": dur,
        }
    return "db.query", {
        "rows": index % 100,
        "dur": dur,
        "ok": index % 7 != 0,
    }


def write_corpus(directory: str, events: int) -> dict:
    os.makedirs(directory, exist_ok=True)
    path = os.path.join(directory, "tracekit-agg-groups.ndjson")
    lines = []
    for index in range(events):
        name, kv = event_of(index)
        ts_ns = BASE_NS + index * 1_000_000
        payload = {
            "v": 1,
            "ts": rfc3339_ns(ts_ns),
            "ts_ns": ts_ns,
            "level": level_of(index),
            "trace": "0x%x" % (0x9F2C0000 + index // 16),
            "span": "0x%x" % (index + 1),
            "parent": "0",
            "event": name,
            "kv": kv,
        }
        lines.append(json.dumps(payload, ensure_ascii=False,
                                separators=(",", ":")))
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


def oracle(events: int) -> Dict[str, Dict[str, int]]:
    """Tally the generator directly, sharing no code with aggregate_groups."""
    level: Dict[str, int] = {}
    event: Dict[str, int] = {}
    path: Dict[str, int] = {}
    for index in range(events):
        name = level_of(index)
        level[name] = level.get(name, 0) + 1
        event_name = event_of(index)[0]
        event[event_name] = event.get(event_name, 0) + 1
        if event_name == "http.request":
            key = path_of(index)
            path[key] = path.get(key, 0) + 1
    return {"level": level, "event": event, "kv:path": path}


def measure(fn: Callable[[], int], runs: int) -> Tuple[int, float, float, float]:
    fn()  # warm the page cache and imports
    times: List[float] = []
    rows = 0
    for _ in range(runs):
        start = time.perf_counter()
        rows = fn()
        times.append(time.perf_counter() - start)
    return rows, statistics.median(times), min(times), max(times)


def _fail(problems: List[str], condition: bool, message: str) -> None:
    if not condition:
        problems.append(message)


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--events", type=int, default=20_000)
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--dir", default="",
                        help="corpus directory (default: temporary directory)")
    parser.add_argument("--keep", action="store_true", help="keep the corpus")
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

    work = args.dir or tempfile.mkdtemp(prefix="tracekit-agg-groups-bench-")
    spec = write_corpus(work, args.events)
    _say("corpus events=%d bytes=%d sha256=%s"
         % (spec["events"], spec["bytes"], spec["sha256"]))
    _say()

    want = oracle(args.events)
    cases = (
        ("groups-count-level", QueryFilter(dir=work), "count", "",
         "level", want["level"]),
        ("groups-count-event", QueryFilter(dir=work), "count", "",
         "event", want["event"]),
        ("groups-p95-dur-level", QueryFilter(dir=work), "p95", "dur",
         "level", want["level"]),
        ("groups-count-kv-path", QueryFilter(dir=work, event="http.request"),
         "count", "", "kv:path", want["kv:path"]),
    )

    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "events": args.events,
        "runs": args.runs,
        "corpus": spec,
        "cases": {},
    }
    problems: List[str] = []
    _say("| 场景 | 组数 | 中位耗时 | 扫描吞吐 |")
    _say("| --- | ---: | ---: | ---: |")

    for name, filt, mode, field, group_by, expected in cases:
        expected_rows = len(expected)

        def run(filt=filt, mode=mode, field=field, group_by=group_by,
                expected_rows=expected_rows, name=name) -> int:
            rows = aggregate_groups(filt, mode=mode, field=field,
                                    group_by=group_by)
            if len(rows) != expected_rows:
                raise AssertionError(
                    "%s: %d groups, want %d" % (name, len(rows), expected_rows))
            return len(rows)

        rows, median, low, high = measure(run, args.runs)
        rate = args.events / median if median else 0.0
        summary["cases"][name] = {
            "groups": rows,
            "median_ms": median * 1000,
            "min_ms": low * 1000,
            "max_ms": high * 1000,
            "events_per_second": rate,
        }
        _say("| %s | %d | %.2f ms | %.0f events/s |"
             % (name, rows, median * 1000, rate))
        _say("# range: %.2f–%.2f ms over %d runs"
             % (low * 1000, high * 1000, args.runs))

        # Re-run once outside the timer and check every group total against the
        # independent tally. This is the real correctness assertion.
        actual = aggregate_groups(filt, mode=mode, field=field,
                                  group_by=group_by)
        got = {row.group: row.events for row in actual}
        if got != expected:
            problems.append("%s groups differ: got %r want %r"
                            % (name, got, expected))
        for row in actual:
            if mode == "count":
                if row.samples != row.events or row.skipped:
                    problems.append("%s count row %r has bad counters"
                                    % (name, row))
                if row.value != float(row.events):
                    problems.append("%s count row %r has value != events"
                                    % (name, row))
            else:
                # Every generated event carries a numeric dur.
                if row.samples != row.events or row.skipped:
                    problems.append("%s p95 row %r lost dur samples"
                                    % (name, row))
                if row.value < 0:
                    problems.append("%s p95 row %r has negative value"
                                    % (name, row))

    # Sorted by value descending, then group ascending; top must be a prefix.
    level_rows = aggregate_groups(QueryFilter(dir=work), mode="count",
                                  group_by="level")
    ordered = [(-row.value, row.group) for row in level_rows]
    _fail(problems, ordered == sorted(ordered),
          "level rows not sorted by value desc then group asc: %r" % (ordered,))
    top = aggregate_groups(QueryFilter(dir=work), mode="count",
                           group_by="level", top=2)
    _fail(problems, [row.group for row in top]
          == [row.group for row in level_rows[:2]],
          "top=2 is not a prefix of the full ordering")

    # The whole corpus must be accounted for exactly once.
    total = sum(row.events for row in level_rows)
    _fail(problems, total == args.events,
          "level groups sum to %d events, want %d" % (total, args.events))

    # scan() must see the same number of events as the grouping path.
    scanned = sum(1 for _ in scan(QueryFilter(dir=work)))
    _fail(problems, scanned == args.events,
          "scan saw %d events, want %d" % (scanned, args.events))

    if not args.keep and not args.dir:
        import shutil
        shutil.rmtree(work, ignore_errors=True)

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True, allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_agg_groups: FAIL: %s" % problem, file=sys.stderr)
        return 1
    if args.json:
        _say("bench_agg_groups: ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())
