"""Unit tests for the Python segment-index cache and streaming export (T-30).

These mirror the Go ``SegmentIndex``/``Export`` semantics: the index is only an
optimization, exports stream without collecting events, and cached/uncached
queries must return identical results.
"""

from __future__ import annotations

import csv
import gzip
import io
import json
import os
import shutil
import tempfile
import threading
import unittest

from tracekit_embed import (
    EVENT_CSV_HEADER,
    EXPORT_CSV,
    EXPORT_JSON_ARRAY,
    EXPORT_JSONL,
    EventEncoder,
    ExportError,
    ExportStats,
    QueryError,
    QueryFilter,
    Reader,
    SegmentIndex,
    build_segment_index,
    default_segment_index_path,
    decode_line,
    event_csv_value,
    export,
    export_file,
    load_segment_index,
    rfc3339_ns,
)


def wire_line(ts_ns, level, event, kv=None, trace=1, span=2, parent=0):
    payload = {
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv or {},
    }
    return json.dumps(payload, separators=(",", ":"))


def write_lines(path, lines):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")


BASE_TS = 1_700_000_000_123_456_789
SECOND = 1_000_000_000


class IndexCacheTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-index-")
        self.a = os.path.join(self.dir, "a.ndjson")
        self.b = os.path.join(self.dir, "b.ndjson")
        self.empty = os.path.join(self.dir, "empty.ndjson")
        write_lines(self.a, [
            wire_line(BASE_TS, "info", "queue.enqueue",
                      {"queue": "inbound", "len": 32}, trace=0x10, span=0x11),
            wire_line(BASE_TS + SECOND, "warn", "queue.drop",
                      {"queue": "inbound", "len": 64}, trace=0x10, span=0x12),
        ])
        write_lines(self.b, [
            wire_line(BASE_TS + 2 * SECOND, "error", "http.fail",
                      {"status": 500, "dur": 1_500_000}, trace=0x20, span=0x21),
        ])
        write_lines(self.empty, [])

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_build_save_load_round_trip(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        self.assertEqual(idx.version, 1)
        self.assertTrue(idx.generated)
        self.assertEqual(len(idx.segments), 3)
        for path in (self.a, self.b):
            info = idx.segments[os.path.normpath(os.path.abspath(path))]
            self.assertEqual(info.size, os.stat(path).st_size)
            self.assertEqual(info.bytes, info.size)
            self.assertEqual(info.bad_lines, 0)

        info_a = idx.segments[os.path.normpath(os.path.abspath(self.a))]
        self.assertEqual(info_a.lines, 2)
        self.assertEqual(info_a.min_ts, BASE_TS)
        self.assertEqual(info_a.max_ts, BASE_TS + SECOND)
        self.assertEqual(info_a.events, {"queue.enqueue": 1, "queue.drop": 1})
        self.assertEqual(info_a.levels, {"info": 1, "warn": 1})
        self.assertEqual(info_a.schema, 1)

        path = default_segment_index_path(self.dir)
        self.assertTrue(path.endswith(".tracekit-index.json"))
        idx.save(path)
        self.assertTrue(os.path.isfile(path))
        loaded = load_segment_index(path)
        self.assertEqual(loaded.to_dict(), idx.to_dict())

        # The cache is deliberately not a *.ndjson segment.
        self.assertEqual(len(Reader(self.dir).files()), 3)

    def test_load_accepts_go_shaped_json_and_rejects_unknown_versions(self):
        path = os.path.join(self.dir, "index.json")
        with open(path, "w", encoding="utf-8", newline="\n") as fh:
            json.dump({
                "version": 1,
                "generated": "2026-12-12T02:00:00.123456789Z",
                "segments": {
                    os.path.abspath(self.b): {
                        "path": os.path.abspath(self.b),
                        "size": os.stat(self.b).st_size,
                        "mtime_ns": os.stat(self.b).st_mtime_ns,
                        "bytes": os.stat(self.b).st_size,
                        "lines": 1,
                        "min_ts": BASE_TS + 2 * SECOND,
                        "max_ts": BASE_TS + 2 * SECOND,
                        "schema": 1,
                        "events": {"http.fail": 1},
                        "levels": {"error": 1},
                    },
                },
            }, fh)
        loaded = load_segment_index(path)
        self.assertIn(os.path.abspath(self.b), loaded.segments)
        self.assertEqual(loaded.segments[os.path.abspath(self.b)].lines, 1)

        with open(path, "w", encoding="utf-8") as fh:
            json.dump({"version": 99, "segments": {}}, fh)
        with self.assertRaisesRegex(QueryError, "version 99"):
            load_segment_index(path)

        with open(path, "w", encoding="utf-8") as fh:
            fh.write("not json")
        with self.assertRaisesRegex(QueryError, "decode segment index"):
            load_segment_index(path)

    def test_save_refuses_ndjson_and_writes_atomically(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        with self.assertRaisesRegex(QueryError, "must not end in .ndjson"):
            idx.save(os.path.join(self.dir, "cache.ndjson"))
        target = os.path.join(self.dir, "sub", "cache.json")
        idx.save(target)
        self.assertTrue(os.path.isfile(target))
        leftovers = [name for name in os.listdir(os.path.dirname(target))
                     if ".tmp-" in name]
        self.assertEqual(leftovers, [])

    def test_index_skips_only_provably_irrelevant_files(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        files = Reader(self.dir).files()
        http_only = idx.filter_files(QueryFilter(dir=self.dir, event="http.*"), files)
        self.assertEqual(http_only, [self.b])
        queue_only = idx.filter_files(QueryFilter(dir=self.dir, event="queue.*"), files)
        self.assertEqual(len(queue_only), 1)
        self.assertTrue(queue_only[0].endswith("a.ndjson"))
        # An exact event that is absent everywhere skips every segment.
        self.assertEqual(
            idx.filter_files(QueryFilter(dir=self.dir, event="nope"), files), [])

        # Time windows use inclusive min/max bounds.
        future = idx.filter_files(
            QueryFilter(dir=self.dir, since=BASE_TS + 10 * SECOND), files)
        self.assertEqual(future, [])
        past = idx.filter_files(
            QueryFilter(dir=self.dir, until=BASE_TS - SECOND), files)
        self.assertEqual(past, [])

        # Level filters only skip when no cached level can satisfy them.
        warn = idx.filter_files(
            QueryFilter(dir=self.dir, min_level="error"), files)
        self.assertEqual(warn, [self.b])

    def test_indexed_query_matches_plain_query(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        filters = [
            {},
            {"event": "queue.*"},
            {"event": "queue.drop"},
            {"min_level": "warn"},
            {"levels": ["error"]},
            {"since": BASE_TS, "until": BASE_TS + SECOND},
            {"kv": "len>=64"},
        ]
        for kwargs in filters:
            with self.subTest(**kwargs):
                plain = [ev.to_dict() for ev in Reader(self.dir).scan(**kwargs)]
                indexed = [ev.to_dict() for ev in Reader(self.dir).scan(
                    index=idx, **kwargs)]
                self.assertEqual(indexed, plain)

    def test_stale_and_bad_line_entries_fall_back(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        # Append a matching event: size/mtime change, so the index must not
        # skip the segment and the new event must be visible.
        with open(self.a, "a", encoding="utf-8", newline="\n") as fh:
            fh.write(wire_line(BASE_TS + 3 * SECOND, "info", "queue.enqueue",
                               {"queue": "inbound", "len": 128}) + "\n")
        indexed = Reader(self.dir).query(index=idx, event="queue.enqueue")
        self.assertEqual(len(indexed), 2)

        bad = os.path.join(self.dir, "bad.ndjson")
        write_lines(bad, [
            wire_line(BASE_TS, "info", "queue.ok", {"len": 1}),
            "this is not json",
        ])
        bad_idx = build_segment_index(QueryFilter(files=[bad]))
        info = bad_idx.segments[os.path.normpath(os.path.abspath(bad))]
        self.assertEqual(info.bad_lines, 1)
        self.assertEqual(info.lines, 1)
        # Without skip_bad, a corrupt line must still raise even when indexed.
        with self.assertRaises(QueryError):
            Reader(files=[bad]).query(index=bad_idx)
        events = Reader(files=[bad]).query(index=bad_idx, skip_bad=True)
        self.assertEqual([ev.name for ev in events], ["queue.ok"])

    def test_empty_segment_is_skippable(self):
        idx = build_segment_index(QueryFilter(dir=self.dir))
        files = Reader(self.dir).files()
        kept = idx.filter_files(QueryFilter(dir=self.dir), files)
        self.assertNotIn(self.empty, kept)

    def test_reader_index_helpers(self):
        reader = Reader(self.dir)
        # BuildIndex records every selected segment; filters only affect the
        # later query, matching Go BuildSegmentIndex/Files.
        idx = reader.build_index(event="queue.*")
        self.assertEqual(len(idx.segments), 3)
        path = os.path.join(self.dir, "index.json")
        idx.save(path)
        loaded = reader.load_index(path)
        self.assertEqual(loaded.to_dict(), idx.to_dict())


class ExportTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-export-")
        write_lines(os.path.join(self.dir, "a.ndjson"), [
            wire_line(BASE_TS, "info", "queue.enqueue",
                      {"queue": "inbound", "len": 32}, trace=0x10, span=0x11),
            wire_line(BASE_TS + SECOND, "warn", "queue.drop",
                      {"queue": "inbound", "len": 64}, trace=0x10, span=0x12),
        ])
        write_lines(os.path.join(self.dir, "b.ndjson"), [
            wire_line(BASE_TS + 2 * SECOND, "error", "http.fail",
                      {"status": 500, "dur": 1_500_000}, trace=0x20, span=0x21),
        ])

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_jsonl_export_streams_every_event(self):
        out = io.StringIO()
        stats = export(out, QueryFilter(dir=self.dir), format="jsonl")
        lines = out.getvalue().splitlines()
        self.assertEqual(len(lines), 3)
        self.assertEqual([decode_line(line).name for line in lines],
                         ["queue.enqueue", "queue.drop", "http.fail"])
        self.assertEqual((stats.matched, stats.written), (3, 3))
        self.assertEqual(stats.skipped, 0)
        self.assertEqual(stats.errors, 0)
        self.assertEqual(stats.bytes, len(out.getvalue().encode("utf-8")))
        self.assertGreaterEqual(stats.elapsed, 0.0)

    def test_display_export_formats(self):
        expected = {
            "text": (
                "2023-11-14T22:13:20.123Z  INFO   queue.enqueue                   "
                "trace=0x10 span=0x11\n"
                "    len=32 queue=inbound\n"
                "2023-11-14T22:13:21.123Z  WARN   queue.drop                      "
                "trace=0x10 span=0x12\n"
                "    len=64 queue=inbound\n"
                "2023-11-14T22:13:22.123Z  ERROR  http.fail                       "
                "trace=0x20 span=0x21\n"
                "    dur=1500000 status=500\n"
            ),
            "logfmt": (
                "ts=2023-11-14T22:13:20.123456789Z level=info "
                "event=queue.enqueue trace=0x10 span=0x11 len=32 queue=inbound\n"
                "ts=2023-11-14T22:13:21.123456789Z level=warn "
                "event=queue.drop trace=0x10 span=0x12 len=64 queue=inbound\n"
                "ts=2023-11-14T22:13:22.123456789Z level=error "
                "event=http.fail trace=0x20 span=0x21 dur=1500000 status=500\n"
            ),
        }
        for format, want in expected.items():
            with self.subTest(format=format):
                out = io.StringIO()
                stats = export(out, self.dir, format=format)
                self.assertEqual(stats.written, 3)
                self.assertEqual(out.getvalue(), want)

        table = io.StringIO()
        export(table, self.dir, format="table")
        lines = table.getvalue().splitlines()
        self.assertEqual(len(lines), 4)
        self.assertIn("TIME", lines[0])
        self.assertIn("LEVEL", lines[0])
        self.assertIn("queue.enqueue", lines[1])
        self.assertIn("http.fail", lines[3])

        empty_dir = tempfile.mkdtemp(prefix="tracekit-empty-display-")
        try:
            empty = io.StringIO()
            export(empty, empty_dir, format="table")
            self.assertEqual(empty.getvalue().splitlines(), [
                "TIME                      LEVEL  EVENT                           "
                "TRACE               SPAN                PARENT              KV"
            ])
            for format in ("text", "logfmt"):
                empty = io.StringIO()
                export(empty, empty_dir, format=format)
                self.assertEqual(empty.getvalue(), "")
        finally:
            shutil.rmtree(empty_dir, ignore_errors=True)

    def test_json_array_shape_and_round_trip(self):
        out = io.StringIO()
        stats = export(out, self.dir, format="json-array")
        text = out.getvalue()
        self.assertTrue(text.startswith("["))
        self.assertTrue(text.endswith("]\n"))
        payload = json.loads(text)
        self.assertEqual(len(payload), 3)
        self.assertEqual(payload[0], decode_line(
            wire_line(BASE_TS, "info", "queue.enqueue",
                      {"queue": "inbound", "len": 32}, trace=0x10, span=0x11)
        ).to_dict())
        self.assertEqual(stats.written, 3)

        empty_dir = tempfile.mkdtemp(prefix="tracekit-empty-")
        try:
            empty = io.StringIO()
            export(empty, empty_dir, format="json-array")
            self.assertEqual(empty.getvalue(), "[]\n")
        finally:
            shutil.rmtree(empty_dir, ignore_errors=True)

    def test_csv_header_custom_columns_and_quoting(self):
        out = io.StringIO()
        stats = export(out, self.dir, format=EXPORT_CSV,
                       columns=["event", "level", "parent", "kv"])
        rows = list(csv.reader(io.StringIO(out.getvalue())))
        self.assertEqual(rows[0], ["event", "level", "parent", "kv"])
        self.assertEqual(rows[1][0], "queue.enqueue")
        self.assertEqual(rows[1][1], "info")
        self.assertEqual(rows[1][2], "")
        self.assertEqual(json.loads(rows[1][3]), {"queue": "inbound", "len": 32})
        self.assertEqual(stats.written, 3)

        default = io.StringIO()
        export(default, self.dir, format="csv")
        default_rows = list(csv.reader(io.StringIO(default.getvalue())))
        self.assertEqual(default_rows[0], EVENT_CSV_HEADER)
        self.assertEqual(len(default_rows), 4)

    def test_csv_quotes_commas_quotes_and_newlines_like_go(self):
        weird = os.path.join(self.dir, "weird.ndjson")
        write_lines(weird, [
            wire_line(BASE_TS, "info", '队列,"quoted"\nline',
                      {"note": 'a,b"c"\nd'}),
        ])
        out = io.StringIO()
        export(out, files=[weird], format="csv",
               columns=["event", "kv"])
        rows = list(csv.reader(io.StringIO(out.getvalue())))
        self.assertEqual(rows[1][0], '队列,"quoted"\nline')
        self.assertEqual(json.loads(rows[1][1]), {"note": 'a,b"c"\nd'})
        self.assertIn('"', out.getvalue())

    def test_gzip_export_and_binary_streams(self):
        compressed = io.BytesIO()
        stats = export(compressed, self.dir, format="jsonl", gzip=True)
        payload = gzip.decompress(compressed.getvalue()).decode("utf-8")
        self.assertEqual(len(payload.splitlines()), 3)
        self.assertEqual(stats.bytes, len(compressed.getvalue()))

        binary = io.BytesIO()
        export(binary, self.dir, format="jsonl")
        self.assertEqual(len(binary.getvalue().decode("utf-8").splitlines()), 3)

    def test_limit_progress_and_cancellation(self):
        out = io.StringIO()
        seen = []
        stats = export(out, self.dir, limit=1,
                       on_progress=lambda s: seen.append(s.written))
        self.assertEqual(stats.written, 1)
        self.assertEqual(seen, [1])
        self.assertEqual(len(out.getvalue().splitlines()), 1)

        out = io.StringIO()
        with self.assertRaisesRegex(ExportError, "canceled"):
            export(out, self.dir, cancel=lambda: True)
        self.assertEqual(out.getvalue(), "")

        out = io.StringIO()
        calls = {"n": 0}

        def cancel_after_one():
            # One pre-scan check plus the first event's check both return
            # false; the second event observes cancellation.
            calls["n"] += 1
            return calls["n"] > 2

        with self.assertRaisesRegex(ExportError, "canceled"):
            export(out, self.dir, cancel=cancel_after_one)
        self.assertEqual(len(out.getvalue().splitlines()), 1)

        out = io.StringIO()
        event = threading.Event()

        def progress(stats):
            if stats.written == 1:
                event.set()

        with self.assertRaisesRegex(ExportError, "canceled"):
            export(out, self.dir, on_progress=progress, cancel=event)
        self.assertEqual(len(out.getvalue().splitlines()), 1)

    def test_skip_bad_counts_skipped_lines(self):
        bad = os.path.join(self.dir, "bad.ndjson")
        write_lines(bad, [
            wire_line(BASE_TS, "info", "queue.ok", {"len": 1}),
            "not json",
            wire_line(BASE_TS + SECOND, "info", "queue.ok", {"len": 2}),
        ])
        out = io.StringIO()
        stats = export(out, files=[bad], skip_bad=True)
        self.assertEqual((stats.matched, stats.written), (2, 2))
        self.assertEqual(stats.skipped, 1)
        self.assertEqual(len(out.getvalue().splitlines()), 2)

        with self.assertRaises(QueryError):
            export(io.StringIO(), files=[bad])

    def test_validation_errors(self):
        with self.assertRaisesRegex(ExportError, "nil stream"):
            export(None, self.dir)
        with self.assertRaisesRegex(ExportError, "unknown export format"):
            export(io.StringIO(), self.dir, format="xml")
        with self.assertRaisesRegex(ExportError, "unknown CSV column"):
            export(io.StringIO(), self.dir, format="csv", columns=["nope"])
        with self.assertRaisesRegex(ExportError, "duplicate CSV column"):
            export(io.StringIO(), self.dir, format="csv", columns=["event", "event"])
        with self.assertRaisesRegex(ExportError, "empty path"):
            export_file("", self.dir)
        with self.assertRaisesRegex(ExportError, "nil stream"):
            EventEncoder(None)

    def test_encoder_close_is_idempotent_and_rejects_writes(self):
        out = io.StringIO()
        encoder = EventEncoder(out, format=EXPORT_JSON_ARRAY)
        encoder.encode(next(iter(Reader(self.dir).scan())))
        encoder.close()
        encoder.close()
        self.assertEqual(out.getvalue().count("]"), 1)
        with self.assertRaisesRegex(ExportError, "closed"):
            encoder.encode(decode_line(wire_line(BASE_TS, "info", "e")))

    def test_export_file_atomic_overwrite_and_cleanup(self):
        target = os.path.join(self.dir, "sub", "events.jsonl")
        stats = export_file(target, self.dir, event="queue.*")
        self.assertEqual(stats.written, 2)
        with open(target, encoding="utf-8") as fh:
            self.assertEqual(len(fh.read().splitlines()), 2)

        with self.assertRaisesRegex(ExportError, "exists"):
            export_file(target, self.dir)
        stats = export_file(target, self.dir, overwrite=True, format="csv")
        self.assertEqual(stats.written, 3)
        with open(target, encoding="utf-8", newline="") as fh:
            rows = list(csv.reader(fh))
        self.assertEqual(rows[0], EVENT_CSV_HEADER)

        gz_target = os.path.join(self.dir, "events.jsonl.gz")
        export_file(gz_target, self.dir, gzip=True)
        with gzip.open(gz_target, "rt", encoding="utf-8") as fh:
            self.assertEqual(len(fh.read().splitlines()), 3)

        bad = os.path.join(self.dir, "bad.ndjson")
        write_lines(bad, [wire_line(BASE_TS, "info", "ok"), "not json"])
        leftover_target = os.path.join(self.dir, "leftover.jsonl")
        with self.assertRaises(QueryError):
            export_file(leftover_target, files=[bad])
        self.assertFalse(os.path.exists(leftover_target))
        leftovers = [name for name in os.listdir(self.dir) if ".tmp-" in name]
        self.assertEqual(leftovers, [])

    def test_reader_export_helpers_and_index(self):
        reader = Reader(self.dir)
        idx = reader.build_index()
        out = io.StringIO()
        stats = reader.export(out, event="queue.*", index=idx)
        self.assertEqual(stats.written, 2)
        self.assertEqual(len(out.getvalue().splitlines()), 2)

        target = os.path.join(self.dir, "reader.jsonl")
        stats = reader.export_file(target, overwrite=True, index=idx)
        self.assertEqual(stats.written, 3)

    def test_stats_dict_is_json_friendly(self):
        stats = ExportStats(matched=2, written=2, skipped=1, bytes=10,
                            errors=0, elapsed=0.5)
        self.assertEqual(stats.to_dict(), {
            "matched": 2, "written": 2, "skipped": 1, "bytes": 10,
            "errors": 0, "elapsed": 0.5,
        })

    def test_csv_value_matches_canonical_event_fields(self):
        event = decode_line(wire_line(
            BASE_TS, "warn", "queue.drop", {"len": 64}, trace=0x10,
            span=0x11, parent=0))
        self.assertEqual(event_csv_value("parent", event), "")
        self.assertEqual(event_csv_value("trace", event), "0x10")
        self.assertEqual(event_csv_value("ts_ns", event), str(BASE_TS))
        self.assertEqual(event_csv_value("kv", event), '{"len":64}')


if __name__ == "__main__":
    unittest.main()
