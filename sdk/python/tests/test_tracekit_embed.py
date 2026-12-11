"""Unit tests for the tracekit Python embed SDK (stdlib unittest only)."""

from __future__ import annotations

import glob
import json
import os
import tempfile
import threading
import unittest
from datetime import timedelta

from tracekit_embed import (
    Bool,
    Config,
    Dur,
    Field,
    Float,
    Int,
    Level,
    Str,
    Tracer,
    Uint,
    encode_event,
    load_events,
    parse_duration,
    parse_level,
    rfc3339_ns,
    wire_id,
)
from tracekit_embed._schema import Span


class SchemaTest(unittest.TestCase):
    def test_levels(self) -> None:
        self.assertEqual(parse_level("WARN"), Level.WARN)
        self.assertEqual(parse_level("warning"), Level.WARN)
        self.assertEqual(parse_level("err"), Level.ERROR)
        self.assertEqual(parse_level(5), Level.FATAL)
        self.assertEqual(parse_level("bogus", default=Level.INFO), Level.INFO)

    def test_wire_id(self) -> None:
        self.assertEqual(wire_id(0), "0")
        self.assertEqual(wire_id(255), "0xff")
        self.assertEqual(wire_id(0xDEADBEEF), "0xdeadbeef")

    def test_rfc3339_ns(self) -> None:
        self.assertEqual(rfc3339_ns(0), "1970-01-01T00:00:00.000000000Z")
        self.assertEqual(rfc3339_ns(1_500_000_123), "1970-01-01T00:00:01.500000123Z")

    def test_duration_fields_are_nanoseconds(self) -> None:
        self.assertEqual(Dur("a", 0.001).value, 1_000_000)
        self.assertEqual(Dur("b", timedelta(milliseconds=2)).value, 2_000_000)

    def test_encode_matches_go_schema(self) -> None:
        span = Span(trace_id=0x10, id=0x20, parent_id=0x30)
        line = encode_event(span, Level.INFO, "queue.enqueue",
                            [Str("queue", "inbound"), Int("len", 42),
                             Bool("ok", True), Float("ratio", 0.5),
                             Uint("seq", 7), Dur("wait", 0.0015)])
        event = json.loads(line)
        self.assertEqual(event["v"], 1)
        self.assertEqual(event["level"], "info")
        self.assertEqual(event["trace"], "0x10")
        self.assertEqual(event["span"], "0x20")
        self.assertEqual(event["parent"], "0x30")
        self.assertEqual(event["event"], "queue.enqueue")
        self.assertEqual(event["kv"]["queue"], "inbound")
        self.assertEqual(event["kv"]["len"], 42)
        self.assertIs(event["kv"]["ok"], True)
        self.assertEqual(event["kv"]["ratio"], 0.5)
        self.assertEqual(event["kv"]["seq"], 7)
        self.assertEqual(event["kv"]["wait"], 1_500_000)
        self.assertIsInstance(event["ts_ns"], int)
        self.assertTrue(event["ts"].endswith("Z"))

    def test_parse_duration(self) -> None:
        self.assertAlmostEqual(parse_duration("100ms"), 0.1)
        self.assertAlmostEqual(parse_duration("1.5s"), 1.5)
        self.assertAlmostEqual(parse_duration("2m"), 120.0)
        self.assertAlmostEqual(parse_duration(0.25), 0.25)


