#!/usr/bin/env python3
"""Segment-index cache benchmark for the Python read SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_index.py --quick --json

Generates the same deterministic 20k-event corpus as ``bench_read.py`` but
splits it into 20 segments, then compares window scans and windowed exports
with and without ``QueryFilter.index``. The default window selects the last
2,000 events (2 segments), matching the Go ``Benchmark*Window*`` setup in
``bench/workload``.

Absolute numbers are trend data for ``docs/benchmarks.md``, not CI thresholds.
The ``--json`` document is consumed by dashboards and contract tests, so keep
its shape stable.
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
from typing import Callable, Dict, List

from tracekit_embed import (
    QueryFilter,
    Reader,
    build_index,
    default_segment_index_path,
    export,
    rfc3339_ns,
    scan,
)

from bench_read import BASE_NS, _event, _level

SEGMENT_EVENTS = 1_000
WINDOW_EVENTS = 2_000

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def write_segments(directory: str, events: int,
                   per_segment: int) -> Dict[str, object]:
    """Write a deterministic multi-segment corpus and return its stats."""
    os.makedirs(directory, exist_ok=True)
    total_bytes = 0
    segments = 0
    for start in range(0, events, per_segment):
        stop = min(start + per_segment, events)
        name = "tracekit-bench-%03d.ndjson" % (start // per_segment)
        path = os.path.join(directory, name)
        lines: List[str] = []
        for index in range(start, stop):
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
            lines.append(
                json.dumps(payload, ensure_ascii=False, separators=(",", ":")))
        body = ("\n".join(lines) + "\n").encode("utf-8")
        with open(path, "wb") as handle:
            handle.write(body)
        total_bytes += len(body)
        segments += 1
    return {
        "dir": directory,
        "events": events,
        "segments": segments,
        "bytes": total_bytes,
    }


def window_since_ns(events: int) -> int:
    """Return the inclusive window start for the last ``WINDOW_EVENTS``."""
    start = max(0, events - WINDOW_EVENTS)
    return BASE_NS + start * 1_000_000


def _window_events(events: int) -> int:
    return events - max(0, events - WINDOW_EVENTS)


class _NullSink:
    """Writable binary stream that discards bytes like Go's io.Discard."""

    def __init__(self) -> None:
        self.n = 0

    def write(self, data: bytes) -> int:
        self.n += len(data)
        return len(data)

    def flush(self) -> None:
        pass


def measure(fn: Callable[[], int], runs: int) -> Dict[str, float]:
    fn()  # warm page cache and imports
    samples = []
    matched = 0
    for _ in range(runs):
        start = time.perf_counter()
        matched = fn()
        samples.append(time.perf_counter() - start)
    return {
        "matched": matched,
        "median": statistics.median(samples),
        "min": min(samples),
        "max": max(samples),
    }


def _timing(result: Dict[str, float]) -> Dict[str, float]:
    return {
        "median_ms": result["median"] * 1000,
        "min_ms": result["min"] * 1000,
        "max_ms": result["max"] * 1000,
    }


def _scan_count(f: QueryFilter) -> int:
    return sum(1 for _ in scan(f))


