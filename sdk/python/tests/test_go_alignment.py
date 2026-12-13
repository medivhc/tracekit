"""Behavioral alignment tests between the Python SDK and Go tracekitx v0.2.

These tests mirror the Go contract tests:
  - sdk/go/tracekitx/stability_test.go
  - sdk/go/tracekitx/robust_test.go

They intentionally assert lifecycle names, span correlation, close/reject
accounting and nil/no-op cases rather than implementation details.
"""

from __future__ import annotations

import os
import pathlib
import tempfile
import unittest

from tracekit_embed import (
    Config,
    ErrClosed,
    Int,
    Level,
    Str,
    Tracer,
    VERSION,
    load_events,
    new,
)


class GoAlignmentTest(unittest.TestCase):
    def test_version_tracks_go_module(self) -> None:
        canonical = (pathlib.Path(__file__).resolve().parents[3] / "sdk" / "VERSION")
        self.assertEqual(VERSION, canonical.read_text(encoding="utf-8").strip())

    def test_lifecycle_order_and_root_span(self) -> None:
        tracer = Tracer(Config(capacity=64, service="align"))
        snap = tracer.snapshot()
        self.assertEqual([e["event"] for e in snap[:2]], ["span.start", "trace.start"])
        root_start, trace_start = snap[0], snap[1]
        self.assertEqual(root_start["kv"]["name"], "align")
        self.assertEqual(root_start["trace"], trace_start["trace"])
        self.assertEqual(root_start["span"], trace_start["span"])
        self.assertEqual(trace_start["kv"].get("sdk"), "python")
        self.assertEqual(trace_start["kv"].get("version"), VERSION)
        self.assertNotEqual(root_start["trace"], "0")
        tracer.info("app.info", Int("n", 1))
        self.assertEqual(tracer.stats().emitted, 3)
        tracer.close()
        self.assertTrue(tracer.stats().closed)
        self.assertFalse(tracer.enabled)

    def test_span_start_end_matches_go_fields(self) -> None:
        tracer = Tracer(Config(capacity=64, service="align"))
        with tracer.span("job") as span:
            tracer.info("job.tick")
            span_id = span.id
        snap = tracer.snapshot()
        start = _by_event(snap, "span.start", span_id)
        end = _by_event(snap, "span.end", span_id)
        self.assertEqual(start["kv"]["name"], "job")
        self.assertIn("dur", end["kv"])
        # Go tracekit.End emits only "dur", not the span name.
        self.assertNotIn("name", end["kv"])
        self.assertEqual(start["trace"], end["trace"])
        self.assertEqual(start["span"], end["span"])
        tracer.close()

    def test_child_and_explicit_end(self) -> None:
        tracer = Tracer(Config(capacity=64, service="align"))
        span = tracer.child(tracer.root, "worker")
        self.assertFalse(span.is_zero())
        # Child(zero/root) inherits the process root trace and parent link.
        self.assertEqual(span.trace_id, tracer.root.trace_id)
        self.assertEqual(span.parent_id, tracer.root.id)
        tracer.end(span)
        snap = tracer.snapshot()
        start = _by_event(snap, "span.start", span.id)
        self.assertEqual(start["trace"], "0x%x" % tracer.root.trace_id)
        self.assertEqual(start["parent"], "0x%x" % tracer.root.id)
        names = [e["event"] for e in snap]
        self.assertIn("span.end", names)
        tracer.close()

    def test_close_rejects_counts_and_flush_errors(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = new("align", tmp)
            tracer.info("before.close")
            before = tracer.stats()
            tracer.close()
            self.assertTrue(tracer.closed)
            self.assertFalse(tracer.enabled)
            self.assertEqual(tracer.dir, tmp)

            for i in range(3):
                tracer.info("late.event", Int("i", i))
            stats = tracer.stats()
            self.assertTrue(stats.closed)
            self.assertEqual(stats.rejected, 3)
            # Late emits do not advance Emitted; only trace.stop did.
            self.assertEqual(stats.emitted, before.emitted + 1)
            with self.assertRaises(ErrClosed):
                tracer.flush()
            # Idempotent close keeps the same counters.
            tracer.close()
            self.assertEqual(tracer.stats().rejected, 3)

    def test_memory_only_readable_after_close(self) -> None:
        tracer = Tracer(Config(capacity=64, service="align"))
        tracer.info("before.close")
        tracer.close()
        self.assertGreater(len(tracer.snapshot()), 0)
        self.assertGreater(tracer.stats().emitted, 0)

    def test_minimal_new_and_level_helpers(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = new("align", tmp)
            tracer.trace("level.trace")
            tracer.debug("level.debug")
            tracer.info("level.info")
            tracer.warn("level.warn")
            tracer.error("level.error")
            tracer.fatal("level.fatal")
            tracer.close()
            levels = {e["event"]: e["level"] for e in load_events(tmp)}
            for name, level in (
                ("level.trace", "trace"),
                ("level.debug", "debug"),
                ("level.info", "info"),
                ("level.warn", "warn"),
                ("level.error", "error"),
                ("level.fatal", "fatal"),
            ):
                self.assertEqual(levels.get(name), level)

    def test_emit_error_nil_and_clip(self) -> None:
        tracer = Tracer(Config(capacity=64, service="align"))
        tracer.emit_error("nil.error", None, Str("kind", "expected"))
        tracer.emit_error("long.error", RuntimeError("é" * 200))
        snap = tracer.snapshot()
        nil = _by_event(snap, "nil.error")
        self.assertNotIn("error", nil["kv"])
        self.assertNotIn("trunc_error", nil["kv"])
        self.assertEqual(nil["level"], "error")
        long = _by_event(snap, "long.error")
        self.assertLessEqual(len(long["kv"]["error"].encode("utf-8")), 160)
        self.assertTrue(long["kv"]["error"].startswith("é"))
        self.assertIs(long["kv"]["trunc_error"], True)
        tracer.close()

    def test_invalid_config_is_rejected(self) -> None:
        for config in (
            Config(capacity=-1),
            Config(segment_bytes=-1),
            Config(flush_interval=-0.1),
        ):
            with self.assertRaises(ValueError):
                Tracer(config)

    def test_invalid_config_error_names_field(self) -> None:
        cases = (
            (Config(capacity=-1), "Config.capacity"),
            (Config(segment_bytes=-1), "Config.segment_bytes"),
            (Config(flush_interval=-0.1), "Config.flush_interval"),
        )
        for config, field in cases:
            with self.assertRaises(ValueError) as ctx:
                Tracer(config)
            message = str(ctx.exception)
            self.assertIn("tracekit_embed: invalid config:", message)
            self.assertIn(field, message)

    def test_env_flush_error_names_variable(self) -> None:
        old = os.environ.get("BADFLUSH_TRACE_FLUSH")
        os.environ["BADFLUSH_TRACE_FLUSH"] = "loud"
        try:
            with self.assertRaises(ValueError) as ctx:
                Config.from_env("BADFLUSH")
        finally:
            if old is None:
                os.environ.pop("BADFLUSH_TRACE_FLUSH", None)
            else:
                os.environ["BADFLUSH_TRACE_FLUSH"] = old
        message = str(ctx.exception)
        self.assertIn("BADFLUSH_TRACE_FLUSH", message)
        self.assertIn("100ms", message)

    def test_dash_dir_is_memory_only(self) -> None:
        tracer = Tracer(Config(dir="-", capacity=8))
        self.assertEqual(tracer.dir, "")
        tracer.info("memory.only")
        tracer.close()
        self.assertGreater(len(tracer.snapshot()), 0)

    def test_env_validation_matches_go(self) -> None:
        cases = (
            ("ALIGN_TRACE_CAPACITY", "-1"),
            ("ALIGN_TRACE_SEGMENT_BYTES", "-1"),
            ("ALIGN_TRACE_FLUSH", "0"),
        )
        for key, value in cases:
            old = os.environ.get(key)
            os.environ[key] = value
            try:
                with self.assertRaises(ValueError, msg=key):
                    Config.from_env("ALIGN")
            finally:
                if old is None:
                    os.environ.pop(key, None)
                else:
                    os.environ[key] = old


def _by_event(events, name, span_id=None):
    for event in events:
        if event["event"] != name:
            continue
        if span_id is None or event["span"] == "0x%x" % span_id:
            return event
    raise AssertionError("event %s not found in %s" % (name, [e["event"] for e in events]))


if __name__ == "__main__":
    unittest.main()
