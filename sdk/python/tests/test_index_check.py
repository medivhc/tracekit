"""Tests for the index health check (T-40).

``SegmentIndex.check`` mirrors Go ``SegmentIndex.Check``: it compares cached
size/mtime with the segments on disk and reports fresh, stale, missing and
untracked entries without modifying either side.
"""

from __future__ import annotations

import json
import os
import tempfile
import unittest

from tracekit_embed import (
    IndexCheck,
    IndexEntry,
    QueryError,
    QueryFilter,
    Reader,
    SegmentIndex,
    build_segment_index,
    rfc3339_ns,
    load_segment_index,
)

BASE_TS = 1_700_000_000_123_456_789


def wire_line(ts_ns, event, level="info"):
    return json.dumps({
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x1",
        "span": "0x2",
        "parent": "0",
        "event": event,
        "kv": {},
    }, separators=(",", ":"))


def write_lines(path, lines):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")


class IndexCheckTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-check-")
        self.a = os.path.join(self.dir, "a.ndjson")
        self.b = os.path.join(self.dir, "b.ndjson")
        write_lines(self.a, [wire_line(BASE_TS, "http.request")])
        write_lines(self.b, [wire_line(BASE_TS + 1, "queue.drop", "warn")])

    def test_fresh_index(self):
        index = build_segment_index(self.dir)
        check = index.check(self.dir)
        self.assertIsInstance(check, IndexCheck)
        self.assertTrue(check.ok)
        self.assertEqual((check.fresh, check.stale, check.missing, check.untracked),
                         (2, 0, 0, 0))
        self.assertEqual([entry.status for entry in check.entries], ["fresh", "fresh"])
        for entry in check.entries:
            self.assertIsInstance(entry, IndexEntry)
            self.assertEqual(entry.reason, "")

    def test_stale_and_untracked_and_missing(self):
        index = build_segment_index(self.dir)
        # Grow a: stale. Add c: untracked. Remove b: missing.
        write_lines(self.a, [
            wire_line(BASE_TS, "http.request"),
            wire_line(BASE_TS + 2, "http.request"),
        ])
        c = os.path.join(self.dir, "c.ndjson")
        write_lines(c, [wire_line(BASE_TS + 3, "http.request")])
        os.unlink(self.b)

        check = index.check(self.dir)
        self.assertFalse(check.ok)
        self.assertEqual((check.fresh, check.stale, check.missing, check.untracked),
                         (0, 1, 1, 1))
        by_status = {entry.status: entry for entry in check.entries}
        self.assertIn("size", by_status["stale"].reason)
        self.assertIn("no cache entry", by_status["untracked"].reason)
        self.assertIn("no longer exists", by_status["missing"].reason)

        # Rebuilding closes every gap.
        rebuilt = build_segment_index(self.dir)
        check = rebuilt.check(self.dir)
        self.assertTrue(check.ok, check)
        self.assertEqual(check.fresh, 2)

    def test_scope_ignores_other_directories(self):
        other = tempfile.mkdtemp(prefix="tracekit-check-other-")
        other_seg = os.path.join(other, "z.ndjson")
        write_lines(other_seg, [wire_line(BASE_TS, "queue.drop")])
        index = build_segment_index(QueryFilter(files=(self.dir, other)))

        check = index.check(self.dir)
        self.assertTrue(check.ok, check)
        self.assertEqual([entry.path for entry in check.entries],
                         [os.path.abspath(self.a), os.path.abspath(self.b)])

        check = index.check(QueryFilter(files=(other_seg,)))
        self.assertTrue(check.ok, check)
        self.assertEqual(check.fresh, 1)

    def test_reader_check_index_and_load(self):
        index = build_segment_index(self.dir)
        path = os.path.join(self.dir, ".tracekit-index.json")
        index.save(path)
        loaded = load_segment_index(path)
        self.assertIsInstance(loaded, SegmentIndex)
        check = Reader(self.dir).check_index(loaded)
        self.assertTrue(check.ok, check)
        self.assertEqual(check.fresh, 2)

    def test_requires_a_source(self):
        index = build_segment_index(self.dir)
        with self.assertRaises(QueryError):
            index.check()

    def test_to_dict_is_json_ready(self):
        check = build_segment_index(self.dir).check(self.dir)
        payload = check.to_dict()
        self.assertTrue(payload["ok"])
        self.assertEqual(payload["fresh"], 2)
        self.assertEqual(len(payload["entries"]), 2)
        json.dumps(payload)  # must not raise


if __name__ == "__main__":
    unittest.main()
