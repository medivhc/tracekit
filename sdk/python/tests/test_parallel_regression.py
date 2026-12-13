"""T-42 regression for the parallel Python SDK surface.

The suite replays the concurrency contract after the t41-par-sdk merge:
importing the package, sharing one ``Tracer`` across a thread pool, propagating
spans with contextvars, closing while emitters are still running, and reading
the result with several threads. The exception tests pin the startup, emit,
filter and export failures an integrator has to handle; every echoed value is
also bounded, matching the Go SDK's 120-byte diagnostic budget.
"""

from __future__ import annotations

import contextlib
import os
import tempfile
import threading
import unittest
from collections import Counter
from concurrent.futures import ThreadPoolExecutor

from tracekit_embed import (
    Config,
    Dur,
    ErrClosed,
    ErrInvalidConfig,
    ExportError,
    Int,
    Level,
    QueryError,
    Reader,
    Str,
    Tracer,
    VERSION,
    __version__,
    new,
    parse_go_duration,
    parse_id,
    parse_time,
)
from tracekit_embed._errors import MAX_ERROR_VALUE_BYTES

LONG = "x" * 4096


@contextlib.contextmanager
def env(**values: str):
    """Set/restore only the variables this test touches."""
    saved = {key: os.environ.get(key) for key in values}
    try:
        os.environ.update(values)
        yield
    finally:
        for key, value in saved.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


class ParallelImportTest(unittest.TestCase):
    def test_public_surface_imports(self) -> None:
        self.assertEqual(VERSION, __version__)
        self.assertRegex(VERSION, r"^\d+\.\d+\.\d+$")
        for value in (Tracer, Reader, Config, new, Int, Str, Dur, Level):
            self.assertTrue(callable(value), value)
        tracer = Tracer(Config(service="t42-import"))
        tracer.info("t42.import", Str("phase", "import"))
        tracer.close()
        self.assertTrue(tracer.stats().closed)


