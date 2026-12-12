"""SDK ergonomics added in P27: aliases, last_error and level validation.

These tests pin the incremental usability work on top of the T18 error
hierarchy: a ``Reader`` that can be iterated or called like a list, a
``tracer.aggregate_groups`` shortcut, ``last_error`` visibility from both the
tracer and ``Stats``, and friendlier diagnostics for typos.
"""

from __future__ import annotations

import tempfile
import unittest

from tracekit_embed import (
    Config,
    ErrInvalidConfig,
    Level,
    Reader,
    Tracer,
    new,
    parse_duration,
    parse_go_duration,
    parse_id,
    parse_time,
)


def _write_events(directory: str) -> None:
    tracer = new("ergonomics", directory)
    tracer.info("queue.enqueue", queue="inbound")
    tracer.warn("queue.drop", queue="outbound")
    tracer.error("queue.drop", queue="outbound")
    tracer.close()


class ReaderAliasTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        _write_events(self._tmp.name)
        self.reader = Reader(self._tmp.name)

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def test_events_alias_matches_query(self) -> None:
        self.assertEqual(
            [event.name for event in self.reader.events(event="queue.*")],
            [event.name for event in self.reader.query(event="queue.*")],
        )

    def test_iterating_reader_streams_the_same_events_as_scan(self) -> None:
        self.assertEqual(
            [event.name for event in self.reader],
            [event.name for event in self.reader.scan()],
        )

    def test_call_still_queries(self) -> None:
        self.assertEqual(
            len(self.reader(event="queue.*")),
            self.reader.count(event="queue.*"),
        )


class TracerErgonomicsTest(unittest.TestCase):
    def test_aggregate_groups_matches_reader(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            _write_events(tmp)
            tracer = Tracer(Config(dir=tmp, capacity=16, service="ergonomics"))
            tracer.info("queue.enqueue", queue="inbound")
            tracer.close()
            expected = Reader(tmp).aggregate_groups(
                mode="count", group_by="level")
            actual = tracer.aggregate_groups(mode="count", group_by="level")
            self.assertEqual(
                [(row.group, row.value, row.events) for row in actual],
                [(row.group, row.value, row.events) for row in expected],
            )
            self.assertTrue(actual)

    def test_last_error_is_none_while_writes_are_healthy(self) -> None:
        tracer = Tracer(Config(capacity=8, service="healthy"))
        tracer.info("healthy.write")
        self.assertIsNone(tracer.last_error)
        self.assertIsNone(tracer.stats().last_error)
        tracer.close()

    def test_min_level_accepts_a_string_alias(self) -> None:
        tracer = Tracer(Config(capacity=8, min_level="warning"))
        self.assertEqual(tracer.config.min_level, Level.WARN)
        tracer.info("info.dropped")
        tracer.warn("warn.kept")
        names = [event["event"] for event in tracer.snapshot()]
        self.assertNotIn("info.dropped", names)
        self.assertIn("warn.kept", names)
        tracer.close()

    def test_min_level_typo_is_rejected_with_the_field_name(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(min_level="loud"))
        message = str(caught.exception)
        self.assertIn("Config.min_level", message)
        self.assertIn("loud", message)
        self.assertIn("trace|debug|info|warn|error|fatal", message)

    def test_emit_rejects_a_misspelled_level(self) -> None:
        tracer = Tracer(Config(capacity=8, service="emit"))
        with self.assertRaises(ValueError) as caught:
            tracer.emit("loud", "misspelled.level")
        message = str(caught.exception)
        self.assertIn("invalid level", message)
        self.assertIn("loud", message)
        tracer.close()


class FriendlyMessageTest(unittest.TestCase):
    def test_parse_id_names_the_expected_format(self) -> None:
        for value in (True, "nope"):
            with self.subTest(value=value):
                with self.assertRaises(ValueError) as caught:
                    parse_id(value)
                self.assertIn("0x-prefixed 64-bit id", str(caught.exception))

    def test_parse_time_names_the_expected_formats(self) -> None:
        with self.assertRaises(ValueError) as caught:
            parse_time("not-a-time")
        message = str(caught.exception)
        self.assertIn("RFC3339", message)
        self.assertIn("10m", message)

    def test_duration_errors_name_the_expected_units(self) -> None:
        calls = (
            (parse_duration, ""),
            (parse_duration, "soon"),
            (parse_go_duration, ""),
            (parse_go_duration, "soon"),
        )
        for func, value in calls:
            with self.subTest(func=func.__name__, value=value):
                with self.assertRaises(ValueError) as caught:
                    func(value)
                self.assertIn("100ms", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
