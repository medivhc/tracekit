#!/usr/bin/env python3
"""Write request events, then build a small SLO/error-budget report.

The dataset is intentionally fixed so the printed report is deterministic. It
shows the query shapes an on-call engineer usually starts with:

* count all requests and split 2xx/4xx/5xx,
* compute overall and per-route p95 latency,
* find the slowest request in the window.

    PYTHONPATH=sdk/python python3 sdk/python/examples/slo_report.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/slo_report.py --dir ./out

Without ``--dir`` the script uses a temporary directory and removes it on exit.
"""

from __future__ import annotations

import argparse
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import Config, Dur, Int, Level, Reader, Str, Tracer

EVENT = "slo.request"
REQUESTS = (
    ("GET", "/health", 200, 0.002),
    ("GET", "/health", 200, 0.003),
    ("GET", "/items", 200, 0.010),
    ("GET", "/items", 200, 0.012),
    ("GET", "/items", 500, 0.500),
    ("POST", "/items", 201, 0.020),
    ("POST", "/items", 500, 0.800),
    ("GET", "/missing", 404, 0.001),
    ("GET", "/items", 200, 0.011),
    ("GET", "/items", 200, 0.009),
    ("POST", "/items", 201, 0.022),
    ("GET", "/items", 503, 0.700),
)


@contextmanager
def segment_dir(path):
    if path:
        yield path
    else:
        with tempfile.TemporaryDirectory() as tmp:
            yield tmp


def write_requests(directory: str) -> None:
    tracer = Tracer(Config(
        dir=directory,
        service="slo-report",
        capacity=128,
        flush_interval=0.01,
    ))
    try:
        for method, path, status, seconds in REQUESTS:
            tracer.emit(
                Level.INFO, EVENT,
                Str("method", method),
                Str("path", path),
                # No spaces keeps ``group_by="kv:route"`` output easy to read.
                Str("route", method + ":" + path),
                Int("status", status),
                Dur("dur", seconds),
            )
    finally:
        tracer.close()


def ms(nanoseconds: float) -> str:
    value = float(nanoseconds) / 1e6
    return "%g" % value


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        write_requests(directory)
        reader = Reader(directory)

        total = reader.count(event=EVENT)
        success = reader.count(event=EVENT, kv=["status>=200", "status<300"])
        client_errors = reader.count(event=EVENT, kv=["status>=400", "status<500"])
        server_errors = reader.count(event=EVENT, kv="status>=500")
        error_rate = (server_errors / total * 100.0) if total else 0.0
        p95 = reader.aggregate(mode="p95", field="dur", event=EVENT)

        print("requests=%d success=%d client_errors=%d server_errors=%d" % (
            total, success, client_errors, server_errors))
        print("error_rate=%.1f%% p95=%sms" % (error_rate, ms(p95.value)))

        counts = reader.aggregate_groups(
            mode="count", group_by="kv:route", event=EVENT)
        latency = {
            row.group: row.value
            for row in reader.aggregate_groups(
                mode="p95", field="dur", group_by="kv:route", event=EVENT)
        }
        print("routes:")
        for row in sorted(counts, key=lambda item: item.group):
            print("  %s requests=%d p95=%sms" % (
                row.group, int(row.value), ms(latency[row.group])))

        slowest = max(reader.query(event=EVENT), key=lambda event: event.kv["dur"])
        print("slowest=%s status=%s dur=%sms" % (
            slowest.kv["route"], slowest.kv["status"], ms(slowest.kv["dur"])))
    return 0


if __name__ == "__main__":
    sys.exit(main())
