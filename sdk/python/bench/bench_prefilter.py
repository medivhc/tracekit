#!/usr/bin/env python3
"""Isolated micro-benchmark for the Python read-side header prefilter (T-58).

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_prefilter.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_prefilter.py --quick --json

Measures ``HeaderPrefilter.reject`` directly on one canonical NDJSON line per
scenario, mirroring the Go ``BenchmarkRejectHeaderLine`` helper benchmark. The
reject cases include the canonical tail validation; match and conservative
fallback cases return before decoding. Every case checks its expected boolean
before timing so a semantic drift cannot masquerade as a timing change.

Absolute numbers are trend data for ``docs/benchmarks.md``, not CI thresholds.
"""

from __future__ import annotations

import argparse
import json
import platform
import statistics
import sys
import time
from typing import Dict, List, Tuple

from tracekit_embed import QueryFilter, rfc3339_ns
from tracekit_embed._prefilter import HeaderPrefilter

TS = 1_700_000_000_123_456_789

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def _payload(ts_ns=TS, level="info", event="bench.event", kv=None,
             trace=1, span=2, parent=0):
    return {
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv if kv is not None else {},
    }


def _wire(payload) -> bytes:
    return json.dumps(
        payload, ensure_ascii=False, separators=(",", ":")
    ).encode("utf-8")


def _cases() -> List[Tuple[str, bytes, dict, bool]]:
    line = _wire(_payload(kv={"queue": "inbound", "len": 7, "sampled": False}))
    reordered_payload = {
        "event": "bench.event",
        "kv": {"queue": "inbound"},
        "parent": "0",
        "span": "0x2",
        "trace": "0x1",
        "level": "info",
        "ts_ns": TS,
        "ts": rfc3339_ns(TS),
        "v": 1,
    }
    escaped = line.replace(b'"bench.event"', b'"bench\\u002eevent"', 1)
    nested = _wire(_payload(kv={"nested": {"b": 1}}))
    spaced = json.dumps(
        _payload(kv={"queue": "inbound"}), ensure_ascii=False,
        separators=(", ", ": "),
    ).encode("utf-8")
    return [
        ("canonical/reject-event", line,
         {"event": "no.such.*"}, True),
        ("canonical/reject-level", line,
         {"min_level": "warn"}, True),
        ("canonical/reject-time", line,
         {"since": TS + 1}, True),
        ("canonical/reject-trace", line,
         {"trace": 2}, True),
        ("canonical/match-event", line,
         {"event": "bench.*"}, False),
        ("canonical/reject-complex-glob", line,
         {"event": "bench.?zz"}, True),
        ("fallback/complex-glob-match", line,
         {"event": "bench.?vent"}, False),
        ("fallback/escaped-value", escaped,
         {"event": "no.such.*"}, False),
        ("fallback/reordered", _wire(reordered_payload),
         {"event": "no.such.*"}, False),
        ("fallback/spaced", spaced,
         {"event": "no.such.*"}, False),
        ("fallback/nested-kv", nested,
         {"event": "no.such.*"}, False),
    ]


def _measure(fn, iterations: int, runs: int):
    for _ in range(min(iterations, 500)):
        fn()
    samples = []
    result = None
    for _ in range(runs):
        start = time.perf_counter()
        for _ in range(iterations):
            result = fn()
        samples.append(time.perf_counter() - start)
    return result, samples


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--iterations", type=int, default=20_000,
                        help="reject calls per measured sample")
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--json", action="store_true",
                        help="print a machine-readable JSON summary")
    args = parser.parse_args()

    if args.json:
        _LOG = sys.stderr
    if args.runs < 1:
        parser.error("--runs must be >= 1")
    if args.iterations < 1:
        parser.error("--iterations must be >= 1")
    if args.quick:
        args.iterations = min(args.iterations, 2_000)
        args.runs = 1

    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "iterations": args.iterations,
        "runs": args.runs,
        "cases": {},
    }
    problems = []

    _say("bench_prefilter iterations=%d runs=%d"
         % (args.iterations, args.runs))
    _say()
    _say("| 场景 | 行长 | reject | 中位 ns/行 | 范围 | 中位 MB/s |")
    _say("| --- | ---: | --- | ---: | --- | ---: |")
    for name, raw, kwargs, want in _cases():
        pf = HeaderPrefilter(QueryFilter(**kwargs))
        got, samples = _measure(
            lambda pf=pf, raw=raw: pf.reject(raw),
            args.iterations, args.runs,
        )
        if got != want:
            problems.append(
                "%s reject=%r want %r" % (name, got, want))
        if not samples or min(samples) <= 0:
            problems.append("%s produced non-positive timing" % name)
            samples = [1e-9]
        per_line_ns = [elapsed / args.iterations * 1e9 for elapsed in samples]
        throughput = [
            (len(raw) * args.iterations) / elapsed / 1e6
            for elapsed in samples
        ]
        median_ns = statistics.median(per_line_ns)
        median_mb_s = statistics.median(throughput)
        case = {
            "bytes": len(raw),
            "want": want,
            "median_ns": median_ns,
            "min_ns": min(per_line_ns),
            "max_ns": max(per_line_ns),
            "throughput_mb_s": median_mb_s,
        }
        summary["cases"][name] = case
        _say("| %s | %d | %s | %.1f | %.1f–%.1f | %.2f |" % (
            name, len(raw), str(want).lower(), median_ns,
            case["min_ns"], case["max_ns"], median_mb_s))

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True,
                         allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_prefilter: FAIL: %s" % problem, file=sys.stderr)
        return 1
    _say()
    _say("bench_prefilter: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
