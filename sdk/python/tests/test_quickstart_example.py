"""End-to-end check for sdk/python/examples/quickstart.py.

The example is the Python half of docs/sdk-quickstart.md. Running it in a
subprocess keeps the test honest about the command a reader copies, and the
Reader assertions prove the documented events and typed durations reach disk.
"""

from __future__ import annotations

import os
import subprocess
import sys
import tempfile
import unittest

from tracekit_embed import Level, Reader

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(
    os.path.abspath(__file__)))))
SCRIPT = os.path.join(ROOT, "sdk", "python", "examples", "quickstart.py")


class QuickstartExampleTest(unittest.TestCase):
    def test_example_writes_queryable_events(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            env = {}
            for key, value in os.environ.items():
                if key.startswith("TRACEKIT_") or key == "PYTHONPATH":
                    continue
                env[key] = value
            env["PYTHONPATH"] = os.path.join(ROOT, "sdk", "python")
            proc = subprocess.run(
                [sys.executable, SCRIPT, "--dir", directory],
                cwd=ROOT, env=env, capture_output=True, text=True)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertIn("events=", proc.stdout)

            reader = Reader(directory)
            names = [event.name for event in reader.query()]
            for want in (
                "queue.enqueue", "queue.dequeue", "queue.drop",
                "pipeline.stage.end", "http.request.end", "ext.call.error",
                "cert.renew", "udp.deliver", "tool.call",
            ):
                self.assertIn(want, names)

            drop = reader.query(event="queue.drop")[0]
            self.assertEqual(drop.level, Level.WARN)
            failure = reader.query(event="ext.call.error")[0]
            self.assertIn("error", failure.kv)
            dur = reader.query(event="pipeline.stage.end")[0].kv["dur"]
            self.assertIsInstance(dur, int)
            self.assertGreaterEqual(dur, 0)


if __name__ == "__main__":
    unittest.main()