class ParallelCoreTest(unittest.TestCase):
    def test_thread_pool_shared_tracer(self) -> None:
        workers, jobs_per_worker = 6, 20
        jobs = workers * jobs_per_worker
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(
                dir=tmp,
                service="t42-pool",
                capacity=8192,
                flush_interval=0.01,
            ))

            def run_job(worker: int, job: int) -> None:
                with tracer.span("t42.job") as span:
                    tracer.emit_span(
                        span, Level.INFO, "t42.work",
                        Str("worker", "w%d" % worker), Int("job", job))
                    if job % 4 == 0:
                        tracer.emit_span(
                            span, Level.WARN, "t42.retry",
                            Str("worker", "w%d" % worker), Int("job", job),
                            Int("attempt", 1))

            try:
                with ThreadPoolExecutor(max_workers=workers) as pool:
                    list(pool.map(lambda pair: run_job(*pair), [
                        (worker, job)
                        for worker in range(workers)
                        for job in range(jobs_per_worker)
                    ]))
            finally:
                tracer.close()

            stats = tracer.stats()
            retries = jobs // 4
            want = 3 + jobs * 3 + retries
            self.assertEqual(stats.emitted, want)
            self.assertEqual(stats.written, want)
            self.assertEqual(stats.dropped, 0)
            self.assertEqual(stats.rejected, 0)
            self.assertEqual(stats.write_errors, 0)
            self.assertIsNone(stats.last_error)
            self.assertTrue(stats.closed)

            reader = Reader(tmp)
            work = reader.query(event="t42.work")
            self.assertEqual(len(work), jobs)
            self.assertEqual(reader.count(event="t42.retry"), retries)
            self.assertEqual(len({event.trace_id for event in work}), jobs)
            per_worker = Counter(
                event.kv["worker"] for event in work
            )
            for worker in range(workers):
                self.assertEqual(per_worker["w%d" % worker], jobs_per_worker)
            for event in work:
                self.assertNotEqual(event.trace_id, 0)
                self.assertNotEqual(event.span_id, 0)

    def test_stats_and_flush_during_writes(self) -> None:
        tracer = Tracer(Config(service="t42-stats", capacity=1 << 15))
        stop = threading.Event()
        errors = []

        def writer(n: int) -> None:
            try:
                for i in range(1000):
                    if stop.is_set():
                        break
                    tracer.info("t42.concurrent", Int("worker", n), Int("i", i))
            except BaseException as exc:  # pragma: no cover - failure path
                errors.append(exc)

        threads = [threading.Thread(target=writer, args=(n,)) for n in range(4)]
        try:
            for thread in threads:
                thread.start()
            for _ in range(20):
                stats = tracer.stats()
                self.assertGreaterEqual(stats.emitted, 0)
                tracer.flush()
        finally:
            stop.set()
            for thread in threads:
                thread.join(timeout=10)
            tracer.close()

        self.assertFalse(errors)
        stats = tracer.stats()
        self.assertTrue(stats.closed)
        self.assertEqual(stats.write_errors, 0)
        self.assertIsNone(stats.last_error)

    def test_concurrent_close_and_rejected_emits(self) -> None:
        writers = 4
        tracer = Tracer(Config(service="t42-close", capacity=4096))
        barrier = threading.Barrier(writers + 1)
        errors = []

        def worker(n: int) -> None:
            try:
                barrier.wait()
                for i in range(500):
                    tracer.info("t42.close", Int("worker", n), Int("i", i))
            except BaseException as exc:  # pragma: no cover - failure path
                errors.append(exc)

        threads = [threading.Thread(target=worker, args=(n,))
                   for n in range(writers)]
        for thread in threads:
            thread.start()
        barrier.wait()
        try:
            tracer.close()
        finally:
            for thread in threads:
                thread.join(timeout=10)

        self.assertFalse(errors)
        before = tracer.stats()
        for i in range(50):
            tracer.info("t42.after_close", Int("i", i))
        after = tracer.stats()
        self.assertEqual(after.emitted, before.emitted)
        self.assertEqual(after.rejected, before.rejected + 50)
        tracer.close()
        with self.assertRaises(ErrClosed):
            tracer.flush()

    def test_parallel_reader_after_close(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="t42-read", capacity=4096))
            for i in range(200):
                tracer.info("t42.read", Int("i", i))
            tracer.close()

            def read(_: int) -> int:
                return Reader(tmp).count(event="t42.read")

            with ThreadPoolExecutor(max_workers=8) as pool:
                counts = list(pool.map(read, range(16)))
            self.assertEqual(set(counts), {200})


