#!/usr/bin/env python3
"""Micro-benchmark for the Python embed SDK.

    PYTHONPATH=sdk/python python3 sdk/python/bench/bench_emit.py

Reports emit throughput for the memory-only and NDJSON-backed paths. The
Python SDK is convenience-first; hot data-plane services should use the Go
SDK's allocation-free path instead.
"""

from __future__ import annotations

import argparse
import os
import tempfile
import time

from tracekit_embed import Bool, Config, Int, Level, Str, Tracer


def run(label: str, count: int, config: Config) -> None:
    tracer = Tracer(config)
    fields = (Str("queue", "inbound"), Int("len", 42), Bool("sampled", False))
    start = time.perf_counter()
    for _ in range(count):
        tracer.emit(Level.INFO, "queue.enqueue", *fields)
    elapsed = time.perf_counter() - start
    tracer.flush()
    tracer.close()
    stats = tracer.stats()
    rate = count / elapsed if elapsed else float("inf")
    print("%-12s n=%-8d %8.0f events/s  %6.2f us/event  dropped=%d written=%d" % (
        label, count, rate, elapsed / count * 1e6, stats.dropped, stats.written))


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--count", type=int, default=100_000)
    parser.add_argument("--persist-count", type=int, default=50_000)
    args = parser.parse_args()

    run("memory", args.count, Config(capacity=65536))
    with tempfile.TemporaryDirectory() as tmp:
        run("persist", args.persist_count,
            Config(dir=os.path.join(tmp, "out"), capacity=65536,
                   segment_bytes=64 << 20))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
