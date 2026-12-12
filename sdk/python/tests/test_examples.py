"""Syntax and runnable smoke tests for every shipped Python example.

The SDK examples are documentation: a stale import, a renamed helper or a
broken CLI flag should fail the regular ``pytest sdk/python/tests`` run instead
of being discovered by a user copying the snippet.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from tracekit_embed import load_events

ROOT = Path(__file__).resolve().parents[3]
PYTHONPATH = ROOT / "sdk" / "python"
SKIP_DIRS = {".git", "__pycache__", ".pytest_cache", ".venv", "node_modules"}


def _env() -> dict:
    env = {}
    for key, value in os.environ.items():
        if key.startswith(("TRACEKIT_", "CERTWARDEN_", "PLATOON_", "AGENT_", "PYAPP_")):
            continue
        env[key] = value
    existing = env.get("PYTHONPATH")
    env["PYTHONPATH"] = str(PYTHONPATH) + (os.pathsep + existing if existing else "")
    return env


def _run(script: str, *args: object) -> subprocess.CompletedProcess:
    proc = subprocess.run(
        [sys.executable, str(ROOT / script)] + [str(arg) for arg in args],
        cwd=str(ROOT),
        env=_env(),
        capture_output=True,
        text=True,
        timeout=120,
    )
    if proc.returncode != 0:
        raise AssertionError(
            "%s exited %d\nstdout:\n%s\nstderr:\n%s"
            % (script, proc.returncode, proc.stdout, proc.stderr))
    return proc


class PythonSyntaxTest(unittest.TestCase):
    def test_all_python_files_compile(self) -> None:
        failures = []
        for path in sorted(ROOT.rglob("*.py")):
            if any(part in SKIP_DIRS for part in path.parts):
                continue
            try:
                compile(path.read_text(encoding="utf-8"), str(path), "exec")
            except SyntaxError as exc:
                failures.append("%s:%s: %s" % (path.relative_to(ROOT), exc.lineno, exc.msg))
        self.assertFalse(failures, "\n".join(failures))


class ExamplesRunnableTest(unittest.TestCase):
    def test_sdk_quickstart_and_reader_examples(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            quick = Path(tmp) / "quick"
            proc = _run("sdk/python/examples/quickstart.py", "--dir", quick)
            self.assertIn("events=", proc.stdout)
            names = [event["event"] for event in load_events(str(quick))]
            self.assertIn("queue.enqueue", names)
            self.assertIn("trace.stop", names)

            demo = Path(tmp) / "demo"
            proc = _run("sdk/python/examples/query_demo.py", "--dir", demo)
            self.assertIn("wrote events=", proc.stdout)
            self.assertIn("avg dur:", proc.stdout)

            proc = _run("sdk/python/examples/read_events.py", "--dir", demo,
                        "--event", "queue.*", "--format", "logfmt")
            self.assertIn("queue.enqueue", proc.stdout)
            self.assertIn("level=", proc.stdout)

            proc = _run("sdk/python/examples/read_events.py", "--dir", demo,
                        "--event", "queue.*", "--agg", "p95", "--agg-field", "dur")
            payload = json.loads(proc.stdout)
            self.assertGreater(payload["samples"], 0)

            proc = _run("sdk/python/examples/read_events.py", "--dir", demo,
                        "--agg", "count", "--group-by", "level", "--top", "2")
            rows = [json.loads(line) for line in proc.stdout.splitlines() if line.strip()]
            self.assertGreaterEqual(len(rows), 1)
            self.assertLessEqual(len(rows), 2)
            self.assertEqual(rows[0]["agg"], "count")
            self.assertEqual(rows[0]["group_by"], "level")

            proc = _run("sdk/python/examples/read_events.py", "--dir", demo,
                        "--agg", "count", "--group-by", "event", "--format", "csv")
            lines = proc.stdout.strip().splitlines()
            self.assertEqual(
                lines[0], "agg,field,group_by,group,value,events,samples,skipped")
            self.assertTrue(lines[1].startswith("count,,event,"))

    def test_fixture_examples(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            fixture = Path(tmp) / "fixture"
            _run("sdk/python/examples/emit_fixture.py", fixture)
            names = [event["event"] for event in load_events(str(fixture))]
            self.assertIn("fixture.root", names)
            self.assertIn("fixture.job.error", names)

            matrix = Path(tmp) / "matrix"
            _run("sdk/python/examples/emit_contract_fixture.py",
                 ROOT / "testdata" / "contract-matrix.json", matrix)
            out = matrix / "contract-python.ndjson"
            self.assertTrue(out.is_file())
            lines = [line for line in out.read_text(encoding="utf-8").splitlines() if line]
            self.assertGreater(len(lines), 0)
            for line in lines:
                self.assertEqual(json.loads(line)["v"], 1)

    def test_agent_and_ecosystem_examples(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            cert = Path(tmp) / "cert"
            proc = _run("sdk/python/examples/certwarden_agent.py", "--dir", cert)
            self.assertIn("events=", proc.stdout)
            names = [event["event"] for event in load_events(str(cert))]
            self.assertIn("cert.renew.start", names)
            self.assertIn("cert.renew.done", names)

            worker = Path(tmp) / "worker"
            proc = _run("example/ecosystem/worker.py", "--dir", worker)
            self.assertIn("worker: wrote NDJSON", proc.stdout)
            names = [event["event"] for event in load_events(str(worker))]
            self.assertIn("job.claim", names)
            self.assertIn("job.done", names)

            platoon = Path(tmp) / "platoon"
            proc = _run("example/adoption/platoon/main.py", "--dir", platoon)
            self.assertIn("platoon: wrote NDJSON", proc.stdout)
            names = [event["event"] for event in load_events(str(platoon))]
            self.assertIn("pipeline.stage.end", names)
            self.assertIn("acceptance.result", names)

    def test_benchmark_example_runs(self) -> None:
        proc = _run("sdk/python/bench/bench_emit.py",
                    "--count", "200", "--persist-count", "100")
        self.assertIn("memory", proc.stdout)
        self.assertIn("persist", proc.stdout)
        self.assertIn("events/s", proc.stdout)

        proc = _run("sdk/python/bench/bench_read.py",
                    "--events", "500", "--runs", "1")
        self.assertIn("scan-all", proc.stdout)
        self.assertIn("query-limit100", proc.stdout)
        self.assertIn("sha256=", proc.stdout)


if __name__ == "__main__":
    unittest.main()
