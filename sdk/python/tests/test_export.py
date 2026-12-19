"""Streaming export contract for the Python read SDK (T-30)."""

from __future__ import annotations

import csv
import gzip
import io
import json
import os
import tempfile
import unittest

from tracekit_embed import (
    EVENT_CSV_HEADER,
    Config,
    EventEncoder,
    ExportError,
    ExportStats,
    Reader,
    Str,
    Tracer,
    export,
)


LINES = [
    '{"v":1,"ts":"2026-12-12T00:00:00.500000000Z",'
    '"ts_ns":1797033600500000000,"level":"info","trace":"0x1",'
    '"span":"0x2","parent":"0","event":"http.request",'
    '"kv":{"status":200,"z":"last","a":"first"}}',
    '{"v":1,"ts":"2026-12-12T00:00:01Z",'
    '"ts_ns":1797033601000000000,"level":"warn","trace":"0x3",'
    '"span":"0x4","parent":"0x2","event":"queue.drop",'
    '"kv":{"len":8,"reason":"overflow"}}',
]


def write_segment(directory: str, lines=LINES, suffix: str = "000") -> str:
    path = os.path.join(directory, "tracekit-%s.ndjson" % suffix)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")
    return path


class ExportFormatsTest(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        write_segment(self.dir)
        self.reader = Reader(self.dir)

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def test_jsonl_is_compact_and_streamed(self) -> None:
        target = os.path.join(self.dir, "out.jsonl")
        stats = self.reader.export(target)
        self.assertIsInstance(stats, ExportStats)
        self.assertEqual((stats.matched, stats.written, stats.skipped), (2, 2, 0))
        self.assertEqual(stats.bytes, os.path.getsize(target))
        self.assertGreaterEqual(stats.elapsed, 0.0)
        with open(target, "r", encoding="utf-8") as fh:
            lines = fh.read().splitlines()
        self.assertEqual([json.loads(line)["event"] for line in lines],
                         ["http.request", "queue.drop"])
        # Go's Event.MarshalJSON omits an empty kv map and renders the
        # canonical 9-digit timestamp with trailing zeros trimmed.
        self.assertEqual(lines[0], (
            '{"v":1,"ts":"2026-12-12T00:00:00.5Z",'
            '"ts_ns":1797033600500000000,"level":"info","trace":"0x1",'
            '"span":"0x2","parent":"0","event":"http.request",'
            '"kv":{"a":"first","status":200,"z":"last"}}'))
        self.assertEqual(lines[1], (
            '{"v":1,"ts":"2026-12-12T00:00:01Z",'
            '"ts_ns":1797033601000000000,"level":"warn","trace":"0x3",'
            '"span":"0x4","parent":"0x2","event":"queue.drop",'
            '"kv":{"len":8,"reason":"overflow"}}'))

    def test_display_formats_match_cli_rendering(self) -> None:
        text = io.StringIO()
        stats = self.reader.export(text, format="text")
        self.assertEqual(stats.written, 2)
        self.assertEqual(text.getvalue(), (
            "2026-12-12T00:00:00.500Z  INFO   http.request                    "
            "trace=0x1 span=0x2\n"
            "    a=first status=200 z=last\n"
            "2026-12-12T00:00:01.000Z  WARN   queue.drop                      "
            "trace=0x3 span=0x4 parent=0x2\n"
            "    len=8 reason=overflow\n"
        ))

        table = io.StringIO()
        self.reader.export(table, format="table")
        self.assertEqual(table.getvalue(), (
            "TIME                      LEVEL  EVENT                           "
            "TRACE               SPAN                PARENT              KV\n"
            "2026-12-12T00:00:00.500Z  INFO   http.request                    "
            "0x1                 0x2                                     "
            "a=first status=200 z=last\n"
            "2026-12-12T00:00:01.000Z  WARN   queue.drop                      "
            "0x3                 0x4                 0x2                 "
            "len=8 reason=overflow\n"
        ))

        logfmt = io.StringIO()
        self.reader.export(logfmt, format="logfmt")
        self.assertEqual(logfmt.getvalue(), (
            "ts=2026-12-12T00:00:00.5Z level=info event=http.request "
            "trace=0x1 span=0x2 a=first status=200 z=last\n"
            "ts=2026-12-12T00:00:01Z level=warn event=queue.drop "
            "trace=0x3 span=0x4 parent=0x2 len=8 reason=overflow\n"
        ))

        with self.assertRaisesRegex(
                Exception, 'text.*table.*logfmt') as caught:
            self.reader.export(io.StringIO(), format="yaml")
        self.assertIn("unknown export format", str(caught.exception))

    def test_display_values_quote_and_format_like_go(self) -> None:
        from tracekit_embed import Event, Level
        from tracekit_embed._display import format_kv_value

        self.assertEqual(format_kv_value(1e6), "1e+06")
        self.assertEqual(format_kv_value(123456.0), "123456")
        self.assertEqual(format_kv_value(0.00001), "1e-05")
        self.assertEqual(format_kv_value(True), "true")
        self.assertEqual(format_kv_value("a b"), '"a b"')
        self.assertEqual(format_kv_value("bell\x07"), "bell\x07")
        self.assertEqual(format_kv_value("bell \x07"), '"bell \\a"')
        self.assertEqual(
            format_kv_value({"b": 1.0, "a": "<&>"}),
            '{"a":"\\u003c\\u0026\\u003e","b":1}')

        event = Event(
            version=1, ts="2026-12-12T00:00:00.5Z",
            ts_ns=1797033600500000000, level=Level.WARN,
            trace_id=0xab, span_id=0xcd, parent_id=0xef,
            name="odd name", truncated=True,
            kv={"a b": "x=y", "len": 8},
        )
        out = io.StringIO()
        encoder = EventEncoder(out, format="logfmt")
        encoder.encode(event)
        encoder.close()
        self.assertEqual(
            out.getvalue(),
            'ts=2026-12-12T00:00:00.5Z level=warn event="odd name" '
            'trace=0xab span=0xcd parent=0xef truncated=true '
            '"a b"="x=y" len=8\n')

        out = io.StringIO()
        encoder = EventEncoder(out, format="text")
        encoder.encode(event)
        encoder.close()
        self.assertEqual(
            out.getvalue(),
            ("2026-12-12T00:00:00.500Z  WARN   %-30s  trace=0xab span=0xcd "
             "parent=0xef truncated=true\n"
             '    a b="x=y" len=8\n') % "odd name")

    def test_table_encoder_writes_header_for_empty_result(self) -> None:
        out = io.StringIO()
        encoder = EventEncoder(out, format="table")
        encoder.close()
        self.assertEqual(out.getvalue().count("TIME"), 1)
        self.assertTrue(out.getvalue().endswith("KV\n"))

    def test_number_tokens_are_preserved(self) -> None:
        raw = (
            '{"v":1,"ts":"2026-12-12T00:00:02Z",'
            '"ts_ns":1797033602000000000,"level":"info","trace":"0x5",'
            '"span":"0x6","parent":"0","event":"raw.numbers",'
            '"kv":{"a":1e6,"b":1000000.0,"c":1e-7,"d":1e21,"e":0.000001}}\n'
        )
        with open(os.path.join(self.dir, "tracekit-001.ndjson"), "w",
                  encoding="utf-8") as fh:
            fh.write(raw)
        target = os.path.join(self.dir, "numbers.jsonl")
        self.reader.export(target, event="raw.numbers", overwrite=True)
        with open(target, "r", encoding="utf-8") as fh:
            line = fh.read().strip()
        # Go decodes kv as json.Number, so export must keep the original
        # spelling instead of normalizing through Python's float repr.
        for token in ('"a":1e6', '"b":1000000.0', '"c":1e-7',
                      '"d":1e21', '"e":0.000001'):
            self.assertIn(token, line)
        event = next(self.reader.scan(event="raw.numbers"))
        self.assertIsInstance(event.kv["a"], float)
        self.assertEqual(event.kv["a"], 1_000_000.0)
        self.assertEqual(event.kv["e"], 0.000001)

    def test_json_array_has_one_document(self) -> None:
        target = os.path.join(self.dir, "out.json")
        stats = self.reader.export(target, format="json-array")
        self.assertEqual(stats.written, 2)
        with open(target, "r", encoding="utf-8") as fh:
            events = json.loads(fh.read())
        self.assertEqual(len(events), 2)
        self.assertEqual(events[0]["event"], "http.request")
        with open(target, "rb") as fh:
            self.assertTrue(fh.read().endswith(b"]\n"))

    def test_csv_columns_and_go_quoting(self) -> None:
        target = os.path.join(self.dir, "out.csv")
        stats = self.reader.export(target, format="csv")
        self.assertEqual(stats.written, 2)
        with open(target, "r", encoding="utf-8", newline="") as fh:
            rows = list(csv.reader(fh))
        self.assertEqual(rows[0], EVENT_CSV_HEADER)
        self.assertEqual(rows[1][:7], [
            "2026-12-12T00:00:00.5Z", "1797033600500000000", "info",
            "http.request", "0x1", "0x2", "",
        ])
        self.assertEqual(json.loads(rows[1][7]),
                         {"a": "first", "status": 200, "z": "last"})
        self.assertEqual(rows[2][6], "0x2")

    def test_custom_columns_and_limit(self) -> None:
        target = os.path.join(self.dir, "out.csv")
        stats = self.reader.export(
            target, format="csv", columns=["event", "kv"],
            limit=1, overwrite=True)
        self.assertEqual((stats.matched, stats.written), (1, 1))
        with open(target, "r", encoding="utf-8") as fh:
            rows = fh.read().splitlines()
        self.assertEqual(rows, [
            "event,kv",
            'http.request,"{""a"":""first"",""status"":200,""z"":""last""}"',
        ])

    def test_gzip_round_trip_and_atomic_overwrite(self) -> None:
        target = os.path.join(self.dir, "out.jsonl.gz")
        stats = self.reader.export(target, gzip=True, overwrite=True)
        self.assertEqual(stats.written, 2)
        self.assertEqual(stats.bytes, os.path.getsize(target))
        with gzip.open(target, "rb") as fh:
            self.assertEqual(len(fh.read().splitlines()), 2)
        with self.assertRaises(FileExistsError):
            self.reader.export(target)
        self.reader.export(target, gzip=True, overwrite=True)

    def test_failed_export_removes_temporary_file(self) -> None:
        target = os.path.join(self.dir, "bad.out")
        with self.assertRaises(Exception):
            self.reader.export(target, format="yaml")
        self.assertFalse(os.path.exists(target))
        leftovers = [name for name in os.listdir(self.dir)
                     if name.startswith(".bad.out.tmp-")]
        self.assertEqual(leftovers, [])

    def test_text_and_binary_streams(self) -> None:
        text = io.StringIO()
        self.reader.export(text, format="json-array")
        self.assertEqual(len(json.loads(text.getvalue())), 2)
        binary = io.BytesIO()
        self.reader.export(binary, format="jsonl")
        self.assertEqual(len(binary.getvalue().splitlines()), 2)

    def test_reader_export_honors_cancel(self) -> None:
        """The legacy Reader.export path must stop mid-stream on cancel."""
        calls = {"n": 0}

        def cancel() -> bool:
            calls["n"] += 1
            return calls["n"] > 2

        target = os.path.join(self.dir, "canceled.jsonl")
        with self.assertRaisesRegex(ExportError, "canceled"):
            self.reader.export(target, cancel=cancel)
        self.assertFalse(os.path.exists(target))
        leftovers = [name for name in os.listdir(self.dir)
                     if name.startswith(".canceled.jsonl.tmp-")]
        self.assertEqual(leftovers, [])


class ExportFilterTest(unittest.TestCase):
    def test_filter_progress_and_skip_bad(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_segment(tmp)
            with open(os.path.join(tmp, "tracekit-001.ndjson"), "w",
                      encoding="utf-8") as fh:
                fh.write("not json\n")
            seen = []
            stats = Reader(tmp).export(
                os.path.join(tmp, "out.jsonl"), event="queue.*",
                skip_bad=True, progress=lambda current: seen.append(current.written))
            self.assertEqual((stats.matched, stats.written, stats.skipped),
                             (1, 1, 1))
            self.assertEqual(seen, [1])
            self.assertEqual(stats.errors, 0)

    def test_module_export_and_tracer_shortcut(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="export-test", capacity=8))
            tracer.info("job.done", Str("queue", "inbound"))
            tracer.close()
            first = os.path.join(tmp, "first.jsonl")
            second = os.path.join(tmp, "second.jsonl")
            export(tmp, first, event="job.*")
            tracer.export(second, event="job.*")
            with open(first, "rb") as left, open(second, "rb") as right:
                self.assertEqual(left.read(), right.read())

    def test_bad_filter_does_not_create_target(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaises(Exception):
                Reader(tmp).export(os.path.join(tmp, "out"), format="yaml")
            self.assertFalse(os.path.exists(os.path.join(tmp, "out")))


if __name__ == "__main__":
    unittest.main()
