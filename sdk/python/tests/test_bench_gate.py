"""Benchmark regression gate for the Python SDK key paths.

The gate compares a fresh ``bench_smoke.py`` run with ``bench/baseline.json``
and fails when throughput drops by more than the baseline threshold (10% by
default). It is opt-in so the normal unit-test suite stays fast and stable:

    TRACEKIT_BENCH_GATE=1 PYTHONPATH=sdk/python \
      python3 -m unittest discover -s sdk/python/tests -t sdk/python \
      -p 'test_bench_gate.py' -v

CI runs it from ``scripts/bench-gate.sh``; a merge is blocked on failure.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
BASELINE_PATH = ROOT / "bench" / "baseline.json"
BENCH = ROOT / "sdk" / "python" / "bench" / "bench_smoke.py"


def _limit(base: float, threshold: float) -> float:
    """Minimum acceptable value for a higher-is-better metric."""
    return base * (1.0 - threshold)


def _regressed(current: float, base: float, threshold: float) -> bool:
    return current < _limit(base, threshold)


class BenchGateMathTest(unittest.TestCase):
    def test_threshold_boundary(self) -> None:
        self.assertAlmostEqual(_limit(100.0, 0.10), 90.0)
        cases = [
            (95.0, False),
            (90.0, False),  # exactly -10% is still allowed
            (89.999, True),
            (80.0, True),
        ]
        for current, want in cases:
            with self.subTest(current=current):
                self.assertEqual(_regressed(current, 100.0, 0.10), want)


@unittest.skipUnless(
    os.environ.get("TRACEKIT_BENCH_GATE") == "1",
    "set TRACEKIT_BENCH_GATE=1 to run the >10% benchmark regression gate",
)
class BenchRegressionGateTest(unittest.TestCase):
    def test_python_key_paths_within_threshold(self) -> None:
        baseline = json.loads(BASELINE_PATH.read_text(encoding="utf-8"))
        threshold = float(baseline.get("threshold", 0.10))
        override = os.environ.get("TRACEKIT_BENCH_GATE_THRESHOLD")
        if override:
            threshold = float(override)
        if threshold <= 0:
            self.fail("benchmark threshold must be > 0, got %r" % threshold)

        env = {
            key: value for key, value in os.environ.items()
            if not key.startswith("TRACEKIT_")
        }
        pythonpath = str(ROOT / "sdk" / "python")
        existing = env.get("PYTHONPATH")
        env["PYTHONPATH"] = pythonpath + ((os.pathsep + existing) if existing else "")
        proc = subprocess.run(
            [sys.executable, str(BENCH), "--json", "--runs", "3"],
            cwd=str(ROOT),
            env=env,
            capture_output=True,
            text=True,
            timeout=300,
        )
        if proc.returncode != 0:
            self.fail(
                "bench_smoke.py exited %d\nstdout:\n%s\nstderr:\n%s"
                % (proc.returncode, proc.stdout, proc.stderr))
        payload = json.loads(proc.stdout)
        self.assertTrue(payload.get("ok"), payload)

        metrics = {
            "emit_memory_eps": payload["emit"]["memory"]["events_per_second"],
            "emit_persist_eps": payload["emit"]["persist"]["events_per_second"],
            "scan_eps": payload["query"]["cases"]["scan-all"]["throughput"],
            "query_filtered_eps": payload["query"]["cases"]["query-filtered"]["throughput"],
            "query_limit100_qps": payload["query"]["cases"]["query-limit100"]["throughput"],
            "agg_p95_eps": payload["query"]["cases"]["agg-p95-dur"]["throughput"],
        }
        base = baseline.get("python", {})
        problems = []
        for name, current in metrics.items():
            expected = base.get(name)
            if not expected or expected <= 0:
                problems.append("%s: baseline missing or non-positive" % name)
                continue
            minimum = _limit(float(expected), threshold)
            print("bench-gate: %-22s current=%12.0f baseline=%12.0f min=%12.0f"
                  % (name, current, expected, minimum))
            if _regressed(float(current), float(expected), threshold):
                problems.append(
                    "%s throughput %.0f < %.0f (baseline %.0f, -%.0f%%)"
                    % (name, current, minimum, expected, threshold * 100))
        if problems:
            self.fail("Python benchmark regression (>%.0f%%):\n%s"
                      % (threshold * 100, "\n".join(problems)))


if __name__ == "__main__":
    unittest.main()
