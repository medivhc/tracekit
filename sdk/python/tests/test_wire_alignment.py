"""NDJSON top-level field contract shared with the Go tracer (T17).

The wire format is the only contract between the Go core/SDK and the Python
embed SDK. Go writes a fixed key order and fixed JSON types; Python must write
exactly the same object shape and must ignore additive fields when reading.
These assertions are the Python half of ``TestPythonSDKNDJSONFieldAlignment``
in the repository root.
"""

from __future__ import annotations

import json
import re
import unittest

from tracekit_embed import (
    Bool,
    Dur,
    Float,
    Int,
    Level,
    Span,
    Str,
    Uint,
    decode_line,
    encode_event,
    wire_id,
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

RFC3339_NS = re.compile(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{9}Z$")

# A line in the exact shape written by tracekit's Go encoder. The trailing
# future field proves the reader ignores additive schema changes.
GO_LINE = (
    '{"v":1,"ts":"2026-12-12T02:00:00.123456789Z","ts_ns":1797037200123456789,'
    '"level":"error","trace":"0x9f2c01ac","span":"0x1a2b3c","parent":"0",'
    '"event":"http.request.error","kv":{"status":500,"ok":false,'
    '"dur":1500000,"note":"a b"},"future_field":"ignored"}'
)


class EncoderWireContractTest(unittest.TestCase):
    def test_encoder_uses_canonical_field_order_and_types(self) -> None:
        span = Span(trace_id=0x9F2C01AC, id=0x1A2B3C, parent_id=0)
        line = encode_event(
            span,
            Level.WARN,
            "wire.align",
            [
                Str("queue", "inbound"),
                Int("len", 64),
                Uint("bytes", 4096),
                Bool("ok", True),
                Float("ratio", 0.5),
                Dur("dur", 0.0015),
            ],
        )
        payload = json.loads(line)
        self.assertEqual(tuple(payload), CANONICAL_FIELDS)
        self.assertIs(type(payload["v"]), int)
        self.assertEqual(payload["v"], 1)
        self.assertIs(type(payload["ts"]), str)
        self.assertRegex(payload["ts"], RFC3339_NS)
        self.assertIs(type(payload["ts_ns"]), int)
        self.assertIs(type(payload["level"]), str)
        self.assertEqual(payload["level"], "warn")
        self.assertEqual(payload["trace"], "0x9f2c01ac")
        self.assertEqual(payload["span"], "0x1a2b3c")
        self.assertEqual(payload["parent"], "0")
        self.assertIs(type(payload["event"]), str)
        self.assertEqual(payload["event"], "wire.align")
        self.assertIs(type(payload["kv"]), dict)

        kv = payload["kv"]
        self.assertEqual(tuple(kv), ("queue", "len", "bytes", "ok", "ratio", "dur"))
        self.assertEqual(kv["queue"], "inbound")
        self.assertIs(type(kv["len"]), int)
        self.assertEqual(kv["len"], 64)
        self.assertIs(type(kv["bytes"]), int)
        self.assertEqual(kv["bytes"], 4096)
        self.assertIs(type(kv["ok"]), bool)
        self.assertIs(kv["ok"], True)
        self.assertIs(type(kv["ratio"]), float)
        self.assertEqual(kv["ratio"], 0.5)
        self.assertIs(type(kv["dur"]), int)
        self.assertEqual(kv["dur"], 1_500_000)

        decoded = decode_line(line)
        self.assertEqual(tuple(decoded.to_dict()), CANONICAL_FIELDS)
        self.assertEqual(decoded.to_dict(), payload)

    def test_to_dict_keeps_optional_truncation_flag_last(self) -> None:
        truncated = decode_line(
            '{"v":1,"ts":"2026-12-12T02:00:00.123456789Z",'
            '"ts_ns":1797037200123456789,"level":"info","trace":"0x1",'
            '"span":"0x2","parent":"0","event":"wire.truncated","kv":{},'
            '"trunc_kv":true}'
        ).to_dict()
        self.assertEqual(tuple(truncated), CANONICAL_FIELDS + ("trunc_kv",))
        self.assertIs(truncated["trunc_kv"], True)


class DecoderWireContractTest(unittest.TestCase):
    def test_decoder_accepts_go_field_order_and_ignores_extras(self) -> None:
        event = decode_line(GO_LINE)
        self.assertEqual(event.version, 1)
        self.assertEqual(event.ts_ns, 1797037200123456789)
        self.assertEqual(event.ts, "2026-12-12T02:00:00.123456789Z")
        self.assertEqual(event.level, Level.ERROR)
        self.assertEqual(event.trace_id, 0x9F2C01AC)
        self.assertEqual(event.span_id, 0x1A2B3C)
        self.assertEqual(event.parent_id, 0)
        self.assertEqual(event.name, "http.request.error")
        self.assertEqual(
            event.kv, {"status": 500, "ok": False, "dur": 1500000, "note": "a b"}
        )
        self.assertEqual(tuple(event.to_dict()), CANONICAL_FIELDS)
        self.assertNotIn("future_field", event.to_dict())

    def test_go_line_round_trips_through_python_renderer(self) -> None:
        event = decode_line(GO_LINE)
        rendered = json.loads(event.to_json())
        self.assertEqual(tuple(rendered), CANONICAL_FIELDS)
        self.assertEqual(rendered, event.to_dict())
        self.assertEqual(decode_line(event.to_json()).to_dict(), event.to_dict())

    def test_decoder_accepts_every_truncation_marker(self) -> None:
        # Go's ring encoder sets trunc_kv and/or trunc_name; older lines may
        # carry the legacy trunc flag. The Go read API folds them into
        # Event.Truncated, so Python does the same and keeps at least one marker
        # when rendering the decoded value.
        base = ('{"v":1,"ts":"2026-12-12T02:00:00.123456789Z",'
                '"ts_ns":1797037200123456789,"level":"warn","trace":"0x1",'
                '"span":"0x2","parent":"0","event":"wire.trunc","kv":{},%s}')
        for marker in ("trunc_kv", "trunc_name", "trunc"):
            with self.subTest(marker=marker):
                event = decode_line(base % ('"%s":true' % marker))
                self.assertTrue(event.truncated)
                rendered = event.to_dict()
                self.assertTrue(
                    rendered.get("trunc_kv")
                    or rendered.get("trunc_name")
                    or rendered.get("trunc")
                )

    def test_decoder_defaults_missing_optional_fields(self) -> None:
        event = decode_line('{"v":1,"event":"wire.minimal"}')
        self.assertEqual(event.version, 1)
        self.assertEqual(event.ts, "")
        self.assertEqual(event.ts_ns, 0)
        self.assertEqual(event.level, Level.INFO)
        self.assertEqual((event.trace_id, event.span_id, event.parent_id), (0, 0, 0))
        self.assertEqual(event.name, "wire.minimal")
        self.assertEqual(event.kv, {})
        self.assertFalse(event.truncated)
        self.assertEqual(tuple(event.to_dict()), CANONICAL_FIELDS)

    def test_encoder_keeps_empty_kv_and_zero_ids(self) -> None:
        payload = json.loads(encode_event(Span(0, 0, 0), Level.INFO, "wire.empty", []))
        self.assertEqual(tuple(payload), CANONICAL_FIELDS)
        self.assertEqual(payload["kv"], {})
        self.assertEqual((payload["trace"], payload["span"], payload["parent"]),
                         ("0", "0", "0"))

    def test_unicode_and_control_characters_round_trip(self) -> None:
        name = '队列.request."quoted"\n\tend'
        fields = [
            Str("note", 'a\nb\t"c"'),
            Str("unicode", "日本語 ✓"),
            Int("n", 1),
        ]
        line = encode_event(Span(0xAB, 0xCD), Level.WARN, name, fields)
        # json.dumps must escape the control characters; only the final writer
        # adds the physical newline that frames this NDJSON record.
        self.assertNotIn("\n", line)
        self.assertNotIn("\t", line)
        payload = json.loads(line)
        self.assertEqual(payload["event"], name)
        self.assertEqual(payload["kv"], {"note": 'a\nb\t"c"', "unicode": "日本語 ✓", "n": 1})
        event = decode_line(line)
        self.assertEqual(event.name, name)
        self.assertEqual(event.kv, payload["kv"])
        self.assertEqual(json.loads(event.to_json())["event"], name)

    def test_wire_id_renders_zero_and_full_uint64(self) -> None:
        self.assertEqual(wire_id(0), "0")
        self.assertEqual(wire_id(0xAB), "0xab")
        self.assertEqual(wire_id((1 << 64) - 1), "0xffffffffffffffff")


if __name__ == "__main__":
    unittest.main()
