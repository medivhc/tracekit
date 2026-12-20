"""Runtime field-budget truncation parity with the Go tracer (T-59).

The Go ring caps event names at 48 UTF-8 bytes and the compact kv object body
at 256 bytes, adding optional ``trunc_name`` / ``trunc_kv`` markers. These
tests lock the Python writer's equivalent wire output and ``Stats`` counter.
"""

from __future__ import annotations

import json
import tempfile
import unittest

from tracekit_embed import (
    Config,
    Int,
    Level,
    MAX_EVENT_NAME_BYTES,
    MAX_KV_BYTES,
    Reader,
    Span,
    Stats,
    Str,
    Tracer,
    decode_line,
    encode_event,
    encoded_kv_bytes,
    load_events,
)

CANONICAL_FIELDS = (
    "v",
    "ts",
    "ts_ns",
    "level",
    "trace",
    "span",
    "parent",
    "event",
    "kv",
)


class EncodeTruncationTest(unittest.TestCase):
    def test_limits_match_budget_defaults(self) -> None:
        self.assertEqual((MAX_EVENT_NAME_BYTES, MAX_KV_BYTES), (48, 256))
        self.assertEqual(encoded_kv_bytes((Str("a", "x" * 250),)), 256)

    def test_event_name_ascii_and_utf8_budget(self) -> None:
        span = Span(0xAB, 0xCD)
        exact = "a" * MAX_EVENT_NAME_BYTES
        payload = json.loads(encode_event(span, Level.INFO, exact, []))
        self.assertEqual(payload["event"], exact)
        self.assertEqual(tuple(payload), CANONICAL_FIELDS)

        payload = json.loads(
            encode_event(span, Level.INFO, "a" * (MAX_EVENT_NAME_BYTES + 1), [])
        )
        self.assertEqual(payload["event"], exact)
        self.assertEqual(tuple(payload), CANONICAL_FIELDS + ("trunc_name",))
        self.assertIs(payload["trunc_name"], True)

        # A 3-byte rune after 47 ASCII bytes cannot be split; Python keeps the
        # longest valid UTF-8 prefix within 48 bytes instead of emitting an
        # incomplete rune.
        payload = json.loads(
            encode_event(span, Level.INFO, "a" * 47 + "é", [])
        )
        self.assertEqual(payload["event"], "a" * 47)
        self.assertLessEqual(len(payload["event"].encode("utf-8")), 48)
        self.assertIs(payload["trunc_name"], True)

        exact_utf8 = "é" * 24  # 48 bytes, exactly at budget
        payload = json.loads(encode_event(span, Level.INFO, exact_utf8, []))
        self.assertEqual(payload["event"], exact_utf8)
        self.assertNotIn("trunc_name", payload)

        over_utf8 = "é" * 25  # 50 bytes
        payload = json.loads(encode_event(span, Level.INFO, over_utf8, []))
        self.assertEqual(payload["event"], exact_utf8)
        self.assertEqual(len(payload["event"].encode("utf-8")), 48)
        self.assertIs(payload["trunc_name"], True)

    def test_kv_budget_keeps_exact_limit_without_marker(self) -> None:
        span = Span(0xAB, 0xCD)
        fields = [Str("a", "x" * 250)]
        self.assertEqual(encoded_kv_bytes(fields), MAX_KV_BYTES)
        payload = json.loads(encode_event(span, Level.INFO, "kv.exact", fields))
        self.assertEqual(payload["kv"], {"a": "x" * 250})
        self.assertEqual(tuple(payload), CANONICAL_FIELDS)
        self.assertNotIn("trunc_kv", payload)

    def test_kv_budget_drops_first_overflowing_field_and_later_fields(self) -> None:
        span = Span(0xAB, 0xCD)
        fields = [
            Str("a", "x" * 200),
            Str("b", "y" * 40),
            Str("c", "z"),
            Int("d", 4),
        ]
        self.assertGreater(encoded_kv_bytes(fields), MAX_KV_BYTES)
        payload = json.loads(encode_event(span, Level.WARN, "kv.sequence", fields))
        self.assertEqual(payload["kv"], {"a": "x" * 200, "b": "y" * 40})
        self.assertEqual(tuple(payload), CANONICAL_FIELDS + ("trunc_kv",))
        self.assertIs(payload["trunc_kv"], True)

        first_too_big = [Str("big", "v" * 251), Str("after", "dropped")]
        payload = json.loads(
            encode_event(span, Level.ERROR, "kv.first", first_too_big)
        )
        self.assertEqual(payload["kv"], {})
        self.assertEqual(tuple(payload), CANONICAL_FIELDS + ("trunc_kv",))
        self.assertIs(payload["trunc_kv"], True)

        # Budget is measured in encoded UTF-8 bytes, not characters.
        unicode_fields = [Str("blob", "é" * 130)]
        self.assertGreater(encoded_kv_bytes(unicode_fields), MAX_KV_BYTES)
        payload = json.loads(
            encode_event(span, Level.INFO, "kv.unicode", unicode_fields)
        )
        self.assertEqual(payload["kv"], {})
        self.assertIs(payload["trunc_kv"], True)

    def test_combined_markers_follow_go_order(self) -> None:
        span = Span(0xAB, 0xCD)
        payload = json.loads(
            encode_event(
                span,
                Level.INFO,
                "both." + "b" * 60,
                [Str("big", "v" * 300), Str("after", "dropped")],
            )
        )
        self.assertEqual(len(payload["event"]), MAX_EVENT_NAME_BYTES)
        self.assertEqual(payload["kv"], {})
        self.assertEqual(
            tuple(payload),
            CANONICAL_FIELDS + ("trunc_kv", "trunc_name"),
        )
        self.assertIs(payload["trunc_kv"], True)
        self.assertIs(payload["trunc_name"], True)


