#!/usr/bin/env python3
"""Grouped aggregation report for the Python read SDK.

It writes events with numeric ``bytes``/``dur`` fields and then prints the
three shapes used in most dashboards: counts by event, sums of bytes, and p95
latency. One database event intentionally omits ``dur`` to show that missing
fields are reported as ``skipped`` instead of being counted as zero.

    PYTHONPATH=sdk/python python3 sdk/python/examples/aggregate_report.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/aggregate_report.py --dir ./out

The CSV section uses ``agg_results_to_csv`` and matches
``tracekit query --agg ... --format csv``.
"""

from __future__ import annotations

import argparse
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import (
    Config,
    Dur,
    Int,
    Level,
    Reader,
    Str,
    agg_results_to_csv,
    Tracer,
)

PREFIX = "demo."


@contextmanager
def segment_dir(path):
    if path:
        yield path
    else:
        with tempfile.TemporaryDirectory() as tmp:
            yield tmp


def write_demo(directory: str) -> None:
    tracer = Tracer(Config(
        dir=directory,
        service="aggregate-report",
        capacity=256,
        flush_interval=0.01,
    ))
    try:
        for size, duration, status in (
            (100, 0.002, 200),
            (200, 0.004, 200),
            (300, 0.006, 500),
        ):
            tracer.emit(
                Level.INFO, PREFIX + "http.request",
                Int("bytes", size), Dur("dur", duration), Int("status", status))

        for size, table, duration in (
            (40, "users", 0.010),
            (60, "orders", 0.020),
            (80, "audit", None),
        ):
            fields = [Int("bytes", size), Str("table", table)]
            if duration is not None:
                fields.append(Dur("dur", duration))
            tracer.emit(Level.INFO, PREFIX + "db.query", *fields)

        for size, duration in ((10, 0.001), (20, 0.003)):
            tracer.emit(
                Level.INFO, PREFIX + "queue.enqueue",
                Int("bytes", size), Dur("dur", duration))
    finally:
        tracer.close()


def number(value: float) -> str:
    if value == int(value):
        return str(int(value))
    return ("%.6f" % value).rstrip("0").rstrip(".")


def show(title: str, rows) -> None:
    print(title)
    for row in rows:
        print("  %s: %s (events=%d samples=%d skipped=%d)" % (
            row.group, number(row.value), row.events, row.samples, row.skipped))


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        write_demo(directory)
        reader = Reader(directory)
        selection = {"event": PREFIX + "*"}

        print("dataset events=%d" % reader.count(**selection))

        counts = reader.aggregate_groups(
            mode="count", group_by="event", **selection)
        show("count by event:", counts)

        sizes = reader.aggregate_groups(
            mode="sum", field="bytes", group_by="event", **selection)
        show("sum bytes by event:", sizes)

        latency = reader.aggregate_groups(
            mode="p95", field="dur", group_by="event", **selection)
        show("p95 dur by event:", latency)

        top2 = reader.aggregate_groups(
            mode="count", group_by="event", top=2, **selection)
        show("top 2 by count:", top2)

        print("csv sum bytes:")
        sys.stdout.write(agg_results_to_csv(sizes))
    return 0


if __name__ == "__main__":
    sys.exit(main())
