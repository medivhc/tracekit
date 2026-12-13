"""P31 pre-release regression for the Python embed SDK.

This suite covers the release gates that span package boundaries: a clean
process import, the stats/tail calls shared with the Go CLI, and the public
exception paths. CLI cases are skipped unless ``TRACEKIT_BIN`` is set, matching
the rest of the Python suite.
"""

from __future__ import annotations

import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

from tracekit_embed import (
    Config,
    ErrClosed,
    ErrInvalidConfig,
    Int,
    QueryError,
    Reader,
    Str,
    Tracer,
    VERSION,
    __version__,
)

PACKAGE = pathlib.Path(__file__).resolve().parents[1]
TRACEKIT_BIN = os.environ.get("TRACEKIT_BIN", "")


def run_cli(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [TRACEKIT_BIN, *args],
        check=False,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


def clean_python_env() -> dict:
    env = {key: value for key, value in os.environ.items()
           if not key.startswith("TRACEKIT_")}
    env["PYTHONPATH"] = str(PACKAGE) + (
        os.pathsep + env["PYTHONPATH"] if env.get("PYTHONPATH") else ""
    )
    return env


class ImportTest(unittest.TestCase):
    def test_clean_process_imports_public_surface(self) -> None:
        code = (
            "import tracekit_embed as t\n"
            "from tracekit_embed import Config, Reader, Tracer, VERSION, __version__\n"
            "assert VERSION == __version__ == %r\n"
            "assert callable(Tracer) and callable(Reader) and callable(Config)\n"
            "print(t.VERSION)\n" % VERSION
        )
        proc = subprocess.run(
            [sys.executable, "-S", "-c", code],
            env=clean_python_env(),
            check=False,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout.strip(), VERSION)


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class StatsAndTailTest(unittest.TestCase):
    def _write_segments(self, directory: str) -> Tracer:
        tracer = Tracer(Config(dir=directory, service="p31-release", capacity=64))
        tracer.info("release.one", Str("phase", "import"))
        tracer.warn("release.two", Int("attempt", 2))
        tracer.info("other.event")
        tracer.close()
        return tracer

    def test_python_stats_and_cli_stats_agree(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = self._write_segments(tmp)
            stats = tracer.stats()
            self.assertTrue(stats.closed)
            self.assertTrue(stats.persist)
            self.assertEqual(stats.capacity, 64)
            self.assertEqual(stats.rejected, 0)
            self.assertIsNone(stats.last_error)
            self.assertGreaterEqual(stats.written, 1)
            self.assertGreaterEqual(stats.segments, 1)
            self.assertEqual(stats.emitted, stats.written)

            proc = run_cli("stats", "--dir", tmp, "--json")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            cli = json.loads(proc.stdout)
            self.assertEqual(cli["events"], stats.written)
            self.assertEqual(cli["segments"], stats.segments)
            self.assertEqual(cli["levels"].get("warn"), 1)
            self.assertEqual(cli["events_by_name"].get("release.one"), 1)
            self.assertEqual(cli["events_by_name"].get("other.event"), 1)

    def test_tail_snapshot_reads_python_segments(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            self._write_segments(tmp)
            proc = run_cli(
                "tail", "--dir", tmp, "--follow=false",
                "--event", "release.*", "-n", "10",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            events = [
                json.loads(line) for line in proc.stdout.splitlines() if line.strip()
            ]
            self.assertEqual(
                [event["event"] for event in events], ["release.one", "release.two"]
            )
            self.assertEqual(events[0]["level"], "info")
            self.assertEqual(events[0]["kv"].get("phase"), "import")
            self.assertEqual(events[1]["level"], "warn")
            self.assertEqual(events[1]["kv"].get("attempt"), 2)


class ExceptionPathTest(unittest.TestCase):
    def test_invalid_config(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(capacity=-1))
        self.assertIsInstance(caught.exception, ValueError)
        self.assertIn("capacity", str(caught.exception))

    def test_invalid_emit_level(self) -> None:
        tracer = Tracer(Config(dir="", service="p31-errors"))
        try:
            with self.assertRaises(ValueError) as caught:
                tracer.emit("loud", "release.bad")
            self.assertIn("loud", str(caught.exception))
        finally:
            tracer.close()

    def test_closed_flush_and_rejected_emit(self) -> None:
        tracer = Tracer(Config(dir="", service="p31-errors"))
        tracer.close()
        with self.assertRaises(ErrClosed) as caught:
            tracer.flush()
        self.assertIsInstance(caught.exception, RuntimeError)

        before = tracer.stats().rejected
        tracer.info("release.after_close")
        stats = tracer.stats()
        self.assertTrue(stats.closed)
        self.assertEqual(stats.rejected, before + 1)

    def test_bad_segment_raises_query_error(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "bad.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("{not json\n")
            with self.assertRaises(QueryError) as caught:
                Reader(tmp).query()
            self.assertIsInstance(caught.exception, ValueError)
            self.assertIn("bad.ndjson", str(caught.exception))
            self.assertEqual(Reader(tmp).query(skip_bad=True), [])


if __name__ == "__main__":
    unittest.main()
