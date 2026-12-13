"""Regression contract for ``bench_sampling.py --json``.

The trace on/off benchmark feeds ``docs/benchmarks.md`` and dashboards, so its
``--json`` document is an API: stdout must contain exactly one JSON object,
progress must stay on stderr, and the disabled/filtered cases must keep
reporting zero recorded events. Timing changes are fine; a structural break or
a change that makes ``disabled`` record events is not.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BENCH = ROOT / "sdk" / "python" / "bench" / "bench_sampling.py"


def _run_json(*args: str) -> tuple[subprocess.CompletedProcess, dict]:
    env = {
        key: value for key, value in os.environ.items()
        if not key.startswith("TRACEKIT_")
    }
    pythonpath = str(ROOT / "sdk" / "python")
    existing = env.get("PYTHONPATH")
    env["PYTHONPATH"] = pythonpath + ((os.pathsep + existing) if existing else "")
    proc = subprocess.run(
        [sys.executable, str(BENCH), "--quick", "--json", *args],
        cwd=str(ROOT),
        env=env,
        capture_output=True,
        text=True,
        timeout=180,
    )
    if proc.returncode != 0:
        raise AssertionError(
            "bench_sampling.py --json exited %d\nstdout:\n%s\nstderr:\n%s"
            % (proc.returncode, proc.stdout, proc.stderr))
    return proc, json.loads(proc.stdout)


class BenchSamplingJSONContractTest(unittest.TestCase):
    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        proc, payload = _run_json()
        text = proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), payload)
        self.assertNotIn("== trace sampling on/off ==", proc.stdout)
        self.assertNotIn("bench_sampling: ok", proc.stdout)
        self.assertIn("== trace sampling on/off ==", proc.stderr)
        self.assertIn("bench_sampling: ok", proc.stderr)

    def test_top_level_schema_is_exact(self) -> None:
        _, payload = _run_json()
        self.assertEqual(
            set(payload),
            {
                "ok", "quick", "python", "platform", "count", "runs",
                "cases", "ratios",
            },
        )

    def test_cases_and_ratios_schema(self) -> None:
        _, payload = _run_json()
        self.assertEqual(set(payload["cases"]), {"disabled", "filtered", "enabled"})
        self.assertEqual(
            set(payload["ratios"]),
            {
                "enabled_over_disabled", "enabled_over_filtered",
                "filtered_over_disabled",
            },
        )
        expected = {
            "label", "count", "median_us_per_event", "events_per_second",
            "min_s", "max_s", "emitted", "internal_events", "dropped",
            "written", "write_errors",
        }
        for label, case in payload["cases"].items():
            with self.subTest(case=label):
                self.assertEqual(set(case), expected)
                self.assertEqual(case["label"], label)
                self.assertIsInstance(case["emitted"], int)
                self.assertIsInstance(case["median_us_per_event"], (int, float))

    def test_disabled_and_filtered_record_nothing(self) -> None:
        _, payload = _run_json()
        self.assertTrue(payload["ok"], payload)
        self.assertEqual(payload["cases"]["disabled"]["emitted"], 0)
        self.assertEqual(payload["cases"]["filtered"]["emitted"], 0)
        self.assertGreaterEqual(
            payload["cases"]["enabled"]["emitted"], payload["count"])

    def test_json_values_are_finite_and_serializable(self) -> None:
        proc, payload = _run_json()
        self.assertNotIn("Infinity", proc.stdout)
        self.assertNotIn("NaN", proc.stdout)
        for name, value in payload["ratios"].items():
            with self.subTest(ratio=name):
                self.assertGreaterEqual(value, 0)


if __name__ == "__main__":
    unittest.main()
