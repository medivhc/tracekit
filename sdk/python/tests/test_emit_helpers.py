"""Emit convenience helpers and actionable error messages.

Covers the Python-side gaps left by p18: explicit-span error helpers, a
deduplicated ``error`` field, and config/emit failures that name the field and
the fix.
"""

from __future__ import annotations

import os
import tempfile
import unittest

from tracekit_embed import (
    Config,
    ErrClosed,
    ErrInvalidConfig,
    Field,
    Int,
    Level,
    Str,
    Tracer,
    load_events,
)


def _tracer(**kwargs) -> Tracer:
    return Tracer(Config(capacity=128, service="helpers", **kwargs))


def _by_event(events, name):
    for event in events:
        if event["event"] == name:
            return event
    raise AssertionError("event %s not found in %s" % (name, [e["event"] for e in events]))


class EmitErrorHelperTest(unittest.TestCase):
    def test_emit_error_span_uses_explicit_span(self) -> None:
        tracer = _tracer()
        worker = tracer.child(tracer.root, "worker")
        tracer.emit_error_span(worker, "tool.error", RuntimeError("exit 1"),
                               Str("tool", "search"))
        event = _by_event(tracer.snapshot(), "tool.error")
        self.assertEqual(event["level"], "error")
        self.assertEqual(event["span"], "0x%x" % worker.id)
        self.assertEqual(event["trace"], "0x%x" % worker.trace_id)
        self.assertEqual(event["kv"]["error"], "exit 1")
        self.assertEqual(event["kv"]["tool"], "search")
        tracer.close()

    def test_emit_error_root_uses_process_root(self) -> None:
        tracer = _tracer()
        with tracer.span("job"):
            tracer.emit_error_root("root.error", ValueError("boom"))
        event = _by_event(tracer.snapshot(), "root.error")
        self.assertEqual(event["span"], "0x%x" % tracer.root.id)
        tracer.close()

    def test_emit_error_uses_current_context_span(self) -> None:
        tracer = _tracer()
        with tracer.span("job") as span:
            tracer.emit_error("job.error", TimeoutError("slow"))
        event = _by_event(tracer.snapshot(), "job.error")
        self.assertEqual(event["span"], "0x%x" % span.id)
        self.assertEqual(event["kv"]["error"], "slow")
        tracer.close()

    def test_emit_error_nil_does_not_add_field(self) -> None:
        tracer = _tracer()
        tracer.emit_error("nil.error", None, Str("kind", "expected"))
        event = _by_event(tracer.snapshot(), "nil.error")
        self.assertEqual(event["level"], "error")
        self.assertNotIn("error", event["kv"])
        tracer.close()

    def test_explicit_error_field_is_not_duplicated(self) -> None:
        tracer = _tracer()
        tracer.emit_error("kept.error", RuntimeError("generated"),
                          Str("error", "caller-supplied"))
        event = _by_event(tracer.snapshot(), "kept.error")
        self.assertEqual(event["kv"]["error"], "caller-supplied")
        tracer.close()

    def test_emit_error_span_clips_long_error(self) -> None:
        tracer = _tracer()
        tracer.emit_error_span(tracer.root, "long.error", RuntimeError("é" * 200))
        event = _by_event(tracer.snapshot(), "long.error")
        self.assertLessEqual(len(event["kv"]["error"].encode("utf-8")), 160)
        tracer.close()


class EmitValidationTest(unittest.TestCase):
    def setUp(self) -> None:
        self.tracer = _tracer()

    def tearDown(self) -> None:
        self.tracer.close()

    def test_empty_event_name_is_rejected(self) -> None:
        with self.assertRaises(ValueError) as ctx:
            self.tracer.info("")
        message = str(ctx.exception)
        self.assertIn("non-empty string", message)
        self.assertIn("module.action", message)

    def test_non_string_event_name_is_rejected(self) -> None:
        with self.assertRaises(ValueError) as ctx:
            self.tracer.info(42)  # type: ignore[arg-type]
        self.assertIn("non-empty string", str(ctx.exception))

    def test_non_field_value_names_the_fix(self) -> None:
        with self.assertRaises(TypeError) as ctx:
            self.tracer.info("bad.field", "not-a-field")
        message = str(ctx.exception)
        self.assertIn("Field values", message)
        self.assertIn("**kwargs", message)

    def test_duplicate_field_key_is_rejected(self) -> None:
        with self.assertRaises(ValueError) as ctx:
            self.tracer.info("duplicate.field", Int("n", 1), n=2)
        message = str(ctx.exception)
        self.assertIn("duplicate field key", message)
        self.assertIn("'n'", message)

    def test_empty_field_key_is_rejected(self) -> None:
        with self.assertRaises(ValueError) as ctx:
            self.tracer.info("bad.key", Field("", "v"))
        self.assertIn("field key", str(ctx.exception))


class ConfigErrorHintTest(unittest.TestCase):
    def test_env_level_error_lists_allowed_values(self) -> None:
        old = os.environ.get("HINT_TRACE_LEVEL")
        os.environ["HINT_TRACE_LEVEL"] = "loud"
        try:
            with self.assertRaises(ErrInvalidConfig) as ctx:
                Config.from_env("HINT")
        finally:
            if old is None:
                os.environ.pop("HINT_TRACE_LEVEL", None)
            else:
                os.environ["HINT_TRACE_LEVEL"] = old
        message = str(ctx.exception)
        self.assertIn("HINT_TRACE_LEVEL", message)
        self.assertIn("trace|debug|info|warn|error|fatal", message)

    def test_capacity_error_mentions_default(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as ctx:
            Tracer(Config(capacity=-1))
        self.assertIn("0 selects the default", str(ctx.exception))

    def test_env_capacity_error_mentions_default(self) -> None:
        old = os.environ.get("HINT_TRACE_CAPACITY")
        os.environ["HINT_TRACE_CAPACITY"] = "-1"
        try:
            with self.assertRaises(ErrInvalidConfig) as ctx:
                Config.from_env("HINT")
        finally:
            if old is None:
                os.environ.pop("HINT_TRACE_CAPACITY", None)
            else:
                os.environ["HINT_TRACE_CAPACITY"] = old
        self.assertIn("0 selects the default", str(ctx.exception))

    def test_dir_pointing_at_file_names_reader_files(self) -> None:
        with tempfile.NamedTemporaryFile(suffix=".ndjson") as fh:
            with self.assertRaises(ErrInvalidConfig) as ctx:
                Tracer(Config(dir=fh.name))
        message = str(ctx.exception)
        self.assertIn("not a directory", message)
        self.assertIn("Reader(files=[...])", message)

    def test_flush_after_close_mentions_order(self) -> None:
        tracer = _tracer()
        tracer.close()
        with self.assertRaises(ErrClosed) as ctx:
            tracer.flush()
        self.assertIn("flush() before close()", str(ctx.exception))


class ErrorHelperPersistenceTest(unittest.TestCase):
    def test_helpers_land_in_ndjson(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="helpers"))
            worker = tracer.child(tracer.root, "worker")
            tracer.emit_error_span(worker, "persist.error", RuntimeError("disk"),
                                   Str("path", "/tmp/x"))
            tracer.close()
            event = _by_event(load_events(tmp), "persist.error")
            self.assertEqual(event["span"], "0x%x" % worker.id)
            self.assertEqual(event["kv"]["error"], "disk")
            self.assertEqual(event["kv"]["path"], "/tmp/x")


if __name__ == "__main__":
    unittest.main()