def _export_count(f: QueryFilter) -> int:
    sink = _NullSink()
    stats = export(sink, f, format="jsonl")
    return stats.written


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
    parser.add_argument("--segment-events", type=int, default=SEGMENT_EVENTS)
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
    if args.segment_events < 1:
        parser.error("--segment-events must be >= 1")
    if args.quick:
        args.events = min(args.events, 4_000)
        args.segment_events = min(args.segment_events, 500)
        args.runs = 1

    work = args.dir or tempfile.mkdtemp(prefix="tracekit-index-bench-")
    spec = write_segments(work, args.events, args.segment_events)
    since_ns = window_since_ns(args.events)
    spec["window_since_ns"] = since_ns
    window = QueryFilter(dir=work, since=since_ns)
    full = QueryFilter(dir=work)

    _say("corpus events=%d segments=%d bytes=%d window_since_ns=%d"
         % (spec["events"], spec["segments"], spec["bytes"], since_ns))

    index_path = default_segment_index_path(work)

    def build() -> int:
        idx = build_index(QueryFilter(dir=work))
        return len(idx.segments)

    built = measure(build, 3)
    idx = build_index(QueryFilter(dir=work))
    idx.save(index_path)

    def load() -> int:
        return len(Reader(work).load_index(index_path).segments)

    loaded = measure(load, max(args.runs, 5))
    window_indexed = QueryFilter(dir=work, since=since_ns, index=idx)
    full_indexed = QueryFilter(dir=work, index=idx)

    cases = (
        ("scan-window-off", window, _scan_count),
        ("scan-window-on", window_indexed, _scan_count),
        ("export-window-off", window, _export_count),
        ("export-window-on", window_indexed, _export_count),
        ("scan-full-off", full, _scan_count),
        ("scan-full-on", full_indexed, _scan_count),
        ("export-full-off", full, _export_count),
        ("export-full-on", full_indexed, _export_count),
    )

    _say()
    _say("| 场景 | 命中 | 中位耗时 | 范围 | 吞吐 |")
    _say("| --- | ---: | ---: | ---: | ---: |")
    results = {}
    summary_cases = {}
    for name, filt, fn in cases:
        result = measure(lambda: fn(filt), args.runs)
        results[name] = result
        throughput = result["matched"] / result["median"] if result["median"] else 0.0
        summary_cases[name] = {
            "hits": result["matched"],
            "median_ms": result["median"] * 1000,
            "min_ms": result["min"] * 1000,
            "max_ms": result["max"] * 1000,
            "throughput": throughput,
        }
        _say("| %s | %d | %.2f ms | %.2f–%.2f ms | %.1fk matched/s |" % (
            name, result["matched"], result["median"] * 1000,
            result["min"] * 1000, result["max"] * 1000,
            throughput / 1000))
    _say("| build-index | %d segments | %.2f ms | %.2f–%.2f ms | — |" % (
        built["matched"], built["median"] * 1000,
        built["min"] * 1000, built["max"] * 1000))
    _say("| load-index | %d segments | %.2f ms | %.2f–%.2f ms | — |" % (
        loaded["matched"], loaded["median"] * 1000,
        loaded["min"] * 1000, loaded["max"] * 1000))

    ratios = {}
    for scenario in ("scan-window", "export-window", "scan-full", "export-full"):
        off = results[scenario + "-off"]["median"]
        on = results[scenario + "-on"]["median"]
        speedup = off / on if on else 0.0
        ratios[scenario] = speedup
        if on:
            _say("# %s ratio off/on = %.2fx" % (scenario, speedup))

    if not args.keep and not args.dir:
        import shutil
        shutil.rmtree(work, ignore_errors=True)

    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "events": args.events,
        "runs": args.runs,
        "segment_events": args.segment_events,
        "corpus": spec,
        "cases": summary_cases,
        "index": {
            "build": dict(_timing(built), segments=built["matched"]),
            "load": dict(_timing(loaded), segments=loaded["matched"]),
        },
        "ratios": ratios,
    }
    problems = []
    expected_window = _window_events(args.events)
    for scenario in ("scan-window", "export-window"):
        _fail(problems, summary_cases[scenario + "-off"]["hits"] == expected_window,
              "%s-off hits=%d want %d"
              % (scenario, summary_cases[scenario + "-off"]["hits"], expected_window))
        _fail(problems, summary_cases[scenario + "-on"]["hits"] == expected_window,
              "%s-on hits=%d want %d"
              % (scenario, summary_cases[scenario + "-on"]["hits"], expected_window))
    for scenario in ("scan-full", "export-full"):
        _fail(problems, summary_cases[scenario + "-off"]["hits"] == args.events,
              "%s-off hits=%d want %d"
              % (scenario, summary_cases[scenario + "-off"]["hits"], args.events))
        _fail(problems, summary_cases[scenario + "-on"]["hits"] == args.events,
              "%s-on hits=%d want %d"
              % (scenario, summary_cases[scenario + "-on"]["hits"], args.events))
    _fail(problems, built["matched"] == spec["segments"],
          "build-index segments=%d want %d" % (built["matched"], spec["segments"]))
    _fail(problems, loaded["matched"] == spec["segments"],
          "load-index segments=%d want %d" % (loaded["matched"], spec["segments"]))

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True, allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_index: FAIL: %s" % problem, file=sys.stderr)
        return 1
    if args.json:
        _say("bench_index: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
