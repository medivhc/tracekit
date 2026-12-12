"""End-to-end check for sdk/python/examples/quickstart.py.

The example is the Python half of docs/sdk-quickstart.md. Running it in a
subprocess keeps the test honest about the command a reader copies, and the
Reader assertions prove the documented events and typed durations reach disk.
"""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
import unittest

from tracekit_embed import Reader

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(
    os.path.abspath(__file__)))))
SCRIPT = os.path.join(ROOT, "sdk", "python", "examples", "quickstart.py")
SPEC = os.path.join(ROOT, "testdata", "quickstart-events.json")


def load_spec():
    """Load the quickstart contract shared with the Go test and CLI script."""
    with open(SPEC, encoding="utf-8") as fh:
        return json.load(fh)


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
            by_name = {}
            for event in reader.query():
                by_name.setdefault(event.name, []).append(event)

            spec = load_spec()
            for want in spec["events"]:
                events = by_name.get(want["name"])
                self.assertTrue(events, "event %r missing" % want["name"])
                event = events[0]
                self.assertEqual(
                    event.level.name.lower(), want["level"],
                    "%s level = %s, want %s"
                    % (want["name"], event.level.name.lower(), want["level"]))
                for field in want["fields"]:
                    self.assertIn(
                        field, event.kv,
                        "%s missing field %r: %r"
                        % (want["name"], field, event.kv))
                for field in want["numeric"]:
                    value = event.kv.get(field)
                    self.assertIsInstance(
                        value, int,
                        "%s %s = %r (%s), want integer nanoseconds"
                        % (want["name"], field, value, type(value).__name__))
                    self.assertGreaterEqual(value, 0)

            failure = reader.query(event="ext.call.error")[0]
            self.assertIn("error", failure.kv)
            self.assertTrue(str(failure.kv["error"]))

            service = spec.get("service")
            if service:
                starts = by_name.get("trace.start")
                self.assertTrue(starts, "trace.start missing")
                self.assertEqual(starts[0].kv.get("service"), service)


if __name__ == "__main__":
    unittest.main()
