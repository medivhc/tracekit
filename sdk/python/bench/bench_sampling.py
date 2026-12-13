#!/usr/bin/env python3
"""Sampling and tracing-overhead benchmark for the Python embed SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_sampling.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_sampling.py --json

The Go side has ``BenchmarkEmitSampled`` and the disabled/filtered variants in
``tracekit`` / ``tracekitx``. This script gives the Python SDK the same three
views:

* ``sampled``  - emit one event per N logical operations (the fwdstack pattern);
* ``disabled`` - ``Config(disabled=True)``, i.e. tracing switched off;
* ``filtered`` - ``Config(min_level=Level.ERROR)`` while emitting INFO.

Absolute microseconds are trend data, never CI thresholds. Every case asserts
its emitted delta so a broken sampler cannot silently report a great number.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import statistics
import sys
import time

from tracekit_embed import Bool, Config, Int, Level, Str, Tracer

FIELDS = (Str("queue", "inbound"), Int("len", 42), Bool("sampled", False))
RATIOS = (1, 2, 4, 16, 64)


def _emit_case(count, runs, ratio=1, disabled=False, min_level=Level.TRACE,
               capacity=None):
    """Return a summary for one sampling/overhead case.

    ``capacity`` defaults to the larger of the SDK default and ``count`` so a
    1/1 run does not overflow the ring and measure the drop path instead of
    emit.
    """
    config = Config(capacity=capacity or max(65536, count),
                    disabled=disabled, min_level=min_level)
    samples = []
    emitted = 0
    internal = 0
    for _ in range(runs + 1):  # one warm-up run, then ``runs`` measured runs
        tracer = Tracer(config)
        try:
            base = tracer.stats().emitted
            start = time.perf_counter()
            for i in range(count):
                if i % ratio != 0:
                    continue
                tracer.emit(Level.INFO, "queue.enqueue", *FIELDS)
            elapsed = time.perf_counter() - start
            final = tracer.stats().emitted
        finally:
            tracer.flush()
            tracer.close()
        emitted = final - base
        internal = base
        samples.append(elapsed)
    samples = samples[1:] or samples
    median = statistics.median(samples)
    live = emitted if emitted else 0
    return {
        "count": count,
        "ratio": ratio,
        "disabled": disabled,
        "min_level": min_level.wire,
        "median_us_per_logical": median / count * 1e6 if count else 0.0,
        "median_us_per_emitted": median / live * 1e6 if live else 0.0,
        "emitted_per_second": live / median if live and median else 0.0,
        "logical_per_second": count / median if median else float("inf"),
        "emitted": emitted,
        "internal_events": internal,
        "dropped": tracer.stats().dropped,
        "min_s": min(samples),
        "max_s": max(samples),
    }


def _print_case(label, result, file=None):
    print(
        "%-22s n=%-7d emitted=%-7d %8.3f us/logical  %8.3f us/emitted  %10.0f emitted/s"
        % (
            label,
            result["count"],
            result["emitted"],
            result["median_us_per_logical"],
            result["median_us_per_emitted"],
            result["emitted_per_second"],
        ),
        file=file,
    )


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--count", type=int, default=200_000,
                        help="logical operations per sample")
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--quick", action="store_true",
                        help="small workload for a CI smoke run")
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary on stdout")
    args = parser.parse_args()

    if args.quick:
        args.count = min(args.count, 20_000)
        args.runs = 1
    if args.runs < 1:
        parser.error("--runs must be >= 1")

    log = sys.stderr if args.json else sys.stdout
    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "count": args.count,
        "runs": args.runs,
        "cases": {},
    }
    problems = []

    print("== sampled (%d logical ops/sample, %d runs) ==" % (args.count, args.runs),
          file=log)
    for ratio in RATIOS:
        name = "sample-1/%d" % ratio
        result = _emit_case(args.count, args.runs, ratio=ratio)
        summary["cases"][name] = result
        _print_case(name, result, file=log)
        want = (args.count + ratio - 1) // ratio
        if result["emitted"] != want:
            problems.append("%s emitted=%d want %d"
                            % (name, result["emitted"], want))

    print("", file=log)
    print("== overhead ==", file=log)
    disabled = _emit_case(args.count, args.runs, disabled=True)
    summary["cases"]["disabled"] = disabled
    _print_case("disabled", disabled, file=log)
    if disabled["emitted"] != 0:
        problems.append("disabled emitted=%d want 0" % disabled["emitted"])

    filtered = _emit_case(args.count, args.runs, min_level=Level.ERROR)
    summary["cases"]["filtered-info"] = filtered
    _print_case("filtered-info", filtered, file=log)
    if filtered["emitted"] != 0:
        problems.append("filtered emitted=%d want 0" % filtered["emitted"])

    summary["problems"] = problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True))
    elif problems:
        print("", file=log)
        for problem in problems:
            print("FAIL " + problem, file=log)
        return 1
    if problems and not args.json:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
