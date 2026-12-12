"""Contract test: the tracekit CLI consumes Python SDK segments.

Set ``TRACEKIT_BIN`` to a built tracekit binary to run this module; CI builds
the CLI before invoking the Python suite. The tests are skipped otherwise so a
plain SDK checkout still passes.
"""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
import unittest

from tracekit_embed import Config, Dur, Int, Str, Tracer, VERSION


TRACEKIT_BIN = os.environ.get("TRACEKIT_BIN", "")


def run_cli(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [TRACEKIT_BIN, *args],
        check=False,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class CLIContractTest(unittest.TestCase):
    def test_version_matches_python_sdk(self) -> None:
        proc = run_cli("version")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout.strip(), "tracekit " + VERSION)

    def test_query_filter_and_aggregate(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-contract", capacity=64))
            for dur_ns in (1_000_000, 3_000_000):
                tracer.info(
                    "cli.job",
                    Str("queue", "inbound"),
                    Int("status", 500),
                    Dur("dur", dur_ns / 1_000_000_000),
                )
            tracer.info(
                "cli.job.error",
                Str("queue", "inbound"),
                Int("status", 503),
                Str("error", "boom"),
            )
            tracer.close()

            proc = run_cli("query", "--dir", tmp, "--event", "cli.job", "--format", "logfmt")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            lines = [line for line in proc.stdout.splitlines() if line.strip()]
            self.assertEqual(len(lines), 2, proc.stdout)
            self.assertIn("queue=inbound", lines[0])
            self.assertIn("dur=1000000", lines[0])

            proc = run_cli(
                "query", "--dir", tmp, "--event", "cli.job", "--kv", "dur>=2ms",
                "--format", "logfmt",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(len(proc.stdout.splitlines()), 1, proc.stdout)
            self.assertIn("dur=3000000", proc.stdout)

            proc = run_cli(
                "query", "--dir", tmp, "--event", "cli.job",
                "--agg", "avg", "--agg-field", "dur", "--format", "jsonl",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            agg = json.loads(proc.stdout)
            self.assertEqual(agg["agg"], "avg")
            self.assertEqual(agg["events"], 2)
            self.assertEqual(agg["samples"], 2)
            self.assertEqual(agg["value"], 2_000_000)

            proc = run_cli("query", "--dir", tmp, "--agg", "median")
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("--agg", proc.stderr)
            self.assertIn("median", proc.stderr)

    def test_stats_reads_python_segments(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-stats", capacity=64))
            tracer.info("stats.one")
            tracer.warn("stats.two")
            tracer.close()

            proc = run_cli("stats", "--dir", tmp, "--by", "event", "--json")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            stats = json.loads(proc.stdout)
            self.assertEqual(stats["events_by_name"].get("stats.one"), 1)
            self.assertEqual(stats["events_by_name"].get("stats.two"), 1)
            self.assertEqual(stats["levels"].get("warn"), 1)


if __name__ == "__main__":
    unittest.main()
