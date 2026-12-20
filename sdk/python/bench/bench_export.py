#!/usr/bin/env python3
"""Isolated micro-benchmark for the Python six-format EventEncoder (T-60).

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_export.py
    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_export.py --quick --json

Measures one streaming ``EventEncoder.encode`` call per operation for all six
export formats, mirroring the Go ``BenchmarkEventEncoderFormats`` benchmark.
Each format is validated (including a deterministic replay) before timing;
scanning and file I/O are excluded and the destination discards output so the
reported cost is rendering/encoding only. Absolute numbers are trend data for
``docs/benchmarks.md``, not CI thresholds.
"""

from __future__ import annotations

import argparse
import csv
import io
import json
import platform
import statistics
import sys
import time
from typing import Dict, List, Tuple

from tracekit_embed import (
    EVENT_CSV_HEADER,
    EXPORT_CSV,
    EXPORT_JSON_ARRAY,
    EXPORT_JSONL,
    EXPORT_LOGFMT,
    EXPORT_TABLE,
    EXPORT_TEXT,
    Event,
    EventEncoder,
    Level,
)

FORMATS = (
    EXPORT_JSONL,
    EXPORT_JSON_ARRAY,
    EXPORT_CSV,
    EXPORT_TEXT,
    EXPORT_TABLE,
    EXPORT_LOGFMT,
)

# Human-readable progress goes here. ``--json`` switches it to stderr so stdout
# stays a single parseable JSON document for scripts and CI.
_LOG = sys.stdout


def _say(*args, **kwargs):
    print(*args, file=_LOG, **kwargs)


def _events() -> List[Event]:
    """Deterministic corpus covering sorted/quoted kv, nesting and truncation."""
    return [
        Event(
            version=1, ts="2026-12-12T00:00:00.5Z",
            ts_ns=1797033600500000000, level=Level.INFO,
            trace_id=0x1, span_id=0x2, parent_id=0, name="http.request",
            kv={"z": "last", "a": "first", "status": 200,
                "note": "two words"},
        ),
        Event(
            version=1, ts="2026-12-12T00:00:01Z",
            ts_ns=1797033601000000000, level=Level.WARN,
            trace_id=0x3, span_id=0x4, parent_id=0x2, name="queue.drop",
            kv={"len": 8, "reason": "overflow"},
        ),
        Event(
            version=1, ts="2026-12-12T00:00:02.25Z",
            ts_ns=1797033602250000000, level=Level.ERROR,
            trace_id=0xab, span_id=0xcd, parent_id=0xef, name="raw.num",
            kv={"a": 1e6, "flag": True, "nested": {"b": 2, "a": 1},
                "odd key": "x=y", "s": "a b"},
        ),
        Event(
            version=1, ts="2026-12-12T00:00:03Z",
            ts_ns=1797033603000000000, level=Level.DEBUG,
            trace_id=0x10, span_id=0x20, parent_id=0,
            name="long.event.name.with.segments", kv={"detail":
            "a long quoted value with spaces", "empty": "", "num": 0.00001},
            truncated=True,
        ),
    ]


class _NullSink:
    """Text sink that discards output while still exercising writes."""

    def write(self, data) -> int:
        return len(data)

    def flush(self) -> None:
        return None


def _encode_all(events: List[Event], fmt: str, sink) -> bytes:
    enc = EventEncoder(sink, fmt)
    for event in events:
        enc.encode(event)
    enc.close()
    return sink.getvalue().encode("utf-8") if hasattr(sink, "getvalue") \
        else b""