class TracerTest(unittest.TestCase):
    def test_emit_persists_and_loads(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="svc", capacity=128))
            tracer.emit(Level.INFO, "queue.enqueue", Str("queue", "inbound"), Int("len", 42))
            with tracer.span("job") as span:
                self.assertNotEqual(span.trace_id, 0)
                tracer.emit(Level.WARN, "job.retry", cue="overload")
                tracer.emit_span(span, Level.INFO, "job.tick", Uint("n", 3))
            tracer.close()

            events = load_events(tmp)
            names = [e["event"] for e in events]
            self.assertIn("trace.start", names)
            self.assertIn("queue.enqueue", names)
            self.assertIn("span.start", names)
            self.assertIn("span.end", names)
            self.assertIn("trace.stop", names)
            enqueue = _find(events, "queue.enqueue")
            self.assertEqual(enqueue["kv"]["queue"], "inbound")
            self.assertEqual(enqueue["kv"]["len"], 42)
            self.assertNotEqual(enqueue["trace"], "0")
            self.assertNotEqual(enqueue["span"], "0")
            retry = _find(events, "job.retry")
            self.assertEqual(retry["level"], "warn")
            self.assertEqual(retry["kv"]["cue"], "overload")
            end = _find(events, "span.end")
            self.assertIsInstance(end["kv"]["dur"], int)
            self.assertGreaterEqual(end["kv"]["dur"], 0)
            self.assertEqual(len(glob.glob(os.path.join(tmp, "*.ndjson"))), 1)

    def test_span_nesting_and_context(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="svc"))
            with tracer.span("root") as root:
                tracer.emit(Level.INFO, "root.event")
                with tracer.span("child") as child:
                    self.assertEqual(child.trace_id, root.trace_id)
                    self.assertEqual(child.parent_id, root.id)
                    tracer.emit(Level.INFO, "child.event")
            tracer.close()

            events = load_events(tmp)
            root_ev = _find(events, "root.event")
            child_ev = _find(events, "child.event")
            self.assertEqual(root_ev["trace"], child_ev["trace"])
            self.assertEqual(child_ev["parent"], root_ev["span"])
            self.assertNotEqual(child_ev["span"], root_ev["span"])

    def test_memory_only_and_drop_oldest(self) -> None:
        tracer = Tracer(Config(capacity=4, service="svc"))
        for i in range(10):
            tracer.emit(Level.INFO, "e", Int("i", i))
        snap = tracer.snapshot()
        self.assertLessEqual(len(snap), 4)
        values = [e["kv"]["i"] for e in snap]
        self.assertEqual(values, sorted(values))
        self.assertEqual(values[-1], 9)
        self.assertGreater(tracer.stats().dropped, 0)
        tracer.close()

    def test_min_level(self) -> None:
        tracer = Tracer(Config(min_level=Level.WARN, service="svc"))
        tracer.emit(Level.INFO, "filtered")
        tracer.emit(Level.WARN, "kept")
        names = [e["event"] for e in tracer.snapshot()]
        self.assertNotIn("filtered", names)
        self.assertIn("kept", names)
        tracer.close()

    def test_rotation(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, segment_bytes=900, service="svc"))
            for i in range(80):
                tracer.emit(Level.INFO, "rotate.event", Int("i", i),
                            Str("pad", "x" * 80))
            tracer.close()
            files = sorted(glob.glob(os.path.join(tmp, "*.ndjson")))
            self.assertGreater(len(files), 1)
            self.assertEqual(len(load_events(tmp)), tracer.stats().written)

    def test_concurrent_emits(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, capacity=8192, service="svc"))
            errors = []

            def worker(n: int) -> None:
                try:
                    for i in range(200):
                        tracer.emit(Level.INFO, "worker.event",
                                    Int("worker", n), Int("i", i))
                except BaseException as exc:  # pragma: no cover - failure path
                    errors.append(exc)

            threads = [threading.Thread(target=worker, args=(n,)) for n in range(4)]
            for thread in threads:
                thread.start()
            for thread in threads:
                thread.join()
            tracer.close()
            self.assertEqual(errors, [])
            events = [e for e in load_events(tmp) if e["event"] == "worker.event"]
            self.assertEqual(len(events), 800)
            self.assertEqual(tracer.stats().dropped, 0)

    def test_emit_error(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="svc"))
            try:
                raise ValueError("boom")
            except ValueError as exc:
                tracer.emit_error("cert.issue.error", exc, Str("domain", "a.example"))
            tracer.close()
            event = _find(load_events(tmp), "cert.issue.error")
            self.assertEqual(event["level"], "error")
            self.assertEqual(event["kv"]["error"], "boom")
            self.assertEqual(event["kv"]["domain"], "a.example")

    def test_config_from_env(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            env = {
                "PYAPP_TRACE_DIR": tmp,
                "PYAPP_TRACE_LEVEL": "warn",
                "PYAPP_TRACE_CAPACITY": "16",
                "PYAPP_TRACE_SERVICE": "pyapp",
                "PYAPP_TRACE_FLUSH": "50ms",
            }
            old = {k: os.environ.get(k) for k in env}
            os.environ.update(env)
            try:
                cfg = Config.from_env("pyapp")
            finally:
                for key, value in old.items():
                    if value is None:
                        os.environ.pop(key, None)
                    else:
                        os.environ[key] = value
            self.assertEqual(cfg.dir, tmp)
            self.assertEqual(cfg.service, "pyapp")
            self.assertEqual(cfg.capacity, 16)
            self.assertEqual(cfg.min_level, Level.WARN)
            self.assertAlmostEqual(cfg.flush_interval, 0.05)

    def test_config_from_env_rejects_bad_level(self) -> None:
        old = os.environ.get("BADPY_TRACE_LEVEL")
        os.environ["BADPY_TRACE_LEVEL"] = "loud"
        try:
            with self.assertRaises(ValueError):
                Config.from_env("badpy")
        finally:
            if old is None:
                os.environ.pop("BADPY_TRACE_LEVEL", None)
            else:
                os.environ["BADPY_TRACE_LEVEL"] = old

    def test_disabled_is_noop(self) -> None:
        tracer = Tracer(Config(disabled=True, dir="./should-not-exist"))
        self.assertFalse(tracer.enabled)
        tracer.emit(Level.ERROR, "noop")
        self.assertEqual(tracer.snapshot(), [])
        tracer.flush()
        tracer.close()

    def test_field_types_are_enforced(self) -> None:
        tracer = Tracer(Config(service="svc"))
        with self.assertRaises(TypeError):
            tracer.emit(Level.INFO, "bad", "not-a-field")
        tracer.close()


def _find(events, name):
    for event in events:
        if event["event"] == name:
            return event
    raise AssertionError("event %s not found in %s" % (name, [e["event"] for e in events]))


if __name__ == "__main__":
    unittest.main()
