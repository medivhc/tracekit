"""Regression contract for ``bench_smoke.py --json``.

The benchmark is consumed by ``scripts/bench-gate.sh`` and by dashboards, so
its ``--json`` document is an API: stdout must contain exactly one JSON object,
progress must stay on stderr, and the keys the gate reads must keep their
shape. A timing change is fine; a structural break is not.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BENCH = ROOT / "sdk" / "python" / "bench" / "bench_smoke.py"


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
            "bench_smoke.py --json exited %d\nstdout:\n%s\nstderr:\n%s"
            % (proc.returncode, proc.stdout, proc.stderr))
    return proc, json.loads(proc.stdout)


class BenchJSONContractTest(unittest.TestCase):
    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        proc, payload = _run_json()
        text = proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), payload)
        self.assertNotIn("== emit ==", proc.stdout)
        self.assertNotIn("bench_smoke: ok", proc.stdout)
        self.assertIn("== emit ==", proc.stderr)
        self.assertIn("bench_smoke: ok", proc.stderr)

    def test_top_level_schema_is_exact(self) -> None:
        # Pin the whole document, not just the keys the gate reads: adding or
        # renaming a top-level section is a contract change and must be a
        # deliberate test update.
        _, payload = _run_json()
        self.assertEqual(
            set(payload),
            {"ok", "quick", "python", "platform", "emit", "query", "stats"},
        )

    def test_emit_schema_is_exact(self) -> None:
        _, payload = _run_json()
        self.assertEqual(set(payload["emit"]), {"memory", "persist"})
        self.assertEqual(
            set(payload["emit"]["memory"]),
            {
                "label", "count", "emitted", "written", "write_errors",
                "dropped", "internal_events", "events_per_second",
                "median_us_per_event", "min_s", "max_s",
            },
        )
        self.assertEqual(
            set(payload["emit"]["persist"]),
            set(payload["emit"]["memory"]),
        )

    def test_summary_and_emit_schema(self) -> None:
        _, payload = _run_json()
        self.assertTrue(payload["ok"], payload)
        for key in ("python", "platform", "quick", "emit", "query", "stats"):
            self.assertIn(key, payload)
        self.assertTrue(payload["quick"])
        for label in ("memory", "persist"):
            case = payload["emit"][label]
            self.assertEqual(case["label"], label)
            self.assertIsInstance(case["count"], int)
            self.assertIsInstance(case["events_per_second"], (int, float))
            self.assertIsInstance(case["median_us_per_event"], (int, float))
            self.assertIsInstance(case["emitted"], int)
            self.assertIsInstance(case["written"], int)
            self.assertIsInstance(case["write_errors"], int)
        self.assertEqual(payload["emit"]["persist"]["write_errors"], 0)

    def test_query_cases_schema(self) -> None:
        _, payload = _run_json()
        cases = payload["query"]["cases"]
        self.assertEqual(
            set(cases),
            {"scan-all", "query-filtered", "query-limit100", "agg-p95-dur"},
        )
        for name, case in cases.items():
            with self.subTest(case=name):
                self.assertIn("hits", case)
                self.assertIn("median_ms", case)
                self.assertIn("throughput", case)
                self.assertIn(case["unit"], ("events", "queries"))
                self.assertGreaterEqual(case["hits"], 0)
                self.assertGreaterEqual(case["throughput"], 0)

    def test_stats_cases_schema(self) -> None:
        _, payload = _run_json()
        stats = payload["stats"]
        self.assertEqual(stats["cases"].keys(), {"empty", "full"})
        self.assertEqual(stats["cases"]["empty"]["occupancy"], 0)
        self.assertEqual(stats["cases"]["full"]["occupancy"], stats["capacity"])
        for label, case in stats["cases"].items():
            with self.subTest(case=label):
                self.assertGreaterEqual(case["ring_len"], 0)
                self.assertGreaterEqual(case["emitted"], 0)
                self.assertIn("median_us_per_call", case)
                self.assertIn("calls_per_second", case)

    def test_json_values_are_finite_and_serializable(self) -> None:
        # Assert on the raw text as well: Python's json encoder writes the
        # non-standard NaN/Infinity tokens by default, which many consumers
        # reject even though json.loads accepts them back.
        proc, payload = _run_json()
        self.assertNotIn("Infinity", proc.stdout)
        self.assertNotIn("NaN", proc.stdout)
        self.assertIsInstance(payload["query"]["corpus"]["sha256"], str)


if __name__ == "__main__":
    unittest.main()
