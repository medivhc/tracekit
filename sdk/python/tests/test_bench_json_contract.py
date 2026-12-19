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


def _run_script_json(script: str, *args: str) -> tuple[subprocess.CompletedProcess, dict]:
    env = {
        key: value for key, value in os.environ.items()
        if not key.startswith("TRACEKIT_")
    }
    pythonpath = str(ROOT / "sdk" / "python")
    existing = env.get("PYTHONPATH")
    env["PYTHONPATH"] = pythonpath + ((os.pathsep + existing) if existing else "")
    bench = ROOT / "sdk" / "python" / "bench" / script
    proc = subprocess.run(
        [sys.executable, str(bench), "--quick", "--json", *args],
        cwd=str(ROOT),
        env=env,
        capture_output=True,
        text=True,
        timeout=180,
    )
    if proc.returncode != 0:
        raise AssertionError(
            "%s --json exited %d\nstdout:\n%s\nstderr:\n%s"
            % (script, proc.returncode, proc.stdout, proc.stderr))
    return proc, json.loads(proc.stdout)


class BenchReadJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.proc, cls.payload = _run_script_json("bench_read.py")

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("corpus events=", self.proc.stdout)
        self.assertNotIn("| scan-all", self.proc.stdout)
        self.assertIn("corpus events=", self.proc.stderr)
        self.assertIn("| scan-all", self.proc.stderr)
        self.assertIn("bench_read: ok", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_schema_and_invariants(self) -> None:
        payload = self.payload
        self.assertTrue(payload["ok"], payload)
        self.assertTrue(payload["quick"])
        self.assertEqual(
            set(payload),
            {"ok", "quick", "python", "platform", "events", "runs",
             "corpus", "cases"},
        )
        self.assertEqual(payload["events"], 2_000)
        self.assertEqual(payload["runs"], 1)
        self.assertEqual(
            set(payload["cases"]),
            {"scan-all", "query-all", "query-filtered", "query-limit100",
             "agg-p95-dur"},
        )
        corpus = payload["corpus"]
        self.assertEqual(
            set(corpus), {"dir", "path", "events", "bytes", "sha256"})
        self.assertEqual(corpus["events"], payload["events"])
        self.assertEqual(len(corpus["sha256"]), 64)
        expected_keys = {
            "hits", "median_ms", "min_ms", "max_ms", "throughput", "unit",
        }
        for name, case in payload["cases"].items():
            with self.subTest(case=name):
                self.assertEqual(set(case), expected_keys)
                self.assertIn(case["unit"], ("events", "queries"))
                self.assertGreaterEqual(case["hits"], 0)
                self.assertLessEqual(case["min_ms"], case["max_ms"])
                self.assertGreaterEqual(case["median_ms"], case["min_ms"])
                self.assertLessEqual(case["median_ms"], case["max_ms"])
                self.assertGreater(case["throughput"], 0)
        cases = payload["cases"]
        self.assertEqual(cases["scan-all"]["hits"], payload["events"])
        self.assertEqual(cases["query-all"]["hits"], payload["events"])
        self.assertEqual(cases["query-limit100"]["hits"], 100)
        self.assertGreater(cases["agg-p95-dur"]["hits"], 0)


class BenchIndexJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.proc, cls.payload = _run_script_json("bench_index.py")

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("corpus events=", self.proc.stdout)
        self.assertNotIn("| scan-window-off", self.proc.stdout)
        self.assertIn("corpus events=", self.proc.stderr)
        self.assertIn("| scan-window-off", self.proc.stderr)
        self.assertIn("bench_index: ok", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_schema_and_invariants(self) -> None:
        payload = self.payload
        self.assertTrue(payload["ok"], payload)
        self.assertTrue(payload["quick"])
        self.assertEqual(
            set(payload),
            {"ok", "quick", "python", "platform", "events", "runs",
             "segment_events", "corpus", "cases", "index", "ratios"},
        )
        self.assertEqual(payload["events"], 4_000)
        self.assertEqual(payload["runs"], 1)
        self.assertEqual(payload["segment_events"], 500)
        corpus = payload["corpus"]
        self.assertEqual(
            set(corpus),
            {"dir", "events", "segments", "bytes", "window_since_ns"},
        )
        self.assertEqual(corpus["events"], payload["events"])
        self.assertEqual(corpus["segments"], 8)
        self.assertEqual(
            corpus["window_since_ns"],
            1_797_037_200_000_000_000 + (payload["events"] - 2_000) * 1_000_000,
        )
        self.assertEqual(
            set(payload["cases"]),
            {"scan-window-off", "scan-window-on", "export-window-off",
             "export-window-on", "scan-full-off", "scan-full-on",
             "export-full-off", "export-full-on"},
        )
        expected_keys = {
            "hits", "median_ms", "min_ms", "max_ms", "throughput",
        }
        for name, case in payload["cases"].items():
            with self.subTest(case=name):
                self.assertEqual(set(case), expected_keys)
                self.assertLessEqual(case["min_ms"], case["max_ms"])
                self.assertGreaterEqual(case["median_ms"], case["min_ms"])
                self.assertLessEqual(case["median_ms"], case["max_ms"])
                self.assertGreaterEqual(case["throughput"], 0)
        for scenario in ("scan-window", "export-window"):
            self.assertEqual(payload["cases"][scenario + "-off"]["hits"], 2_000)
            self.assertEqual(payload["cases"][scenario + "-on"]["hits"], 2_000)
        for scenario in ("scan-full", "export-full"):
            self.assertEqual(payload["cases"][scenario + "-off"]["hits"], 4_000)
            self.assertEqual(payload["cases"][scenario + "-on"]["hits"], 4_000)
        self.assertEqual(set(payload["index"]), {"build", "load"})
        for name, entry in payload["index"].items():
            with self.subTest(index=name):
                self.assertEqual(
                    set(entry),
                    {"segments", "median_ms", "min_ms", "max_ms"},
                )
                self.assertEqual(entry["segments"], corpus["segments"])
                self.assertLessEqual(entry["min_ms"], entry["max_ms"])
                self.assertGreaterEqual(entry["median_ms"], entry["min_ms"])
                self.assertLessEqual(entry["median_ms"], entry["max_ms"])
        self.assertEqual(
            set(payload["ratios"]),
            {"scan-window", "export-window", "scan-full", "export-full"},
        )
        for name, value in payload["ratios"].items():
            with self.subTest(ratio=name):
                self.assertGreaterEqual(value, 0)


class BenchEmitJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.proc, cls.payload = _run_script_json("bench_emit.py")

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("events/s", self.proc.stdout)
        self.assertIn("events/s", self.proc.stderr)
        self.assertIn("bench_emit: ok", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_schema_and_invariants(self) -> None:
        payload = self.payload
        self.assertTrue(payload["ok"], payload)
        self.assertTrue(payload["quick"])
        self.assertEqual(
            set(payload), {"ok", "quick", "python", "platform", "cases"})
        self.assertEqual(set(payload["cases"]), {"memory", "persist"})
        expected_keys = {
            "label", "count", "median_us_per_event", "events_per_second",
            "min_s", "max_s", "emitted", "internal_events", "dropped",
            "written", "write_errors",
        }
        for label, case in payload["cases"].items():
            with self.subTest(case=label):
                self.assertEqual(set(case), expected_keys)
                self.assertEqual(case["label"], label)
                self.assertIsInstance(case["count"], int)
                self.assertGreater(case["count"], 0)
                self.assertGreater(case["events_per_second"], 0)
                self.assertGreater(case["median_us_per_event"], 0)
                self.assertLessEqual(case["min_s"], case["max_s"])
                self.assertGreaterEqual(case["emitted"], case["count"])
                self.assertGreaterEqual(case["internal_events"], 0)
                self.assertGreaterEqual(case["dropped"], 0)
                self.assertGreaterEqual(case["written"], 0)
                self.assertEqual(case["write_errors"], 0)
        memory = payload["cases"]["memory"]
        persist = payload["cases"]["persist"]
        self.assertEqual(memory["count"], 20_000)
        self.assertEqual(persist["count"], 10_000)
        self.assertGreaterEqual(persist["written"], persist["count"])


class BenchBridgeJSONContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.proc, cls.payload = _run_script_json("bench_bridge.py")

    def test_stdout_is_one_json_document_and_progress_is_stderr(self) -> None:
        text = self.proc.stdout.strip()
        self.assertTrue(text.startswith("{") and text.endswith("}"), text[:80])
        self.assertEqual(json.loads(text), self.payload)
        self.assertNotIn("corpus events=", self.proc.stdout)
        self.assertNotIn("| query-all", self.proc.stdout)
        self.assertIn("corpus events=", self.proc.stderr)
        self.assertIn("| query-all", self.proc.stderr)
        self.assertIn("| query-all-stats |", self.proc.stderr)
        self.assertIn("| query-limit100-stats |", self.proc.stderr)
        self.assertIn("bench_bridge: ok", self.proc.stderr)
        self.assertNotIn("Infinity", self.proc.stdout)
        self.assertNotIn("NaN", self.proc.stdout)

    def test_schema_and_invariants(self) -> None:
        payload = self.payload
        self.assertTrue(payload["ok"], payload)
        self.assertTrue(payload["quick"])
        self.assertEqual(
            set(payload),
            {"ok", "quick", "python", "platform", "events", "runs",
             "corpus", "cases"},
        )
        self.assertEqual(payload["events"], 2_000)
        self.assertEqual(payload["runs"], 1)
        corpus = payload["corpus"]
        self.assertEqual(
            set(corpus), {"dir", "path", "events", "bytes", "sha256"})
        self.assertEqual(corpus["events"], payload["events"])
        self.assertEqual(len(corpus["sha256"]), 64)
        self.assertEqual(
            set(payload["cases"]),
            {"ingest-sync", "query-all", "query-all-stats",
             "query-filtered", "query-filtered-stats", "query-exact",
             "query-exact-stats", "query-levels", "query-levels-stats",
             "query-limit100", "query-limit100-stats", "stats"},
        )
        expected_keys = {
            "hits", "median_ms", "min_ms", "max_ms", "throughput", "unit",
        }
        for name, case in payload["cases"].items():
            with self.subTest(case=name):
                self.assertEqual(set(case), expected_keys)
                self.assertIn(case["unit"], ("events", "queries"))
                self.assertLessEqual(case["min_ms"], case["max_ms"])
                self.assertGreaterEqual(case["median_ms"], case["min_ms"])
                self.assertLessEqual(case["median_ms"], case["max_ms"])
                self.assertGreater(case["throughput"], 0)
        cases = payload["cases"]
        self.assertEqual(cases["ingest-sync"]["hits"], payload["events"])
        self.assertEqual(cases["query-all"]["hits"], payload["events"])
        self.assertEqual(cases["query-all-stats"]["hits"], payload["events"])
        self.assertEqual(cases["query-filtered"]["hits"], 200)
        self.assertEqual(cases["query-filtered-stats"]["hits"], 200)
        self.assertEqual(cases["query-exact"]["hits"], 1_200)
        self.assertEqual(cases["query-exact-stats"]["hits"], 1_200)
        self.assertEqual(cases["query-levels"]["hits"], 300)
        self.assertEqual(cases["query-levels-stats"]["hits"], 300)
        self.assertEqual(cases["query-limit100"]["hits"], 100)
        self.assertEqual(cases["query-limit100-stats"]["hits"], 100)
        self.assertEqual(cases["stats"]["hits"], payload["events"])
        for name in ("ingest-sync", "query-all", "query-all-stats",
                     "query-filtered", "query-filtered-stats", "query-exact",
                     "query-exact-stats", "query-levels",
                     "query-levels-stats"):
            self.assertEqual(cases[name]["unit"], "events")
        for name in ("query-limit100", "query-limit100-stats", "stats"):
            self.assertEqual(cases[name]["unit"], "queries")


if __name__ == "__main__":
    unittest.main()
