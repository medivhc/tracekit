"""Tests for the Python SQLite history bridge (T-47).

The database schema, schema version and ingest state are shared with the Go
``medivhc/tracekit/bridge`` package, so these cases pin the same semantics:
offset/idempotency, partial lines, bad/oversized lines, truncation reset,
query filters in ``(ts_ns, id)`` order, stats and source metadata.
"""

from __future__ import annotations

import json
import os
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import unittest

from tracekit_embed import BridgeError, QueryError, QueryFilter, Reader, decode_line, rfc3339_ns
from tracekit_embed.bridge import (
    DEFAULT_BATCH_SIZE,
    SCHEMA_VERSION,
    BridgeStats,
    Row,
    SourceInfo,
    Store,
    SyncResult,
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


def write_lines(path, lines, trailing_newline=True):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    payload = "\n".join(lines)
    if lines and trailing_newline:
        payload += "\n"
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(payload)


def append_text(path, text):
    with open(path, "a", encoding="utf-8", newline="\n") as fh:
        fh.write(text)


class BridgeTestBase(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-bridge-")
        self.db_path = os.path.join(self.dir, "trace.db")

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def open_store(self):
        store = Store(self.db_path)
        self.addCleanup(store.close)
        return store

    def count_events(self, store):
        return len(store.query())


class SyncTest(BridgeTestBase):
    def test_sync_idempotent_incremental_and_reopen(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(segment, [
            wire_line(1000, "info", "a.start", {"n": 1}),
            wire_line(2000, "warn", "a.mid", {"n": 2}),
            wire_line(3000, "error", "a.end", {"n": 3}),
        ])
        store = self.open_store()
        first = store.sync(segment)
        self.assertIsInstance(first, SyncResult)
        self.assertEqual(first.source, os.path.abspath(segment))
        self.assertEqual(first.inserted, 3)
        self.assertEqual(first.lines, 3)
        self.assertEqual(first.skipped, 0)
        self.assertEqual(first.duplicates, 0)
        self.assertFalse(first.truncated)
        self.assertEqual(first.offset, os.stat(segment).st_size)
        self.assertEqual(first.bytes, first.offset)
        self.assertEqual(self.count_events(store), 3)

        again = store.sync(segment)
        self.assertEqual(again.inserted, 0)
        self.assertEqual(again.bytes, 0)
        self.assertEqual(again.offset, first.offset)

        append_text(segment, wire_line(4000, "info", "a.extra", {"n": 4}) + "\n")
        third = store.sync(segment)
        self.assertEqual(third.inserted, 1)
        self.assertEqual(third.lines, 1)
        self.assertEqual(self.count_events(store), 4)

        store.close()
        reopened = self.open_store()
        fourth = reopened.sync(segment)
        self.assertEqual(fourth.inserted, 0)
        self.assertEqual(self.count_events(reopened), 4)

    def test_default_batch_size_and_small_batches_commit_atomically(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(segment, [
            wire_line(1000 + i, "info", "batch.item", {"i": i})
            for i in range(7)
        ])
        self.assertEqual(DEFAULT_BATCH_SIZE, 512)
        store = self.open_store()
        result = store.sync(segment, batch_size=2)
        self.assertEqual(result.inserted, 7)
        self.assertEqual(result.duplicates, 0)
        self.assertEqual(self.count_events(store), 7)
        state = store.sources()[0]
        self.assertEqual(state.offset, result.offset)
        self.assertEqual(state.line_no, 7)

    def test_sync_waits_for_complete_line_then_completes(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        first = wire_line(1000, "info", "one", {"n": 1})
        second = wire_line(2000, "info", "two", {"n": 2})
        write_lines(segment, [first, second[:20]], trailing_newline=False)
        store = self.open_store()

        partial = store.sync(segment)
        self.assertEqual(partial.inserted, 1)
        self.assertEqual(partial.lines, 1)
        self.assertEqual(partial.offset, len(first.encode("utf-8")) + 1)
        self.assertEqual(partial.bytes, partial.offset)
        self.assertEqual(self.count_events(store), 1)

        # Repeating while the partial line has not grown is a byte-level no-op
        # for rows; the trailing bytes remain unconsumed.
        repeated = store.sync(segment)
        self.assertEqual(repeated.inserted, 0)
        self.assertEqual(repeated.bytes, 0)
        self.assertEqual(self.count_events(store), 1)

        append_text(segment, second[20:] + "\n")
        completed = store.sync(segment)
        self.assertEqual(completed.inserted, 1)
        self.assertEqual(self.count_events(store), 2)

    def test_sync_skips_blank_bad_and_oversized_lines_once(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        huge = (
            '{"v":1,"event":"huge","kv":{"blob":"'
            + "x" * (8 << 20)
            + '"}}'
        )
        write_lines(segment, [
            wire_line(1000, "info", "good", {"n": 1}),
            "",
            "{not json",
            huge,
            wire_line(2000, "info", "also.good", {"n": 2}),
        ])
        store = self.open_store()
        result = store.sync(segment)
        self.assertEqual(result.inserted, 2)
        self.assertEqual(result.lines, 3)
        self.assertEqual(result.skipped, 2)
        self.assertEqual(result.oversized, 1)
        self.assertEqual(result.offset, os.stat(segment).st_size)
        self.assertEqual([e.name for e in store.query()], ["good", "also.good"])
        state = store.sources()[0]
        self.assertEqual(state.line_no, 5)

        # Bad/blank/oversized lines advanced the persisted offset and are not
        # retried on the next pass.
        again = store.sync(segment)
        self.assertEqual(again.inserted, 0)
        self.assertEqual(again.bytes, 0)
        self.assertEqual(again.skipped, 0)
        self.assertEqual(again.oversized, 0)

    def test_sync_truncation_resets_source_and_replays(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(segment, [
            wire_line(1000, "info", "a", {"n": 1}),
            wire_line(2000, "info", "b", {"n": 2}),
            wire_line(3000, "info", "c", {"n": 3}),
        ])
        store = self.open_store()
        store.sync(segment)
        self.assertEqual(self.count_events(store), 3)

        write_lines(segment, [
            wire_line(4000, "info", "d", {"n": 4}),
            wire_line(5000, "info", "e", {"n": 5}),
        ])
        result = store.sync(segment, seek_end=True)
        self.assertTrue(result.truncated)
        self.assertEqual(result.inserted, 2)
        self.assertEqual([e.name for e in store.query()], ["d", "e"])
        self.assertEqual(store.sources()[0].offset, result.offset)
        self.assertEqual(store.sources()[0].line_no, 2)

    def test_sync_dir_sorted_ignores_non_ndjson_and_seek_end(self):
        os.makedirs(self.dir, exist_ok=True)
        write_lines(os.path.join(self.dir, "tracekit-0001.ndjson"), [
            wire_line(1000, "info", "a", {"n": 1}),
        ])
        write_lines(os.path.join(self.dir, "tracekit-0002.ndjson"), [
            wire_line(2000, "info", "b", {"n": 2}),
        ])
        write_lines(os.path.join(self.dir, "notes.txt"), ["ignored"])

        store = self.open_store()
        results = store.sync_dir(self.dir)
        self.assertEqual(len(results), 2)
        self.assertEqual([os.path.basename(r.source) for r in results],
                         ["tracekit-0001.ndjson", "tracekit-0002.ndjson"])
        self.assertEqual([r.inserted for r in results], [1, 1])
        self.assertEqual(self.count_events(store), 2)

        late = os.path.join(self.dir, "tracekit-0003.ndjson")
        write_lines(late, [wire_line(3000, "info", "c", {"n": 3})])
        skipped = store.sync(late, seek_end=True)
        self.assertEqual(skipped.inserted, 0)
        self.assertEqual(skipped.offset, os.stat(late).st_size)
        self.assertEqual(skipped.source, os.path.abspath(late))
        self.assertEqual(self.count_events(store), 2)

        append_text(late, wire_line(4000, "info", "d", {"n": 4}) + "\n")
        followed = store.sync(late, seek_end=True)
        self.assertEqual(followed.inserted, 1)
        self.assertEqual(self.count_events(store), 3)

    def test_duplicates_count_when_state_is_lost(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(segment, [
            wire_line(1000, "info", "a", {"n": 1}),
            wire_line(2000, "info", "b", {"n": 2}),
        ])
        store = self.open_store()
        store.sync(segment)
        conn = sqlite3.connect(self.db_path)
        try:
            conn.execute("DELETE FROM ingest_state")
            conn.commit()
        finally:
            conn.close()
        replay = store.sync(segment)
        self.assertEqual(replay.inserted, 0)
        self.assertEqual(replay.duplicates, 2)
        self.assertEqual(self.count_events(store), 2)
        self.assertEqual(store.sources()[0].offset, replay.offset)

    def test_missing_source_raises_bridge_error(self):
        store = self.open_store()
        with self.assertRaises(BridgeError) as caught:
            store.sync(os.path.join(self.dir, "missing.ndjson"))
        self.assertIn("bridge: stat", str(caught.exception))


class QueryTest(BridgeTestBase):
    def setUp(self):
        super().setUp()
        self.segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(self.segment, [
            wire_line(1000, "info", "http.request",
                      {"path": "/a", "status": 200}, trace=0x10, span=0x11),
            wire_line(2000, "warn", "http.request",
                      {"path": "/b", "status": 404}, trace=0x10, span=0x12),
            wire_line(3000, "error", "queue.drop",
                      {"len": 7, "queue": "inbound", "dur": "5ms"},
                      trace=0x20, span=0x21, parent=0x11),
            wire_line(4000, "info", "queue.drop",
                      {"len": 9, "queue": "outbound"},
                      trace=0x20, span=0x22),
        ])
        self.store = self.open_store()
        self.store.sync(self.segment)

    def names(self, source=None, **kwargs):
        events = self.store.query(source, **kwargs) if source is not None \
            else self.store.query(**kwargs)
        return [event.name for event in events]

    def test_query_stats_helpers(self):
        from tracekit_embed import ScanStats

        events, stats = self.store.query_with_stats(event="queue.*")
        self.assertEqual([e.name for e in events], ["queue.drop", "queue.drop"])
        self.assertIsInstance(stats, ScanStats)
        self.assertEqual(stats.to_dict(), {
            "files": 0, "index_skipped": 0, "lines": 4,
            "bad_lines": 0, "skipped": 0, "matched": 2,
        })

        # Exact SQL pushdown reduces the candidate rows counted in lines.
        events, exact = self.store.query_with_stats(event="http.request")
        self.assertEqual(len(events), 2)
        self.assertEqual((exact.lines, exact.matched), (2, 2))

        # rows_with_stats and scan_with_stats update lazily as rows are read.
        rows, row_stats = self.store.rows_with_stats(limit=2)
        self.assertEqual((row_stats.lines, row_stats.matched), (0, 0))
        self.assertEqual(next(rows).event.name, "http.request")
        self.assertEqual((row_stats.lines, row_stats.matched), (1, 0))
        rows.close()

        limited_rows, limited_stats = self.store.rows_with_stats(limit=2)
        self.assertEqual(len(list(limited_rows)), 2)
        self.assertEqual((limited_stats.lines, limited_stats.matched), (2, 2))

        iter_events, stream_stats = self.store.scan_with_stats(levels=["warn", "error"])
        self.assertEqual([e.name for e in iter_events],
                         ["http.request", "queue.drop"])
        self.assertEqual((stream_stats.lines, stream_stats.matched), (2, 2))

        # Unmatched and empty results still report scanned candidate rows.
        events, empty_stats = self.store.query_with_stats(event="no.such.*")
        self.assertEqual(events, [])
        self.assertEqual((empty_stats.lines, empty_stats.matched), (4, 0))
        with Store(":memory:") as empty_store:
            events, empty_db_stats = empty_store.query_with_stats()
            self.assertEqual(events, [])
            self.assertEqual(empty_db_stats.to_dict(), ScanStats().to_dict())

    def test_query_stats_counts_corrupt_raw_rows(self):
        conn = sqlite3.connect(self.db_path)
        try:
            conn.execute(
                "UPDATE events SET raw = '{bad' WHERE event = 'http.request' "
                "AND ts_ns = 1000"
            )
            conn.commit()
        finally:
            conn.close()

        with self.assertRaises(QueryError) as caught:
            self.store.query_with_stats(event="http.request")
        self.assertIn(":1", str(caught.exception))

        rows, stats = self.store.rows_with_stats(event="http.request")
        with self.assertRaises(QueryError):
            next(rows)
        self.assertEqual((stats.lines, stats.bad_lines, stats.matched), (1, 1, 0))
        rows.close()

    def test_filters_match_ndjson_semantics(self):
        self.assertEqual(self.names(event="http.*"),
                         ["http.request", "http.request"])
        self.assertEqual(self.names(event="http.request"),
                         ["http.request", "http.request"])
        self.assertEqual(self.names(event="["), [])
        self.assertEqual(self.names(min_level="warn"),
                         ["http.request", "queue.drop"])
        self.assertEqual(self.names(levels=["error"]), ["queue.drop"])
        self.assertEqual(self.names(levels="info,warn"),
                         ["http.request", "http.request", "queue.drop"])
        self.assertEqual(self.names(min_level="warn", levels=["info", "warn"]),
                         ["http.request"])
        self.assertEqual(self.names(event="http.request", levels=["error"]),
                         [])
        self.assertEqual(self.names(kv="len>=8"), ["queue.drop"])
        self.assertEqual(self.names(kv="queue=inbound"), ["queue.drop"])
        self.assertEqual(self.names(kv={"queue": "outbound"}), ["queue.drop"])
        self.assertEqual(self.names(kv="dur>=1ms"), ["queue.drop"])
        self.assertEqual(self.names(trace="0x10"),
                         ["http.request", "http.request"])
        self.assertEqual(self.names(span=0x21), ["queue.drop"])
        self.assertEqual(self.names(parent=0x11), ["queue.drop"])
        self.assertEqual(self.names(since=rfc3339_ns(2500)),
                         ["queue.drop", "queue.drop"])
        self.assertEqual(self.names(until=rfc3339_ns(2000)),
                         ["http.request", "http.request"])
        self.assertEqual(
            self.names(since=rfc3339_ns(2000), until=rfc3339_ns(3000)),
            ["http.request", "queue.drop"])
        self.assertEqual(self.names(limit=2),
                         ["http.request", "http.request"])

    def test_query_filter_object_and_invalid_filters(self):
        qf = QueryFilter(event="http.*", kv="status>=400")
        self.assertEqual(self.names(qf), ["http.request"])
        # Overrides can be applied to an existing QueryFilter.
        self.assertEqual(self.names(qf, min_level="warn", limit=1), ["http.request"])
        with self.assertRaises(QueryError):
            self.store.query(min_level="loud")
        with self.assertRaises(QueryError):
            self.store.query(since=rfc3339_ns(3000), until=rfc3339_ns(1000))
        with self.assertRaises(QueryError):
            self.store.query(limit=-1)

    def test_rows_include_raw_source_location_and_stream_order(self):
        rows = list(self.store.rows())
        self.assertEqual(len(rows), 4)
        self.assertTrue(all(isinstance(row, Row) for row in rows))
        self.assertEqual([row.event.ts_ns for row in rows],
                         [1000, 2000, 3000, 4000])
        self.assertEqual([row.line_no for row in rows], [1, 2, 3, 4])
        self.assertEqual(rows[0].source, os.path.abspath(self.segment))
        self.assertIn('"ts_ns":1000', rows[0].raw)
        self.assertEqual(decode_line(rows[0].raw).name, "http.request")
        payload = rows[0].to_dict()
        self.assertEqual(payload["source"], os.path.abspath(self.segment))
        self.assertEqual(payload["line_no"], 1)
        self.assertEqual(payload["event"]["event"], "http.request")
        self.assertEqual(len(self.store.query()), 4)

    def test_scan_is_streaming_and_respects_early_stop(self):
        iterator = self.store.scan(event="http.*")
        first = next(iterator)
        self.assertEqual(first.name, "http.request")
        iterator.close()
        self.assertEqual(len(list(self.store.scan(event="queue.*"))), 2)

    def test_order_is_timestamp_then_insert_id_not_file_order(self):
        unordered = os.path.join(self.dir, "unordered.ndjson")
        write_lines(unordered, [
            wire_line(5000, "info", "later", {"n": 1}),
            wire_line(1000, "info", "earlier", {"n": 2}),
            wire_line(1000, "info", "same.ts", {"n": 3}),
        ])
        self.store.sync(unordered)
        all_names = [e.name for e in self.store.query()]
        # Existing rows have lower ids than the newly inserted 1000ns rows;
        # ordering is by (ts_ns, id), not by file line order.
        self.assertEqual(all_names[:3],
                         ["http.request", "earlier", "same.ts"])
        self.assertEqual(all_names[-1], "later")

    def test_ndjson_reader_and_bridge_agree_on_filters(self):
        filters = [
            {},
            {"event": "queue.*"},
            {"min_level": "warn"},
            {"levels": ["info", "error"]},
            {"kv": "len>=8"},
            {"kv": "queue!~bound"},
            {"since": rfc3339_ns(1500), "until": rfc3339_ns(3500)},
            {"trace": "0x10"},
            {"parent": 0x11},
        ]
        reader = Reader(self.dir)
        for kwargs in filters:
            with self.subTest(**kwargs):
                plain = [event.to_dict() for event in reader.scan(**kwargs)]
                # The fixture is already in timestamp order, so SQL ordering
                # must produce the same selected events and values.
                via_bridge = [event.to_dict() for event in self.store.scan(**kwargs)]
                self.assertEqual(via_bridge, plain)


class StatsAndSchemaTest(BridgeTestBase):
    def test_stats_and_sources_match_go_fields(self):
        segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(segment, [
            wire_line(1000, "info", "a", {"n": 1}),
            wire_line(2000, "error", "a", {"n": 2}),
            wire_line(3000, "warn", "b", {"n": 3}),
        ])
        store = self.open_store()
        store.sync(segment)
        stats = store.stats()
        self.assertIsInstance(stats, BridgeStats)
        self.assertEqual(stats.path, self.db_path)
        self.assertEqual(stats.events, 3)
        self.assertEqual(stats.sources, 1)
        self.assertEqual(stats.from_ns, 1000)
        self.assertEqual(stats.to_ns, 3000)
        self.assertGreater(stats.bytes, 0)
        self.assertEqual(stats.levels, {"info": 1, "error": 1, "warn": 1})
        self.assertEqual(stats.events_by_name, {"a": 2, "b": 1})
        payload = stats.to_dict()
        self.assertEqual(payload["events_by_name"], {"a": 2, "b": 1})
        self.assertEqual(payload["levels"], {"error": 1, "info": 1, "warn": 1})

        sources = store.sources()
        self.assertEqual(len(sources), 1)
        self.assertIsInstance(sources[0], SourceInfo)
        self.assertEqual(sources[0].source, os.path.abspath(segment))
        self.assertEqual(sources[0].offset, stats.bytes)
        self.assertEqual(sources[0].size, stats.bytes)
        self.assertEqual(sources[0].line_no, 3)
        self.assertGreater(sources[0].updated_ns, 0)
        self.assertEqual(sources[0].to_dict()["line_no"], 3)

    def test_empty_database_stats_and_sources(self):
        store = self.open_store()
        stats = store.stats()
        self.assertEqual(stats.events, 0)
        self.assertEqual(stats.sources, 0)
        self.assertEqual(stats.bytes, 0)
        self.assertEqual(stats.from_ns, 0)
        self.assertEqual(stats.to_ns, 0)
        self.assertEqual(stats.levels, {})
        self.assertEqual(stats.events_by_name, {})
        self.assertEqual(store.sources(), [])
        self.assertEqual(store.query(), [])

    def test_open_creates_parent_dirs_and_shared_schema(self):
        nested = os.path.join(self.dir, "nested", "deeper", "trace.db")
        store = Store(nested)
        store.close()
        self.assertTrue(os.path.isfile(nested))
        conn = sqlite3.connect(nested)
        try:
            version = conn.execute("PRAGMA user_version").fetchone()[0]
            self.assertEqual(version, SCHEMA_VERSION)
            journal = conn.execute("PRAGMA journal_mode").fetchone()[0]
            self.assertEqual(str(journal).lower(), "wal")
            columns = [row[1] for row in conn.execute("PRAGMA table_info(events)")]
            self.assertEqual(columns, [
                "id", "ts_ns", "level", "level_name", "trace", "span",
                "parent", "event", "kv", "raw", "source", "line_offset",
                "line_no", "ingested_ns",
            ])
            state_columns = [
                row[1] for row in conn.execute("PRAGMA table_info(ingest_state)")
            ]
            self.assertEqual(state_columns,
                             ["source", "offset", "size", "line_no", "updated_ns"])
            indexes = sorted(
                row[1] for row in conn.execute("PRAGMA index_list(events)")
                if not str(row[1]).startswith("sqlite_autoindex")
            )
            self.assertEqual(indexes, [
                "events_event_ts", "events_level_ts", "events_span",
                "events_trace", "events_ts",
            ])
        finally:
            conn.close()

    def test_rejects_newer_schema_without_modifying_it(self):
        path = os.path.join(self.dir, "future.db")
        conn = sqlite3.connect(path)
        try:
            conn.execute("PRAGMA user_version=99")
            conn.commit()
        finally:
            conn.close()
        with self.assertRaises(BridgeError) as caught:
            Store(path)
        self.assertIn("schema v99 is newer than supported v1",
                      str(caught.exception))
        conn = sqlite3.connect(path)
        try:
            self.assertEqual(
                conn.execute("PRAGMA user_version").fetchone()[0], 99)
        finally:
            conn.close()

    def test_in_memory_store_and_closed_store_errors(self):
        with Store(":memory:") as store:
            segment = os.path.join(self.dir, "seg.ndjson")
            write_lines(segment, [wire_line(1000, "info", "a", {"n": 1})])
            self.assertEqual(store.sync(segment).inserted, 1)
            self.assertEqual(len(store.query()), 1)
            propagated = Store.open(":memory:")
            self.assertEqual(propagated.path, ":memory:")
            propagated.close()
        self.assertIsNone(store.close())
        with self.assertRaises(BridgeError) as caught:
            store.query()
        self.assertIn("closed", str(caught.exception))
        with self.assertRaises(BridgeError):
            store.stats()
        with self.assertRaises(BridgeError):
            store.sync(segment)
        with self.assertRaises(BridgeError):
            Store("  ")

    def test_error_hierarchy_and_bridge_exports(self):
        self.assertTrue(issubclass(BridgeError, RuntimeError))
        from tracekit_embed import BridgeError as RootBridgeError
        from tracekit_embed.bridge import BridgeError as ModuleBridgeError

        self.assertIs(RootBridgeError, BridgeError)
        self.assertIs(ModuleBridgeError, BridgeError)

    def test_example_script_runs(self):
        root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(
            os.path.abspath(__file__)))))
        script = os.path.join(root, "sdk", "python", "examples", "bridge_demo.py")
        self.assertTrue(os.path.isfile(script), script)
        env = dict(os.environ)
        env["PYTHONPATH"] = os.path.join(root, "sdk", "python")
        proc = subprocess.run(
            [sys.executable, script, "--dir", self.dir],
            cwd=root, env=env, capture_output=True, text=True, timeout=120,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertIn("synced=", proc.stdout)
        self.assertIn("http.*=", proc.stdout)
        self.assertTrue(os.path.isfile(os.path.join(self.dir, "bridge.db")))


if __name__ == "__main__":
    unittest.main()
