"""Regression contract for ``bench_prefilter.py --json`` (T-58).

``bench_prefilter.py`` isolates the Python read-side header prefilter helper
used by ``scan``/``query``/``export``/aggregate. Its ``--json`` document is a
small reporting API like the other SDK benchmarks: stdout must be one JSON
document, progress stays on stderr and every scenario must keep its expected
decision.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BENCH = ROOT / "sdk" / "python" / "bench" / "bench_prefilter.py"

EXPECTED_CASES = {
    "canonical/reject-event": True,
    "canonical/reject-level": True,
    "canonical/reject-time": True,
    "canonical/reject-trace": True,
    "canonical/match-event": False,
    "canonical/reject-complex-glob": True,
    "fallback/complex-glob-match": False,
    "fallback/escaped-value": False,
    "fallback/reordered": False,
    "fallback/spaced": False,
    "fallback/nested-kv": False,
}


class BenchPrefilterJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        env = {
            key: value for key, value in os.environ.items()
            if not key.startswith("TRACEKIT_")
        }
        pythonpath = str(ROOT / "sdk" / "python")
        existing = env.get("PYTHONPATH")
        env["PYTHONPATH"] = pythonpath + ((os.pathsep + existing) if existing else "")
        cls.proc = subprocess.run(
            [sys.executable, str(BENCH), "--quick", "--json"],
            cwd=str(ROOT),
            env=env,
            capture_output=True,
            text=True,
            timeout=180,
        )
        if cls.proc.returncode != 0:
            raise AssertionError(
                "bench_prefilter.py --quick --json exited %d\nstdout:\n%s\nstderr:\n%s"
                % (cls.proc.returncode, cls.proc.stdout, cls.proc.stderr))
        cls.payload = json.loads(cls.proc.stdout)

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("bench_prefilter iterations=", self.proc.stdout)
        self.assertNotIn("| canonical/reject-event |", self.proc.stdout)
        self.assertIn("bench_prefilter iterations=", self.proc.stderr)
        self.assertIn("| canonical/reject-event |", self.proc.stderr)
        self.assertIn("bench_prefilter: ok", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_schema_and_expected_decisions(self) -> None:
        payload = self.payload
        self.assertTrue(payload["ok"], payload)
        self.assertTrue(payload["quick"])
        self.assertEqual(
            set(payload),
            {"ok", "quick", "python", "platform", "iterations", "runs",
             "cases"},
        )
        self.assertEqual(payload["runs"], 1)
        self.assertEqual(set(payload["cases"]), set(EXPECTED_CASES))
        expected_keys = {
            "bytes", "want", "median_ns", "min_ns", "max_ns",
            "throughput_mb_s",
        }
        for name, want in EXPECTED_CASES.items():
            with self.subTest(case=name):
                case = payload["cases"][name]
                self.assertEqual(set(case), expected_keys)
                self.assertIs(case["want"], want)
                self.assertGreater(case["bytes"], 0)
                self.assertGreater(case["median_ns"], 0)
                self.assertLessEqual(case["min_ns"], case["median_ns"])
                self.assertLessEqual(case["median_ns"], case["max_ns"])
                self.assertGreater(case["throughput_mb_s"], 0)


if __name__ == "__main__":
    unittest.main()