def _validate_format(fmt: str, events: List[Event]) -> int:
    """Run two full lifecycles, assert determinism/invariants, return bytes."""
    first = b""
    for attempt in range(2):
        buf = io.StringIO()
        out = _encode_all(events, fmt, buf)
        if not out:
            raise AssertionError("%s produced no output" % fmt)
        if attempt == 0:
            first = out
            continue
        if out != first:
            raise AssertionError("%s output is not deterministic" % fmt)

    text = first.decode("utf-8")
    if fmt == EXPORT_JSONL:
        rows = text.rstrip("\n").split("\n")
        if len(rows) != len(events):
            raise AssertionError(
                "jsonl rows = %d, want %d" % (len(rows), len(events)))
        for i, row in enumerate(rows):
            json.loads(row)
    elif fmt == EXPORT_JSON_ARRAY:
        if not text.startswith("[") or not text.endswith("]\n"):
            raise AssertionError("json-array not one terminated array")
        json.loads(text)
    elif fmt == EXPORT_CSV:
        rows = list(csv.reader(io.StringIO(text)))
        if len(rows) != len(events) + 1:
            raise AssertionError(
                "csv rows = %d, want %d" % (len(rows), len(events) + 1))
        if rows[0] != list(EVENT_CSV_HEADER):
            raise AssertionError("csv header = %r" % (rows[0],))
    elif fmt == EXPORT_TEXT:
        if ("trace=0x1 span=0x2" not in text or
                '\n    a=first note="two words" status=200 z=last\n'
                not in text or " truncated=true" not in text):
            raise AssertionError("text output missing expected rendering")
    elif fmt == EXPORT_TABLE:
        rows = text.rstrip("\n").split("\n")
        if (len(rows) != len(events) + 1 or
                not rows[0].startswith("TIME")):
            raise AssertionError("table output has %d rows" % len(rows))
    elif fmt == EXPORT_LOGFMT:
        rows = text.rstrip("\n").split("\n")
        if len(rows) != len(events):
            raise AssertionError(
                "logfmt rows = %d, want %d" % (len(rows), len(events)))
        for i, row in enumerate(rows):
            if not row.startswith("ts="):
                raise AssertionError("logfmt row %d missing ts=" % i)
    else:
        raise AssertionError("unexpected format %r" % fmt)
    return len(first)


def _measure(events: List[Event], fmt: str, iterations: int, runs: int):
    for _ in range(min(iterations, 500)):
        enc = EventEncoder(_NullSink(), fmt)
        enc.encode(events[0])
        enc.close()
    samples = []
    for _ in range(runs):
        sink = _NullSink()
        enc = EventEncoder(sink, fmt)
        start = time.perf_counter()
        for i in range(iterations):
            enc.encode(events[i % len(events)])
        elapsed = time.perf_counter() - start
        enc.close()
        samples.append(elapsed)
    return samples


def main() -> int:
    global _LOG
    parser = argparse.ArgumentParser()
    parser.add_argument("--quick", action="store_true",
                        help="tiny workload for CI smoke (implies --runs 1)")
    parser.add_argument("--iterations", type=int, default=20_000,
                        help="Encode calls per measured sample")
    parser.add_argument("--runs", type=int, default=3)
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

    events = _events()
    summary = {
        "python": platform.python_version(),
        "platform": platform.platform(),
        "quick": args.quick,
        "iterations": args.iterations,
        "runs": args.runs,
        "events": len(events),
        "cases": {},
    }
    problems = []

    _say("bench_export iterations=%d runs=%d"
         % (args.iterations, args.runs))
    _say()
    _say("| 格式 | 均摊字节/事件 | 中位 ns/op | 范围 | 中位 MB/s |")
    _say("| --- | ---: | ---: | --- | ---: |")
    for fmt in FORMATS:
        try:
            total_bytes = _validate_format(fmt, events)
        except Exception as exc:  # noqa: BLE001 - report all validation failures
            problems.append("%s validation: %s" % (fmt, exc))
            _say("| %s | - | - | - | - |" % fmt)
            continue
        avg_bytes = total_bytes / len(events)
        try:
            samples = _measure(events, fmt, args.iterations, args.runs)
        except Exception as exc:  # noqa: BLE001
            problems.append("%s timing: %s" % (fmt, exc))
            _say("| %s | %.1f | - | - | - |" % (fmt, avg_bytes))
            continue
        if not samples or min(samples) <= 0:
            problems.append("%s produced non-positive timing" % fmt)
            samples = [1e-9]
        per_op_ns = [elapsed / args.iterations * 1e9 for elapsed in samples]
        throughput = [
            (avg_bytes * args.iterations) / elapsed / 1e6
            for elapsed in samples
        ]
        median_ns = statistics.median(per_op_ns)
        median_mb_s = statistics.median(throughput)
        case = {
            "bytes_per_event": avg_bytes,
            "median_ns": median_ns,
            "min_ns": min(per_op_ns),
            "max_ns": max(per_op_ns),
            "throughput_mb_s": median_mb_s,
        }
        summary["cases"][fmt] = case
        _say("| %s | %.1f | %.1f | %.1f–%.1f | %.2f |" % (
            fmt, avg_bytes, median_ns,
            case["min_ns"], case["max_ns"], median_mb_s))

    summary["ok"] = not problems
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True,
                         allow_nan=False))
    if problems:
        for problem in problems:
            print("bench_export: FAIL: %s" % problem, file=sys.stderr)
        return 1
    _say()
    _say("bench_export: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
