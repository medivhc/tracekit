"""Per-scan counters for the Python read SDK (T-47).

``ScanStats`` is exported publicly but was previously only reachable inside
export bookkeeping. These tests pin the public ``query_with_stats`` /
``scan_with_stats`` entry points, their Reader/Tracer helpers, and the exact
counter semantics shared with Go ``tracekit.ScanStats``.
"""

from __future__ import annotations

import json
import os
import shutil
import tempfile
import unittest

from tracekit_embed import (
    Config,
    QueryError,
    Reader,
    ScanStats,
    Tracer,
    build_segment_index,
    query,
    query_with_stats,
    rfc3339_ns,
    scan,
    scan_with_stats,
)


def wire_line(ts_ns, level, event, kv=None, trace=1, span=2, parent=0):
    return json.dumps({
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv or {},
    }, separators=(",", ":"))


TS = 1_700_000_000_123_456_789


def write_lines(path, lines):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")


class ScanStatsTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-scanstats-")
        self.a = os.path.join(self.dir, "a.ndjson")
        self.b = os.path.join(self.dir, "b.ndjson")
        write_lines(self.a, [
            wire_line(TS, "info", "queue.enqueue", {"len": 1}),
            "",
            wire_line(TS + 1, "warn", "queue.drop", {"len": 2}),
        ])
        write_lines(self.b, [
            wire_line(TS + 2, "error", "http.fail", {"status": 500}),
        ])

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_query_with_stats_matches_query_and_counts_each_pass(self):
        reader = Reader(self.dir)
        events, stats = reader.query_with_stats(event="queue.*")
        self.assertEqual([ev.name for ev in events],
                         ["queue.enqueue", "queue.drop"])
        self.assertEqual([ev.to_dict() for ev in events],
                         [ev.to_dict() for ev in reader.query(event="queue.*")])
        self.assertIsInstance(stats, ScanStats)
        self.assertEqual(stats.to_dict(), {
            "files": 2,
            "index_skipped": 0,
            "lines": 3,
            "bad_lines": 0,
            "skipped": 0,
            "matched": 2,
        })
        self.assertEqual(
            json.loads(json.dumps(stats.to_dict())), stats.to_dict())

        # Module-level helper accepts the same source/filter forms as query.
        module_events, module_stats = query_with_stats(self.dir, event="queue.*")
        self.assertEqual([ev.name for ev in module_events],
                         [ev.name for ev in events])
        self.assertEqual(module_stats.to_dict(), stats.to_dict())
        self.assertEqual(
            [ev.name for ev in query(self.dir, event="queue.*")],
            [ev.name for ev in events],
        )

        # An unmatched filter still counts lines but reports zero matches.
        empty, empty_stats = reader.query_with_stats(event="no.such.*")
        self.assertEqual(empty, [])
        self.assertEqual(empty_stats.lines, 3)
        self.assertEqual(empty_stats.matched, 0)

    def test_scan_with_stats_updates_lazily_and_respects_early_stop(self):
        events, stats = scan_with_stats(self.dir, event="queue.*")
        self.assertEqual(stats.to_dict(), {
            "files": 0,
            "index_skipped": 0,
            "lines": 0,
            "bad_lines": 0,
            "skipped": 0,
            "matched": 0,
        })
        first = next(events)
        self.assertEqual(first.name, "queue.enqueue")
        # _scan counts a match after the consumer resumes past the yield, so
        # the just-yielded event is counted on the following step.
        self.assertEqual((stats.lines, stats.matched), (1, 0))
        second = next(events)
        self.assertEqual(second.name, "queue.drop")
        self.assertEqual((stats.lines, stats.matched), (2, 1))
        with self.assertRaises(StopIteration):
            next(events)
        # Draining the iterator reads the remaining http.fail line but does
        # not count it as a match for the queue.* filter.
        self.assertEqual(stats.to_dict(), {
            "files": 2,
            "index_skipped": 0,
            "lines": 3,
            "bad_lines": 0,
            "skipped": 0,
            "matched": 2,
        })
        self.assertEqual(len(list(scan(self.dir, event="queue.*"))), 2)

    def test_index_skipped_and_bad_lines_are_reported(self):
        idx = build_segment_index(Reader(self.dir).filter())
        indexed, indexed_stats = Reader(self.dir).query_with_stats(
            event="queue.*", index=idx)
        self.assertEqual([ev.name for ev in indexed],
                         ["queue.enqueue", "queue.drop"])
        self.assertEqual(indexed_stats.files, 1)
        self.assertEqual(indexed_stats.index_skipped, 1)
        self.assertEqual(indexed_stats.files + indexed_stats.index_skipped, 2)
        self.assertEqual(indexed_stats.lines, 2)
        self.assertEqual(indexed_stats.matched, 2)

        bad = tempfile.mkdtemp(prefix="tracekit-scanstats-bad-")
        try:
            path = os.path.join(bad, "bad.ndjson")
            write_lines(path, [
                wire_line(TS, "info", "queue.ok", {"len": 1}),
                "not json",
                wire_line(TS + 1, "info", "queue.ok", {"len": 2}),
            ])
            events, stats = Reader(bad).query_with_stats(skip_bad=True)
            self.assertEqual([ev.name for ev in events],
                             ["queue.ok", "queue.ok"])
            self.assertEqual(stats.to_dict(), {
                "files": 1,
                "index_skipped": 0,
                "lines": 3,
                "bad_lines": 1,
                "skipped": 1,
                "matched": 2,
            })

            with self.assertRaises(QueryError):
                Reader(bad).query_with_stats()
            stream, partial = Reader(bad).scan_with_stats()
            self.assertEqual(next(stream).name, "queue.ok")
            with self.assertRaises(QueryError):
                next(stream)
            self.assertEqual((partial.lines, partial.bad_lines,
                              partial.skipped, partial.matched), (2, 1, 0, 1))
        finally:
            shutil.rmtree(bad, ignore_errors=True)

    def test_tracer_helpers_and_missing_dir_semantics(self):
        out = os.path.join(self.dir, "tracer-out")
        tracer = Tracer(Config(dir=out, service="scanstats", capacity=64))
        try:
            tracer.info("job.one", n=1)
            tracer.warn("job.two", n=2)
        finally:
            tracer.close()

        events, stats = tracer.query_with_stats(event="job.*")
        self.assertEqual([ev.name for ev in events], ["job.one", "job.two"])
        self.assertEqual(stats.matched, 2)
        self.assertEqual(stats.files, 1)
        self.assertEqual(stats.bad_lines, 0)
        self.assertGreaterEqual(stats.lines, 2)

        stream, streamed = tracer.scan_with_stats(event="job.*")
        self.assertEqual([ev.name for ev in stream], ["job.one", "job.two"])
        self.assertEqual(streamed.to_dict(), stats.to_dict())

        missing = os.path.join(self.dir, "missing")
        events, empty_stats = Reader(missing).query_with_stats()
        self.assertEqual(events, [])
        self.assertEqual(empty_stats.to_dict(), ScanStats().to_dict())
        with self.assertRaises(QueryError):
            Reader(missing, require_dir=True).query_with_stats()


if __name__ == "__main__":
    unittest.main()