class ParallelExceptionTest(unittest.TestCase):
    def test_invalid_capacity(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(capacity=-1))
        self.assertIn("capacity", str(caught.exception))

    def test_invalid_segment_bytes(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(segment_bytes=-1))
        self.assertIn("segment_bytes", str(caught.exception))

    def test_invalid_flush_interval(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(flush_interval=-0.001))
        self.assertIn("flush_interval", str(caught.exception))

    def test_invalid_min_level(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(min_level="loud"))
        self.assertIn("min_level", str(caught.exception))

    def test_env_invalid_level(self) -> None:
        with env(T42EXC_TRACE_LEVEL="loud"):
            with self.assertRaises(ErrInvalidConfig) as caught:
                Config.from_env("T42EXC", service="t42")
        self.assertIn("T42EXC_TRACE_LEVEL", str(caught.exception))

    def test_env_invalid_capacity(self) -> None:
        with env(T42EXC_TRACE_CAPACITY="not-a-number"):
            with self.assertRaises(ErrInvalidConfig) as caught:
                Config.from_env("T42EXC", service="t42")
        self.assertIn("T42EXC_TRACE_CAPACITY", str(caught.exception))

    def test_env_invalid_segment_bytes(self) -> None:
        with env(T42EXC_TRACE_SEGMENT_BYTES="-7"):
            with self.assertRaises(ErrInvalidConfig) as caught:
                Config.from_env("T42EXC", service="t42")
        self.assertIn("T42EXC_TRACE_SEGMENT_BYTES", str(caught.exception))

    def test_env_invalid_flush(self) -> None:
        with env(T42EXC_TRACE_FLUSH="soon"):
            with self.assertRaises(ErrInvalidConfig) as caught:
                Config.from_env("T42EXC", service="t42")
        self.assertIn("T42EXC_TRACE_FLUSH", str(caught.exception))

    def test_env_zero_flush(self) -> None:
        with env(T42EXC_TRACE_FLUSH="0s"):
            with self.assertRaises(ErrInvalidConfig) as caught:
                Config.from_env("T42EXC", service="t42")
        self.assertIn("positive duration", str(caught.exception))

    def test_invalid_dir_is_file(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "segment.ndjson")
            with open(path, "w", encoding="utf-8"):
                pass
            with self.assertRaises(ErrInvalidConfig) as caught:
                Tracer(Config(dir=path))
        self.assertIn("not a directory", str(caught.exception))

    def test_flush_after_close(self) -> None:
        tracer = Tracer(Config(service="t42-flush"))
        tracer.close()
        with self.assertRaises(ErrClosed):
            tracer.flush()

    def test_query_invalid_level(self) -> None:
        with self.assertRaises(QueryError):
            Reader("").query(min_level="loud")

    def test_query_negative_limit(self) -> None:
        with self.assertRaises(QueryError):
            Reader("").query(limit=-1)

    def test_query_since_after_until(self) -> None:
        with self.assertRaises(QueryError):
            Reader("").query(
                since="2026-12-14T01:00:00Z",
                until="2026-12-14T00:00:00Z",
            )

    def test_export_unknown_format(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            target = os.path.join(tmp, "events.out")
            with self.assertRaises(ExportError):
                Reader("").export_file(target, format="yaml")
            self.assertFalse(os.path.exists(target))

    def test_export_unknown_csv_column(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            target = os.path.join(tmp, "events.csv")
            with self.assertRaises(ExportError):
                Reader("").export_file(target, format="csv", columns=["bogus"])

    def test_export_existing_file_without_overwrite(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            target = os.path.join(tmp, "events.jsonl")
            with open(target, "w", encoding="utf-8") as fh:
                fh.write("{}\n")
            with self.assertRaises(ExportError):
                Reader("").export_file(target)

    def test_invalid_emit_level(self) -> None:
        tracer = Tracer(Config(service="t42-emit"))
        try:
            with self.assertRaises(ValueError):
                tracer.emit("loud", "t42.event")
        finally:
            tracer.close()

    def test_empty_event_name(self) -> None:
        tracer = Tracer(Config(service="t42-emit"))
        try:
            with self.assertRaises(ValueError):
                tracer.info("")
        finally:
            tracer.close()

    def test_duplicate_field_key(self) -> None:
        tracer = Tracer(Config(service="t42-emit"))
        try:
            with self.assertRaises(ValueError):
                tracer.info("t42.dup", Str("k", "a"), Str("k", "b"))
        finally:
            tracer.close()

    def test_wrong_field_type(self) -> None:
        tracer = Tracer(Config(service="t42-emit"))
        try:
            with self.assertRaises(TypeError):
                tracer.info("t42.bad", "not-a-field")
        finally:
            tracer.close()

    def assert_bounded(self, call) -> str:
        with self.assertRaises(Exception) as caught:
            call()
        message = str(caught.exception)
        self.assertLessEqual(len(message), 400, message)
        self.assertNotIn(LONG, message)
        self.assertIn("...", message)
        return message

    def test_long_values_are_bounded(self) -> None:
        self.assert_bounded(lambda: Tracer(Config(min_level=LONG)))
        self.assert_bounded(lambda: Tracer(Config(capacity=-(10 ** 5000))))
        with env(T42LONG_TRACE_LEVEL=LONG):
            self.assert_bounded(
                lambda: Config.from_env("T42LONG", service="t42"))
        self.assert_bounded(lambda: Reader("").query(min_level=LONG))
        with tempfile.TemporaryDirectory() as tmp:
            target = os.path.join(tmp, "events.out")
            self.assert_bounded(
                lambda: Reader("").export_file(target, format=LONG))
        self.assert_bounded(lambda: parse_id(LONG))
        self.assert_bounded(lambda: parse_go_duration(LONG))
        self.assert_bounded(lambda: parse_time(LONG))

    def test_error_budget_matches_go(self) -> None:
        self.assertEqual(MAX_ERROR_VALUE_BYTES, 120)


if __name__ == "__main__":
    unittest.main()