class TracerTruncationTest(unittest.TestCase):
    def test_stats_truncated_counts_kv_truncation_like_go(self) -> None:
        self.assertEqual(Stats().truncated, 0)
        tracer = Tracer(Config(capacity=64, service="trunc"))
        try:
            initial = tracer.stats()
            self.assertEqual(initial.truncated, 0)
            self.assertEqual(initial.emitted, 2)  # span.start, trace.start

            long_name = "n" * 60
            tracer.emit(Level.INFO, long_name)
            stats = tracer.stats()
            self.assertEqual(stats.emitted, initial.emitted + 1)
            self.assertEqual(stats.truncated, 0)
            snap = tracer.snapshot()[-1]
            self.assertEqual(tuple(snap), CANONICAL_FIELDS + ("trunc_name",))
            self.assertIs(snap["trunc_name"], True)

            tracer.emit(
                Level.WARN, "kv.overflow",
                Str("big", "v" * 300), Str("after", "dropped"),
            )
            stats = tracer.stats()
            self.assertEqual(stats.emitted, initial.emitted + 2)
            self.assertEqual(stats.truncated, 1)
            snap = tracer.snapshot()[-1]
            self.assertEqual(tuple(snap), CANONICAL_FIELDS + ("trunc_kv",))
            self.assertEqual(snap["kv"], {})
            self.assertIs(snap["trunc_kv"], True)

            tracer.emit(
                Level.ERROR, "both." + "b" * 60,
                Str("big", "v" * 300), Str("after", "dropped"),
            )
            stats = tracer.stats()
            self.assertEqual(stats.emitted, initial.emitted + 3)
            self.assertEqual(stats.truncated, 2)  # one increment for both flags
            snap = tracer.snapshot()[-1]
            self.assertEqual(
                tuple(snap),
                CANONICAL_FIELDS + ("trunc_kv", "trunc_name"),
            )

            # Exact budgets produce no marker and do not increment the counter.
            tracer.emit(
                Level.INFO, "a" * MAX_EVENT_NAME_BYTES,
                Str("a", "x" * 250),
            )
            stats = tracer.stats()
            self.assertEqual(stats.truncated, 2)
            snap = tracer.snapshot()[-1]
            self.assertEqual(tuple(snap), CANONICAL_FIELDS)
            self.assertEqual(snap["kv"], {"a": "x" * 250})
        finally:
            tracer.close()

    def test_disk_roundtrip_keeps_markers_and_drops_overflow(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, capacity=64, service="trunc-disk"))
            tracer.emit(Level.INFO, "disk." + "n" * 60)
            tracer.emit(
                Level.WARN, "disk.kv",
                Str("a", "x" * 200), Str("b", "y" * 40), Str("c", "z"),
            )
            tracer.emit(
                Level.ERROR, "disk.both." + "b" * 60,
                Str("big", "v" * 300), Str("after", "dropped"),
            )
            tracer.close()
            stats = tracer.stats()
            self.assertEqual(stats.emitted, 6)
            self.assertEqual(stats.written, 6)
            self.assertEqual(stats.truncated, 2)

            raw = load_events(tmp)
            disk = [event for event in raw if event["event"].startswith("disk.")]
            self.assertEqual(len(disk), 3)
            self.assertEqual(
                tuple(disk[0]), CANONICAL_FIELDS + ("trunc_name",)
            )
            self.assertEqual(len(disk[0]["event"]), MAX_EVENT_NAME_BYTES)
            self.assertEqual(disk[0]["kv"], {})

            self.assertEqual(tuple(disk[1]), CANONICAL_FIELDS + ("trunc_kv",))
            self.assertEqual(
                disk[1]["kv"], {"a": "x" * 200, "b": "y" * 40}
            )
            self.assertNotIn("c", disk[1]["kv"])

            self.assertEqual(
                tuple(disk[2]),
                CANONICAL_FIELDS + ("trunc_kv", "trunc_name"),
            )
            self.assertEqual(disk[2]["kv"], {})
            self.assertEqual(len(disk[2]["event"]), MAX_EVENT_NAME_BYTES)

            # The reader accepts both markers and folds them into Event.truncated.
            events = list(Reader(tmp).scan(event="disk.*"))
            self.assertEqual(len(events), 3)
            for event in events:
                self.assertTrue(event.truncated)
            self.assertEqual(events[1].kv, {"a": "x" * 200, "b": "y" * 40})
            self.assertTrue(decode_line(json.dumps(disk[2])).truncated)


if __name__ == "__main__":
    unittest.main()
