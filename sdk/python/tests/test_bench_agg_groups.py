"""Regression contract for ``bench_agg_groups.py --json`` (T-61).

``bench_agg_groups.py`` measures the Python read-side group aggregation used by
``aggregate_groups``/``Reader.aggregate_groups``. Its ``--json`` document is a
small reporting API like the other SDK benchmarks: stdout must be exactly one
JSON document, progress stays on stderr, and every case must be validated
against an independent tally before being timed.

The tests also prove the validation is real: a deliberately wrong oracle must
make the script exit non-zero instead of reporting ``ok``.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BENCH = ROOT / "sdk" / "python" / "bench" / "bench_agg_groups.py"

EXPECTED_CASES = {
    "groups-count-level",
    "groups-count-event",
    "groups-p95-dur-level",
    "groups-count-kv-path",
}


def _env() -> dict:
    env = {
        key: value for key, value in os.environ.items()
        if not key.startswith("TRACEKIT_")
    }
    pythonpath = [str(ROOT / "sdk" / "python"), str(BENCH.parent)]
    existing = env.get("PYTHONPATH")
    if existing:
        pythonpath.append(existing)
    env["PYTHONPATH"] = os.pathsep.join(pythonpath)
    return env


class BenchAggGroupsJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.proc = subprocess.run(
            [sys.executable, str(BENCH), "--quick", "--json"],
            cwd=str(ROOT),
            env=_env(),
            capture_output=True,
            text=True,
            timeout=180,
        )
        if cls.proc.returncode != 0:
            raise AssertionError(
                "bench_agg_groups.py --quick --json exited %d\nstdout:\n%s\nstderr:\n%s"
                % (cls.proc.returncode, cls.proc.stdout, cls.proc.stderr))
        cls.payload = json.loads(cls.proc.stdout)

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("bench_agg_groups: ok", self.proc.stdout)
        self.assertNotIn("| groups-count-level |", self.proc.stdout)
        self.assertIn("bench_agg_groups: ok", self.proc.stderr)
        self.assertIn("| groups-count-level |", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_top_level_schema_is_exact(self) -> None:
        self.assertEqual(
            set(self.payload),
            {"ok", "quick", "python", "platform", "events", "runs",
             "corpus", "cases"},
        )
        self.assertTrue(self.payload["ok"])
        self.assertTrue(self.payload["quick"])
        self.assertEqual(self.payload["runs"], 1)

    def test_case_schema_and_group_counts(self) -> None:
        cases = self.payload["cases"]
        self.assertEqual(set(cases), EXPECTED_CASES)
        for name, case in cases.items():
            with self.subTest(case=name):
                self.assertEqual(
                    set(case),
                    {"groups", "median_ms", "min_ms", "max_ms",
                     "events_per_second"},
                )
                self.assertGreater(case["groups"], 0)
                self.assertGreater(case["median_ms"], 0.0)
                self.assertGreater(case["events_per_second"], 0.0)
                self.assertLessEqual(case["min_ms"], case["median_ms"])
                self.assertGreaterEqual(case["max_ms"], case["median_ms"])
        # The kv:path case must see many groups, not a single collapsed one.
        self.assertGreater(cases["groups-count-kv-path"]["groups"], 10)
        self.assertEqual(cases["groups-count-event"]["groups"], 3)
        self.assertEqual(cases["groups-count-level"]["groups"], 4)

    def test_corpus_spec_matches_event_count(self) -> None:
        corpus = self.payload["corpus"]
        self.assertEqual(set(corpus), {"dir", "path", "events", "bytes",
                                       "sha256"})
        self.assertEqual(corpus["events"], self.payload["events"])
        self.assertGreater(corpus["bytes"], 0)
        self.assertEqual(len(corpus["sha256"]), 64)


class BenchAggGroupsValidationTest(unittest.TestCase):
    def test_wrong_oracle_makes_the_benchmark_fail(self) -> None:
        # Import the benchmark, corrupt its oracle, and require a non-zero exit
        # with a FAIL line. This guards against hard-coded "ok" output.
        code = (
            "import sys\n"
            "sys.path.insert(0, %r)\n"
            "import bench_agg_groups as b\n"
            "real = b.oracle\n"
            "def broken(n):\n"
            "    out = real(n)\n"
            "    out['level'] = dict(out['level'])\n"
            "    out['level']['info'] += 1\n"
            "    return out\n"
            "b.oracle = broken\n"
            "sys.argv = ['bench_agg_groups', '--quick', '--json']\n"
            "sys.exit(b.main())\n"
        ) % str(BENCH.parent)
        proc = subprocess.run(
            [sys.executable, "-c", code],
            cwd=str(ROOT),
            env=_env(),
            capture_output=True,
            text=True,
            timeout=180,
        )
        self.assertNotEqual(proc.returncode, 0, proc.stderr[-500:])
        self.assertIn("bench_agg_groups: FAIL:", proc.stderr)
        payload = json.loads(proc.stdout)
        self.assertFalse(payload["ok"])


if __name__ == "__main__":
    unittest.main()
