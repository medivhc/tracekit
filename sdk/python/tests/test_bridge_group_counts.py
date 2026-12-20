"""Group-count tests for the Python SQLite bridge (T-62).

``Store.group_counts`` mirrors Go ``bridge.Store.GroupCounts`` and the CLI
``bridge stats --by`` dimensions. The fixture below is shared with the Go CLI
parity test (same events, same ids, same kv) so the two implementations must
produce identical keys and counts.
"""

from __future__ import annotations

import os
import unittest

from tracekit_embed.bridge import (
    GROUP_DIMENSIONS,
    BridgeError,
    Store,
    normalize_group_dimension,
)

from tests.test_bridge import write_lines


def group_fixture_line(ts_ns, level, event, kv, trace, span, parent):
    import json

    payload = {
        "v": 1,
        "ts": "1970-01-01T00:00:00.%06dZ" % ts_ns,
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv,
    }
    return json.dumps(payload, separators=(",", ":"))


class GroupCountsTest(unittest.TestCase):
    def setUp(self):
        import tempfile

        self.dir = tempfile.mkdtemp(prefix="t62-group-")
        self.addCleanup(self._cleanup)
        self.segment = os.path.join(self.dir, "seg.ndjson")
        write_lines(self.segment, [
            group_fixture_line(1000, "info", "http.request",
                               {"queue": "inbound", "len": 8}, 1, 2, 0),
            group_fixture_line(2000, "warn", "http.request",
                               {"queue": "inbound", "len": 64}, 1, 3, 2),
            group_fixture_line(3000, "error", "queue.drop",
                               {"len": 64, "reason": "full"}, 9, 10, 2),
        ])
        self.store = Store(os.path.join(self.dir, "trace.db"))
        self.addCleanup(self.store.close)
        self.store.sync(self.segment)

    def _cleanup(self):
        import shutil

        shutil.rmtree(self.dir, ignore_errors=True)

    def test_every_dimension_counts(self):
        expected = {
            "level": {"info": 1, "warn": 1, "error": 1},
            "event": {"http.request": 2, "queue.drop": 1},
            "trace": {"0x1": 2, "0x9": 1},
            "span": {"0x2": 1, "0x3": 1, "0xa": 1},
            "parent": {"0": 1, "0x2": 2},
            "kv:queue": {"inbound": 2, "(missing)": 1},
            "kv:len": {"8": 1, "64": 2},
            "kv:reason": {"full": 1, "(missing)": 2},
        }
        for dim, want in expected.items():
            with self.subTest(dim=dim):
                self.assertEqual(self.store.group_counts(dim), want)

    def test_none_returns_no_group_rows(self):
        for dim in ("", "none", "  none  "):
            with self.subTest(dim=dim):
                self.assertIsNone(self.store.group_counts(dim))

    def test_level_and_event_match_stats_maps(self):
        stats = self.store.stats()
        self.assertEqual(self.store.group_counts("level"), stats.levels)
        self.assertEqual(self.store.group_counts("event"), stats.events_by_name)

    def test_rejects_unknown_dimensions(self):
        for bad in ("nope", "kv:", "kv:   "):
            with self.subTest(dim=bad):
                with self.assertRaises(BridgeError) as caught:
                    self.store.group_counts(bad)
                self.assertIn("unknown group dimension", str(caught.exception))
                self.assertIn("kv:KEY", str(caught.exception))

    def test_normalize_group_dimension(self):
        self.assertEqual(normalize_group_dimension(" kv:queue "), "kv:queue")
        self.assertEqual(normalize_group_dimension("none"), "none")
        self.assertEqual(normalize_group_dimension(""), "")
        self.assertIn("kv:KEY", GROUP_DIMENSIONS)


if __name__ == "__main__":
    unittest.main()
