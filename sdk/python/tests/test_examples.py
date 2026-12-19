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
    def test_docs_sdk_python_quickstart(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "docs"
            proc = _run("docs/sdk/examples/python_quickstart.py", "--dir", out)
            self.assertEqual(proc.stderr, "")
            self.assertIn("events=9 demo_events=4", proc.stdout)
            self.assertIn(
                "p95 events=4 samples=2 skipped=2 value=12000000", proc.stdout)
            self.assertIn("p95,dur,,,12000000,4,2,2", proc.stdout)
            names = [event["event"] for event in load_events(str(out))]
            self.assertEqual(
                sum(1 for name in names if name.startswith("demo.")), 4)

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

    def test_query_ux_examples(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            recipes = Path(tmp) / "recipes"
            proc = _run("sdk/python/examples/query_recipes.py", "--dir", recipes)
            self.assertEqual(proc.stderr, "")
            self.assertEqual(proc.stdout.strip(), "\n".join([
                "dataset events=8 segments=1",
                "http.*: 2",
                "status>=400: 1",
                "warn or above: 3",
                "exactly error: 1",
                "queue.* len>=32: 1",
                "limit 2 http.*: 2",
                "events alias queue.*: 2",
                "trace events: 3 [http.request.end, db.query.end, queue.drop]",
                "stream first http: http.request.end",
            ]))
            names = [event["event"] for event in load_events(str(recipes))]
            self.assertEqual(sum(
                1 for name in names
                if name.startswith(("http.", "db.", "queue.", "cache.", "worker."))), 8)

            report = Path(tmp) / "report"
            proc = _run("sdk/python/examples/aggregate_report.py", "--dir", report)
            self.assertEqual(proc.stderr, "")
            self.assertEqual(proc.stdout.strip(), "\n".join([
                "dataset events=8",
                "count by event:",
                "  demo.db.query: 3 (events=3 samples=3 skipped=0)",
                "  demo.http.request: 3 (events=3 samples=3 skipped=0)",
                "  demo.queue.enqueue: 2 (events=2 samples=2 skipped=0)",
                "sum bytes by event:",
                "  demo.http.request: 600 (events=3 samples=3 skipped=0)",
                "  demo.db.query: 180 (events=3 samples=3 skipped=0)",
                "  demo.queue.enqueue: 30 (events=2 samples=2 skipped=0)",
                "p95 dur by event:",
                "  demo.db.query: 20000000 (events=3 samples=2 skipped=1)",
                "  demo.http.request: 6000000 (events=3 samples=3 skipped=0)",
                "  demo.queue.enqueue: 3000000 (events=2 samples=2 skipped=0)",
                "top 2 by count:",
                "  demo.db.query: 3 (events=3 samples=3 skipped=0)",
                "  demo.http.request: 3 (events=3 samples=3 skipped=0)",
                "csv sum bytes:",
                "agg,field,group_by,group,value,events,samples,skipped",
                "sum,bytes,event,demo.http.request,600,3,3,0",
                "sum,bytes,event,demo.db.query,180,3,3,0",
                "sum,bytes,event,demo.queue.enqueue,30,2,2,0",
            ]))
            names = [event["event"] for event in load_events(str(report))]
            self.assertEqual(sum(1 for name in names if name.startswith("demo.")), 8)

            timeline = Path(tmp) / "timeline"
            proc = _run("sdk/python/examples/trace_timeline.py", "--dir", timeline)
            self.assertEqual(proc.stderr, "")
            self.assertEqual(proc.stdout.strip(), "\n".join([
                "trace timeline: events=11 spans=4",
                "  span.start name=trace-timeline",
                "    span.start name=http.request",
                "    http.request.end status=200 bytes=2048 dur=12ms",
                "      span.start name=db.query",
                "      db.query.end table=items rows=10 dur=8ms",
                "      span.end",
                "      span.start name=cache.lookup",
                "      cache.miss key=items:list",
                "      span.end",
                "    http.response status=200 bytes=2048",
                "    span.end",
            ]))
            names = [event["event"] for event in load_events(str(timeline))]
            self.assertIn("span.start", names)
            self.assertIn("http.request.end", names)
            self.assertIn("cache.miss", names)

    def test_operations_examples(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            preflight = Path(tmp) / "preflight"
            proc = _run("sdk/python/examples/config_preflight.py",
                        "--dir", preflight)
            self.assertEqual(proc.stderr, "")
            lines = proc.stdout.strip().splitlines()
            self.assertEqual(len(lines), 6)
            self.assertEqual(
                lines[0],
                "config: dir=%s level=warn capacity=128 flush=0.050s "
                "service=config-preflight" % preflight)
            self.assertEqual(lines[1],
                             "persisted: events=2 names=preflight.warn,preflight.error")
            self.assertEqual(lines[2], "disabled: enabled=False dir='' files=0")
            self.assertEqual(lines[3], "memory: dir='' persisted=0")
            self.assertEqual(
                lines[4],
                "invalid level: invalid PREFLIGHT_TRACE_LEVEL 'loud' "
                "(want trace|debug|info|warn|error|fatal)")
            self.assertRegex(
                lines[5],
                r"^invalid dir: tracekit_embed: invalid config: Config\.dir "
                r"'.+segment\.ndjson' is not a directory")
            names = [event["event"] for event in load_events(str(preflight))]
            self.assertEqual(names, ["preflight.warn", "preflight.error"])

            workers = Path(tmp) / "workers"
            proc = _run("sdk/python/examples/threaded_workers.py",
                        "--dir", workers)
            self.assertEqual(proc.stderr, "")
            self.assertEqual(proc.stdout.strip().splitlines(), [
                "workers=4 jobs=24",
                "events: start=24 retry=12 done=12 total=48",
                "traces=24",
                "stats: emitted=99 written=99 dropped=0 rejected=1 segments=1",
            ])
            names = [event["event"] for event in load_events(str(workers))]
            self.assertEqual(
                sum(1 for name in names if name.startswith("worker.")), 48)

            slo = Path(tmp) / "slo"
            proc = _run("sdk/python/examples/slo_report.py", "--dir", slo)
            self.assertEqual(proc.stderr, "")
            self.assertEqual(proc.stdout.strip().splitlines(), [
                "requests=12 success=8 client_errors=1 server_errors=3",
                "error_rate=25.0% p95=800ms",
                "routes:",
                "  GET:/health requests=2 p95=3ms",
                "  GET:/items requests=6 p95=700ms",
                "  GET:/missing requests=1 p95=1ms",
                "  POST:/items requests=3 p95=800ms",
                "slowest=POST:/items status=500 dur=800ms",
            ])
            names = [event["event"] for event in load_events(str(slo))]
            self.assertEqual(names.count("slo.request"), 12)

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
            self.assertIn("acme.issue.start", names)
            self.assertIn("acme.issue.done", names)

            bridge = Path(tmp) / "bridge"
            proc = _run("sdk/python/examples/bridge_demo.py", "--dir", bridge)
            self.assertIn("synced=4 inserted=4", proc.stdout)
            self.assertIn("http.*=2", proc.stdout)
            self.assertTrue((bridge / "bridge.db").is_file())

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

        proc = _run("sdk/python/bench/bench_index.py",
                    "--events", "2000", "--segment-events", "500",
                    "--runs", "1")
        self.assertIn("scan-window-off", proc.stdout)
        self.assertIn("scan-window-on", proc.stdout)
        self.assertIn("export-window-off", proc.stdout)
        self.assertIn("export-window-on", proc.stdout)
        self.assertIn("build-index", proc.stdout)
        self.assertIn("load-index", proc.stdout)

    def test_benchmark_smoke_key_paths(self) -> None:
        proc = _run("sdk/python/bench/bench_smoke.py", "--quick")
        self.assertIn("memory", proc.stdout)
        self.assertIn("persist", proc.stdout)
        self.assertIn("scan-all", proc.stdout)
        self.assertIn("stats()", proc.stdout)
        self.assertIn("bench_smoke: ok", proc.stdout)

    def test_benchmark_smoke_json_is_machine_readable(self) -> None:
        proc = _run("sdk/python/bench/bench_smoke.py", "--quick", "--json")
        payload = json.loads(proc.stdout)
        self.assertTrue(payload["ok"])
        # Progress lines must not pollute the JSON document on stdout.
        self.assertNotIn("== emit ==", proc.stdout)
        self.assertIn("== emit ==", proc.stderr)
        # "empty" means zero caller emits, but the tracer still owns its two
        # internal trace.start/span.start events; report the observed length.
        empty = payload["stats"]["cases"]["empty"]
        self.assertEqual(empty["occupancy"], 0)
        self.assertEqual(empty["ring_len"], 2)
        self.assertEqual(payload["stats"]["cases"]["full"]["ring_len"],
                         payload["stats"]["capacity"])


if __name__ == "__main__":
    unittest.main()
