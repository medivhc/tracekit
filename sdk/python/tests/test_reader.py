"""Unit tests for the tracekit Python read SDK (stdlib unittest only)."""

from __future__ import annotations

import json
import os
import tempfile
import unittest
from datetime import datetime, timedelta, timezone

from tracekit_embed import (
    AGG_CSV_HEADER,
    AggResult,
    Config,
    Dur,
    Int,
    KVFilter,
    Level,
    QueryError,
    QueryFilter,
    Reader,
    Str,
    Tracer,
    agg_results_to_csv,
    aggregate,
    aggregate_groups,
    decode_line,
    match_event_name,
    parse_go_duration,
    parse_id,
    parse_kv_filter,
    parse_time,
    query,
    rfc3339_ns,
    scan,
)


def wire_line(ts_ns, level, event, kv=None, trace=1, span=2, parent=0, **extra):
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
    payload.update(extra)
    return json.dumps(payload, separators=(",", ":"))


def write_segment(directory, name, lines):
    os.makedirs(directory, exist_ok=True)
    with open(os.path.join(directory, name), "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")


class DecodeTest(unittest.TestCase):
    def test_decode_line_and_render(self):
        line = wire_line(
            1_700_000_000_123_456_789, "warn", "queue.drop",
            {"queue": "inbound", "len": 64}, trace=0xAB, span=0xCD,
            parent=0xEF, trunc_kv=True,
        )
        ev = decode_line(line)
        self.assertEqual(ev.version, 1)
        self.assertEqual(ev.ts_ns, 1_700_000_000_123_456_789)
        self.assertEqual(ev.level, Level.WARN)
        self.assertEqual(ev.trace_id, 0xAB)
        self.assertEqual(ev.span_id, 0xCD)
        self.assertEqual(ev.parent_id, 0xEF)
        self.assertEqual(ev.name, "queue.drop")
        self.assertEqual(ev.event, "queue.drop")
        self.assertEqual(ev.kv["queue"], "inbound")
        self.assertTrue(ev.truncated)
        self.assertEqual(ev.trace, "0xab")
        self.assertEqual(ev.parent, "0xef")

        rendered = json.loads(ev.to_json())
        self.assertEqual(rendered["v"], 1)
        self.assertEqual(rendered["event"], "queue.drop")
        self.assertEqual(rendered["trace"], "0xab")
        self.assertTrue(rendered["trunc_kv"])
        self.assertEqual(decode_line(ev.to_json()).name, ev.name)

    def test_decode_line_falls_back_to_ts(self):
        ev = decode_line(
            '{"v":1,"ts":"2026-12-12T01:02:03.000000004Z",'
            '"level":"info","event":"e","kv":{}}'
        )
        self.assertEqual(ev.ts_ns, 1_797_037_323_000_000_004)
        self.assertEqual(ev.trace_id, 0)
        self.assertEqual(ev.parent, "0")

    def test_decode_line_rejects_bad_payloads(self):
        for line in ("", "not json", "[]", '"text"'):
            with self.assertRaises(QueryError):
                decode_line(line)

    def test_ids(self):
        self.assertEqual(parse_id("0"), 0)
        self.assertEqual(parse_id("42"), 42)
        self.assertEqual(parse_id("0xDEADBEEF"), 0xDEADBEEF)
        self.assertEqual(parse_id(7), 7)
        with self.assertRaises(ValueError):
            parse_id("nope")
        with self.assertRaises(ValueError):
            parse_id(-1)

    def test_durations(self):
        self.assertAlmostEqual(parse_go_duration("100ms"), 0.1)
        self.assertAlmostEqual(parse_go_duration("1.5s"), 1.5)
        self.assertAlmostEqual(parse_go_duration("1h30m"), 5400.0)
        self.assertAlmostEqual(parse_go_duration("-2m"), -120.0)
        self.assertAlmostEqual(parse_go_duration(0.25), 0.25)
        with self.assertRaises(ValueError):
            parse_go_duration("5")

    def test_times(self):
        self.assertEqual(parse_time(None), None)
        self.assertEqual(parse_time("0"), 0)
        self.assertEqual(parse_time("1700000000"), 1_700_000_000_000_000_000)
        self.assertEqual(parse_time(1_700_000_000_000_000_000), 1_700_000_000_000_000_000)
        self.assertEqual(
            parse_time("2023-11-14T22:13:20Z"), 1_700_000_000_000_000_000)
        self.assertEqual(
            parse_time(datetime(2023, 11, 14, 22, 13, 20, tzinfo=timezone.utc)),
            1_700_000_000_000_000_000)
        self.assertEqual(parse_time("10m", now=1_700_000_000.0),
                         1_700_000_000_000_000_000 - 600_000_000_000)
        with self.assertRaises(ValueError):
            parse_time("sometime")

    def test_kv_filter_grammar(self):
        self.assertEqual(parse_kv_filter("queue"), KVFilter("queue", op="exists"))
        self.assertEqual(parse_kv_filter("!queue"), KVFilter("queue", op="!exists"))
        self.assertEqual(parse_kv_filter("queue=inbound"), KVFilter("queue", "inbound", ""))
        self.assertEqual(parse_kv_filter("len>=64"), KVFilter("len", "64", ">="))
        self.assertEqual(parse_kv_filter("name!~drop"), KVFilter("name", "drop", "!~"))
        with self.assertRaises(QueryError):
            parse_kv_filter("")
        with self.assertRaises(QueryError):
            parse_kv_filter("~x")
        with self.assertRaises(QueryError):
            parse_kv_filter("name~")

    def test_event_globs_match_go_path_match(self):
        self.assertTrue(match_event_name("queue.*", "queue.enqueue"))
        self.assertTrue(match_event_name("*drop*", "http.queue.drop"))
        self.assertTrue(match_event_name("queue.?op", "queue.pop"))
        self.assertTrue(match_event_name("[a-c]at", "bat"))
        self.assertFalse(match_event_name("a*b", "a/b"))
        self.assertFalse(match_event_name("a?b", "a/b"))
        self.assertFalse(match_event_name("queue", "queue.enqueue"))
        self.assertFalse(match_event_name("[", "a"))


class ReaderTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.dir = self._tmp.name
        write_segment(self.dir, "tracekit-1.ndjson", [
            wire_line(1_000_000_000, "info", "queue.enqueue",
                      {"queue": "inbound", "len": 32}, trace=0x10, span=0x20),
            wire_line(2_000_000_000, "warn", "queue.drop",
                      {"queue": "inbound", "len": 64, "dur": 2_000_000},
                      trace=0x10, span=0x21, parent=0x20),
            wire_line(3_000_000_000, "error", "http.request",
                      {"status": 500, "dur": 5_000_000}, trace=0x11, span=0x30),
        ])
        write_segment(self.dir, "tracekit-2.ndjson", [
            wire_line(4_000_000_000, "info", "queue.enqueue",
                      {"queue": "outbound", "len": 128, "dur": 1_000_000},
                      trace=0x12, span=0x40),
        ])
        self.reader = Reader(self.dir)

    def tearDown(self):
        self._tmp.cleanup()

    def test_files_and_order(self):
        names = [os.path.basename(p) for p in self.reader.files()]
        self.assertEqual(names, ["tracekit-1.ndjson", "tracekit-2.ndjson"])
        events = self.reader.query()
        self.assertEqual([e.name for e in events], [
            "queue.enqueue", "queue.drop", "http.request", "queue.enqueue"])
        self.assertEqual([e.ts_ns for e in events],
                         [1_000_000_000, 2_000_000_000, 3_000_000_000, 4_000_000_000])

    def test_event_and_kv_filters_are_anded(self):
        events = self.reader.query(
            event="queue.*", kv=["queue=inbound", "len>=64"])
        self.assertEqual([e.name for e in events], ["queue.drop"])
        self.assertEqual(events[0].span_id, 0x21)

        events = self.reader.query(kv=["dur>=1ms"])
        self.assertEqual([e.name for e in events],
                         ["queue.drop", "http.request", "queue.enqueue"])

        self.assertEqual(len(self.reader.query(kv="queue")), 3)
        self.assertEqual(len(self.reader.query(kv="!missing")), 4)
        # Missing keys satisfy !=, matching Go KVFilter semantics.
        self.assertEqual(len(self.reader.query(kv="queue!=inbound")), 2)
        self.assertEqual(len(self.reader.query(
            event="queue.*", kv="queue!=inbound")), 1)
        self.assertEqual(len(self.reader.query(kv="event?~enqueue")), 0)
        self.assertEqual(len(self.reader.query(kv="queue~bound")), 3)
        # Missing keys also satisfy !~.
        self.assertEqual(len(self.reader.query(kv="queue!~in")), 2)
        self.assertEqual(len(self.reader.query(
            event="queue.*", kv="queue!~in")), 1)
        self.assertEqual(len(self.reader.query(kv="len<100")), 2)
        # Non-numeric comparisons never match a missing or string-only value.
        self.assertEqual(len(self.reader.query(kv="queue>0")), 0)
        self.assertEqual(len(self.reader.query(kv="len<=32")), 1)

    def test_level_ids_and_time_window(self):
        self.assertEqual(
            [e.name for e in self.reader.query(min_level="warn")],
            ["queue.drop", "http.request"])
        self.assertEqual(
            [e.name for e in self.reader.query(min_level=Level.ERROR)],
            ["http.request"])
        self.assertEqual(
            [e.name for e in self.reader.query(trace=0x10)],
            ["queue.enqueue", "queue.drop"])
        self.assertEqual(
            [e.name for e in self.reader.query(span="0x30")], ["http.request"])
        self.assertEqual(
            [e.name for e in self.reader.query(parent=0x20)], ["queue.drop"])
        self.assertEqual(
            [e.name for e in self.reader.query(
                since=rfc3339_ns(1_000_000_000),
                until=rfc3339_ns(2_000_000_000))],
            ["queue.enqueue", "queue.drop"])

    def test_exact_levels(self):
        self.assertEqual(
            [e.name for e in self.reader.query(levels="warn,error")],
            ["queue.drop", "http.request"])
        self.assertEqual(
            [e.name for e in self.reader.query(levels=[Level.WARN, "error"])],
            ["queue.drop", "http.request"])
        self.assertEqual(
            [e.name for e in self.reader.query(levels="warn", min_level=Level.WARN)],
            ["queue.drop"])
        self.assertEqual(
            [e.name for e in self.reader.query(levels="warn", min_level="error")],
            [])
        with self.assertRaises(QueryError):
            QueryFilter(levels="loud")
        with self.assertRaises(QueryError):
            QueryFilter(levels=["warn", "loud"])

    def test_limit_across_files(self):
        self.assertEqual(
            [e.name for e in self.reader.query(event="queue.*", limit=2)],
            ["queue.enqueue", "queue.drop"])
        self.assertEqual(self.reader.count(event="queue.*"), 3)

    def test_query_filter_object_and_files(self):
        only_second = os.path.join(self.dir, "tracekit-2.ndjson")
        events = query(QueryFilter(files=[only_second], event="queue.*"))
        self.assertEqual([e.span_id for e in events], [0x40])
        self.assertEqual([e.name for e in scan(
            QueryFilter(dir=self.dir, event="http.*"))], ["http.request"])

    def test_empty_and_missing_sources(self):
        empty = tempfile.TemporaryDirectory()
        try:
            self.assertEqual(Reader(empty.name).query(), [])
        finally:
            empty.cleanup()
        with self.assertRaises(FileNotFoundError):
            Reader(files=[os.path.join(self.dir, "missing.ndjson")]).query()

    def test_dir_pointing_at_file_is_rejected(self):
        path = os.path.join(self.dir, "tracekit-1.ndjson")
        with self.assertRaises(QueryError) as ctx:
            Reader(dir=path).query()
        self.assertIn("is a file", str(ctx.exception))
        self.assertIn("files=", str(ctx.exception))
        self.assertEqual(len(Reader(files=[path]).query()), 3)

    def test_skip_bad_and_partial_last_line(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "tracekit-1.ndjson")
            good = wire_line(1, "info", "good", {"n": 1})
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("not json\n")
                fh.write(good + "\n")
                fh.write(wire_line(2, "info", "partial", {})[:-5])  # no newline
            with self.assertRaises(QueryError) as ctx:
                Reader(tmp).query()
            self.assertIn("tracekit-1.ndjson:1", str(ctx.exception))
            events = Reader(tmp).query(skip_bad=True)
            self.assertEqual([e.name for e in events], ["good"])

    def test_roundtrip_writer_and_reader(self):
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="roundtrip"))
            tracer.info("queue.enqueue", Str("queue", "inbound"),
                        Int("len", 64), Dur("dur", 0.002))
            tracer.close()
            events = tracer.query(event="queue.enqueue")
            self.assertEqual(len(events), 1)
            self.assertEqual(events[0].kv["len"], 64)
            self.assertEqual(events[0].kv["dur"], 2_000_000)
            # Reads stay available after close, matching Go Runtime.Query.
            self.assertTrue(tracer.closed)
            self.assertEqual(tracer.count(event="trace.start"), 1)

    def test_aggregates(self):
        result = self.reader.aggregate(mode="avg", field="dur", event="queue.*")
        self.assertIsInstance(result, AggResult)
        self.assertEqual(result.events, 3)
        self.assertEqual(result.samples, 2)
        self.assertEqual(result.skipped, 1)
        self.assertEqual(result.value, 1_500_000)

        total = aggregate(self.dir, mode="sum", field="dur")
        self.assertEqual(total.samples, 3)
        self.assertEqual(total.value, 8_000_000)

        p95 = self.reader.aggregate(mode="p95", field="dur")
        self.assertEqual(p95.value, 5_000_000)
        self.assertEqual(self.reader.aggregate(mode="avg", field="missing").value, 0)
        with self.assertRaises(QueryError):
            self.reader.aggregate(mode="median", field="dur")

    def test_count_and_grouped_aggregates(self):
        counted = self.reader.aggregate(mode="count", event="queue.*")
        self.assertEqual(counted.agg, "count")
        self.assertEqual(counted.field, "")
        self.assertEqual((counted.events, counted.samples, counted.skipped),
                         (3, 3, 0))
        self.assertEqual(counted.value, 3)
        self.assertEqual(counted.to_dict(), {
            "agg": "count", "field": "", "events": 3,
            "samples": 3, "skipped": 0, "value": 3,
        })

        groups = self.reader.aggregate_groups(
            mode="count", group_by="level")
        self.assertEqual(
            [(g.group, g.value) for g in groups],
            [("info", 2), ("error", 1), ("warn", 1)])
        self.assertEqual(groups[0].group_by, "level")
        self.assertIn("group_by", groups[0].to_dict())

        sums = self.reader.aggregate_groups(
            mode="sum", field="dur", group_by="kv:queue")
        self.assertEqual(
            [(g.group, g.value) for g in sums],
            [("(missing)", 5_000_000.0), ("inbound", 2_000_000.0),
             ("outbound", 1_000_000.0)])
        self.assertEqual(
            [g.group for g in self.reader.aggregate_groups(
                mode="sum", field="dur", group_by="kv:missing")],
            ["(missing)"])

        top = self.reader.aggregate_groups(
            mode="count", group_by="event", top=1)
        self.assertEqual([(g.group, g.value) for g in top], [("queue.enqueue", 2)])

        with self.assertRaises(QueryError):
            self.reader.aggregate_groups(mode="count", group_by="service")
        with self.assertRaises(QueryError):
            self.reader.aggregate_groups(mode="count", group_by="")
        with self.assertRaises(QueryError):
            self.reader.aggregate_groups(mode="count", group_by="level", top=-1)

    def test_agg_csv_export(self):
        result = self.reader.aggregate(mode="sum", field="dur", event="http.*")
        rendered = agg_results_to_csv([result])
        lines = rendered.strip().splitlines()
        self.assertEqual(lines[0], ",".join(AGG_CSV_HEADER))
        self.assertEqual(
            lines[1], "sum,dur,,,5000000,1,1,0")
        self.assertEqual(result.to_csv_row()[4], "5000000")

        group = self.reader.aggregate_groups(
            mode="count", group_by="level", top=1)[0]
        self.assertEqual(group.to_csv_row()[:4], ["count", "", "level", "info"])

    def test_filter_validation(self):
        empty = QueryFilter(trace="", min_level="")
        self.assertIsNone(empty.trace_id)
        self.assertIsNone(empty.min_level_value)
        self.assertEqual(len(self.reader.query(trace="", min_level="")), 4)
        with self.assertRaises(QueryError):
            QueryFilter(min_level="loud")
        with self.assertRaises(QueryError):
            QueryFilter(since=2, until=1)
        with self.assertRaises(QueryError):
            QueryFilter(kv=[""])
        with self.assertRaises(QueryError):
            QueryFilter(limit=-1)

    def test_duplicate_sources_are_deduplicated(self):
        path = os.path.join(self.dir, "tracekit-1.ndjson")
        reader = Reader(self.dir, files=[path, path, self.dir])
        self.assertEqual(len(reader.files()), 2)
        self.assertEqual(len(reader.query(event="queue.*")), 3)


if __name__ == "__main__":
    unittest.main()
