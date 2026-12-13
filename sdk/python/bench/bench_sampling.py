#!/usr/bin/env python3
"""Trace capture on/off benchmark for the Python embed SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_sampling.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_sampling.py --quick --json

Three states share one ``emit`` call so the only variable is whether the event
is recorded:

* ``disabled`` - ``Config(disabled=True)`` (``TRACE=off``): ``emit`` returns
  before encoding, matching a service that ships with tracing turned off.
* ``filtered`` - enabled tracer with ``min_level=ERROR``: the INFO event is
  dropped at the level check, so the wrapper runs but nothing is ringed.
* ``enabled``  - enabled memory-only tracer: the event is encoded and appended
  to the bounded ring.

Absolute numbers are trend data for ``docs/benchmarks.md``, never CI
thresholds. The ``--json`` document is consumed by dashboards, so keep its
shape stable.
"""

from __future__ import annotations

import argparse
import json
import platform
import statistics
import sys
import time
from typing import Dict

from tracekit_embed import Bool, Config, Int, Level, Str, Tracer

FIELDS = (Str("queue", "inbound"), Int("len", 42), Bool("sampled", False))

CASE_LABELS = ("disabled", "filtered", "enabled")

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def _config(label: str) -> Config:
    if label == "disabled":
        return Config(disabled=True)
    if label == "filtered":
        return Config(capacity=65536, min_level=Level.ERROR)
    if label == "enabled":
        return Config(capacity=65536)
    raise ValueError("unknown sampling case %r" % (label,))


def _emit_once(label: str, count: int):
    tracer = Tracer(_config(label))
    try:
        base = tracer.stats().emitted  # internal trace.start/span.start events
        start = time.perf_counter()
        for _ in range(count):
            tracer.emit(Level.INFO, "queue.enqueue", *FIELDS)
        elapsed = time.perf_counter() - start
        stats = tracer.stats()
    finally:
        tracer.flush()
        tracer.close()
    return elapsed, stats, base


def bench_case(label: str, count: int, runs: int) -> Dict[str, object]:
    _emit_once(label, count)  # warm-up
    samples = []
    stats = None
    base = 0
    for _ in range(runs):
        elapsed, stats, base = _emit_once(label, count)
        samples.append(elapsed)

    median = statistics.median(samples)
    result = {
        "label": label,
        "count": count,
        "median_us_per_event": median / count * 1e6 if count else 0.0,
        "events_per_second": count / median if median else 0.0,
        "min_s": min(samples),
        "max_s": max(samples),
        "emitted": stats.emitted - base,
        "internal_events": base,
        "dropped": stats.dropped,
        "written": stats.written,
        "write_errors": stats.write_errors,
    }
    _say("%-9s n=%-7d %8.3f us/event  %10.0f events/s  emitted=%-7d dropped=%d"
         % (label, count, result["median_us_per_event"],
            result["events_per_second"], result["emitted"], stats.dropped))
    return result


def _fail(problems, condition: bool, message: str) -> None:
    if not condition:
        problems.append(message)


def _ratio(numerator: Dict[str, object], denominator: Dict[str, object]) -> float:
    top = float(numerator["median_us_per_event"])
    bottom = float(denominator["median_us_per_event"])
    return top / bottom if bottom else 0.0


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--count", type=int, default=100_000,
                        help="emit calls per sample")
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary")
    args = parser.parse_args()

    if args.json:
        _LOG = sys.stderr
    if args.runs < 1:
        parser.error("--runs must be >= 1")
    if args.count < 1:
        parser.error("--count must be >= 1")

    if args.quick:
        args.count = min(args.count, 20_000)
        args.runs = 1

    problems = []
    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "count": args.count,
        "runs": args.runs,
        "cases": {},
        "ratios": {},
    }

    _say("== trace sampling on/off ==")
    for label in CASE_LABELS:
        summary["cases"][label] = bench_case(label, args.count, args.runs)

    cases = summary["cases"]
    summary["ratios"] = {
        "enabled_over_disabled": _ratio(cases["enabled"], cases["disabled"]),
        "enabled_over_filtered": _ratio(cases["enabled"], cases["filtered"]),
        "filtered_over_disabled": _ratio(cases["filtered"], cases["disabled"]),
    }

    _fail(problems, cases["disabled"]["emitted"] == 0,
          "disabled emitted=%d want 0" % cases["disabled"]["emitted"])
    _fail(problems, cases["filtered"]["emitted"] == 0,
          "filtered emitted=%d want 0" % cases["filtered"]["emitted"])
    _fail(problems, cases["enabled"]["emitted"] >= args.count,
          "enabled emitted=%d want >= %d"
          % (cases["enabled"]["emitted"], args.count))
    for label, case in cases.items():
        _fail(problems, case["write_errors"] == 0,
              "%s write_errors=%d" % (label, case["write_errors"]))

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True))
    if problems:
        for problem in problems:
            print("bench_sampling: FAIL: %s" % problem, file=sys.stderr)
        return 1
    _say()
    _say("ratios enabled/disabled=%.2fx enabled/filtered=%.2fx filtered/disabled=%.2fx"
         % (summary["ratios"]["enabled_over_disabled"],
            summary["ratios"]["enabled_over_filtered"],
            summary["ratios"]["filtered_over_disabled"]))
    _say("bench_sampling: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
