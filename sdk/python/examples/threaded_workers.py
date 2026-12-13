#!/usr/bin/env python3
"""Run one tracer from a small thread pool, then read the result back.

``Tracer.emit`` is safe to call from multiple threads. This example models a
worker pool where every job owns a span, half the jobs retry and half finish,
and the process closes the tracer exactly once after joining the pool.

    PYTHONPATH=sdk/python python3 sdk/python/examples/threaded_workers.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/threaded_workers.py --dir ./out

The output is deterministic: worker/job ids are fixed, durations are synthetic,
and the reader counts business events by name.
"""

from __future__ import annotations

import argparse
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager

from tracekit_embed import Config, Dur, Int, Level, Reader, Str, Tracer

EVENT_PREFIX = "worker."
WORKERS = 4
JOBS_PER_WORKER = 6


@contextmanager
def segment_dir(path):
    if path:
        yield path
    else:
        with tempfile.TemporaryDirectory() as tmp:
            yield tmp


def run_job(tracer: Tracer, worker_id: int, job_id: int) -> None:
    worker = "w%d" % worker_id
    # contextvars keep each job's span local to its thread; no locking needed.
    with tracer.span("worker.job") as span:
        tracer.emit_span(
            span, Level.INFO, EVENT_PREFIX + "start",
            Str("worker", worker), Int("job", job_id))
        if job_id % 2 == 0:
            tracer.emit_span(
                span, Level.WARN, EVENT_PREFIX + "retry",
                Str("worker", worker), Int("job", job_id), Int("attempt", 1))
        else:
            tracer.emit_span(
                span, Level.INFO, EVENT_PREFIX + "done",
                Str("worker", worker), Int("job", job_id),
                Dur("dur", 0.001 * (job_id + 1)))


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with segment_dir(args.dir) as directory:
        tracer = Tracer(Config(
            dir=directory,
            service="threaded-workers",
            capacity=256,
            flush_interval=0.01,
        ))
        try:
            with ThreadPoolExecutor(max_workers=WORKERS) as pool:
                futures = [
                    pool.submit(run_job, tracer, worker_id, job_id)
                    for worker_id in range(WORKERS)
                    for job_id in range(JOBS_PER_WORKER)
                ]
                for future in futures:
                    future.result()
        finally:
            # close() drains the ring, joins the background writer and emits
            # one trace.stop. Calling it twice is safe.
            tracer.close()

        # Emits after close() are rejected and counted, never raised.
        tracer.info(EVENT_PREFIX + "after_close")
        stats = tracer.stats()

        reader = Reader(directory)
        starts = reader.query(event=EVENT_PREFIX + "start")
        traces = {event.trace_id for event in starts}
        print("workers=%d jobs=%d" % (WORKERS, WORKERS * JOBS_PER_WORKER))
        print("events: start=%d retry=%d done=%d total=%d" % (
            len(starts),
            reader.count(event=EVENT_PREFIX + "retry"),
            reader.count(event=EVENT_PREFIX + "done"),
            reader.count(event=EVENT_PREFIX + "*"),
        ))
        print("traces=%d" % len(traces))
        print("stats: emitted=%d written=%d dropped=%d rejected=%d segments=%d" % (
            stats.emitted,
            stats.written,
            stats.dropped,
            stats.rejected,
            stats.segments,
        ))
    return 0


if __name__ == "__main__":
    sys.exit(main())
