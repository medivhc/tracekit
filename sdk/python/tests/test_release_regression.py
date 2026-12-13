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


class ExportParityTest(unittest.TestCase):
    def _write_segments(self, directory: str) -> Tracer:
        tracer = Tracer(Config(dir=directory, service="t35-release", capacity=64))
        tracer.info("release.one", Str("phase", "import"))
        tracer.warn("release.two", Int("attempt", 2))
        tracer.info("release.three")
        tracer.info("other.event")
        tracer.close()
        return tracer

    @unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
    def test_python_export_and_cli_export_agree(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            self._write_segments(tmp)
            reader = Reader(tmp)
            py_jsonl = os.path.join(tmp, "py.jsonl")
            py_csv = os.path.join(tmp, "py.csv")
            jsonl_stats = reader.export(py_jsonl, event="release.*")
            csv_stats = reader.export(py_csv, event="release.*", format="csv")
            self.assertEqual(
                (jsonl_stats.matched, jsonl_stats.written, jsonl_stats.skipped),
                (3, 3, 0),
            )
            self.assertEqual((csv_stats.matched, csv_stats.written), (3, 3))

            cli_jsonl = run_cli(
                "query", "--dir", tmp, "--event", "release.*", "--format", "jsonl"
            )
            cli_csv = run_cli(
                "query", "--dir", tmp, "--event", "release.*", "--format", "csv"
            )
            self.assertEqual(cli_jsonl.returncode, 0, cli_jsonl.stderr)
            self.assertEqual(cli_csv.returncode, 0, cli_csv.stderr)
            with open(py_jsonl, "rb") as fh:
                self.assertEqual(fh.read(), cli_jsonl.stdout.encode("utf-8"))
            with open(py_csv, "rb") as fh:
                self.assertEqual(fh.read(), cli_csv.stdout.encode("utf-8"))

            names = [
                json.loads(line)["event"]
                for line in cli_jsonl.stdout.splitlines()
                if line.strip()
            ]
            self.assertEqual(names, ["release.one", "release.two", "release.three"])

    def test_export_error_paths_are_actionable(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            self._write_segments(tmp)
            reader = Reader(tmp)
            target = os.path.join(tmp, "out.jsonl")
            reader.export(target)
            with self.assertRaises(FileExistsError):
                reader.export(target)
            reader.export(target, overwrite=True)

            bad = os.path.join(tmp, "bad.out")
            with self.assertRaises(QueryError) as caught:
                reader.export(bad, format="yaml")
            self.assertIn("unknown export format", str(caught.exception))
            self.assertFalse(os.path.exists(bad))


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class CliErrorPathTest(unittest.TestCase):
    def test_cli_stats_tail_and_export_errors(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            missing = os.path.join(tmp, "missing")
            for args in (
                ("stats", "--dir", missing),
                ("tail", "--dir", missing, "--follow=false", "-n", "0"),
                ("query", "--dir", missing, "--format", "csv"),
            ):
                proc = run_cli(*args)
                self.assertNotEqual(proc.returncode, 0, proc.stdout)
                self.assertEqual(proc.stdout, "")
                self.assertIn("tracekit " + args[0], proc.stderr)

            tracer = Tracer(Config(dir=tmp, service="t35-errors", capacity=16))
            tracer.info("release.one")
            tracer.close()
            bad_format = run_cli(
                "query", "--dir", tmp, "--format", "yaml"
            )
            self.assertNotEqual(bad_format.returncode, 0)
            self.assertIn("tracekit query:", bad_format.stderr)
            self.assertIn("unknown", bad_format.stderr)

            with open(os.path.join(tmp, "bad.ndjson"), "w", encoding="utf-8") as fh:
                fh.write("{not json\n")
            bad_segment = run_cli("query", "--dir", tmp)
            self.assertNotEqual(bad_segment.returncode, 0)
            self.assertIn("bad.ndjson", bad_segment.stderr)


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
