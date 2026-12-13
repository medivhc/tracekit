"""Adoption-feedback polish shared with the Go SDK (T-39).

Covers the opt-in ``require_dir`` guard, decode-line source context, and the
``trunc_error`` marker for clipped ``emit_error`` diagnostics.
"""

from __future__ import annotations

import os
import tempfile
import unittest

from tracekit_embed import (
    Config,
    QueryError,
    QueryFilter,
    Reader,
    Str,
    Tracer,
    decode_line,
)


class RequireDirTest(unittest.TestCase):
    def test_missing_dir_is_empty_by_default(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            missing = os.path.join(tmp, "missing")
            self.assertEqual(Reader(missing).query(), [])

    def test_require_dir_fails_fast(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            missing = os.path.join(tmp, "missing")
            with self.assertRaises(QueryError) as caught:
                Reader(missing, require_dir=True).query()
            message = str(caught.exception)
            self.assertIn("no such directory", message)
            self.assertIn(missing, message)
            self.assertIn("require_dir=False", message)
            from tracekit_embed import scan

            with self.assertRaises(QueryError):
                list(scan(QueryFilter(dir=missing, require_dir=True)))

    def test_empty_dir_still_returns_empty_with_require_dir(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            self.assertEqual(Reader(tmp, require_dir=True).query(), [])


class DecodeLineContextTest(unittest.TestCase):
    def test_source_and_line_prefix_decode_errors(self) -> None:
        with self.assertRaises(QueryError) as caught:
            decode_line("{not json", source="tracekit-1.ndjson", line_no=7)
        self.assertIn("tracekit-1.ndjson:7:", str(caught.exception))

    def test_source_without_line_is_still_actionable(self) -> None:
        with self.assertRaises(QueryError) as caught:
            decode_line("[]", source="stream")
        self.assertIn("stream: NDJSON line must be a JSON object",
                      str(caught.exception))

    def test_scan_keeps_path_and_line(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "tracekit-1.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("{not json\n")
            with self.assertRaises(QueryError) as caught:
                list(Reader(tmp).scan())
            self.assertIn("tracekit-1.ndjson:1:", str(caught.exception))


class EmitErrorMarkerTest(unittest.TestCase):
    def _tracer(self) -> Tracer:
        return Tracer(Config(capacity=64, service="trunc"))

    def _event(self, tracer: Tracer, name: str) -> dict:
        for event in tracer.snapshot():
            if event["event"] == name:
                return event
        raise AssertionError("event %s not found" % name)

    def test_long_error_gets_trunc_error_marker(self) -> None:
        tracer = self._tracer()
        tracer.emit_error("long.error", RuntimeError("é" * 200))
        event = self._event(tracer, "long.error")
        self.assertLessEqual(len(event["kv"]["error"].encode("utf-8")), 160)
        self.assertIs(event["kv"]["trunc_error"], True)
        tracer.close()

    def test_short_error_has_no_marker(self) -> None:
        tracer = self._tracer()
        tracer.emit_error("short.error", RuntimeError("boom"))
        event = self._event(tracer, "short.error")
        self.assertNotIn("trunc_error", event["kv"])
        tracer.close()

    def test_caller_marker_is_not_overwritten(self) -> None:
        tracer = self._tracer()
        tracer.emit_error("kept.error", RuntimeError("x" * 200),
                          Str("trunc_error", "caller"))
        event = self._event(tracer, "kept.error")
        self.assertEqual(event["kv"]["trunc_error"], "caller")
        tracer.close()


if __name__ == "__main__":
    unittest.main()
