"""Bridge aggregate parity with the NDJSON aggregate path (T-63).

The tests build one segment, ingest it through ``bridge.Store`` and compare the
SQLite summaries against expectations computed by hand from the fixture, plus
the NDJSON ``aggregate``/``aggregate_groups`` helpers over the same file. That
keeps the bridge from silently disagreeing with ``tracekit query --agg``.
"""

import os
import tempfile
import unittest

from tracekit_embed import aggregate, aggregate_groups, bridge
from tracekit_embed.bridge import (
    AGG_MODES,
    Store,
    normalize_aggregate_group_by,
    normalize_aggregate_mode,
)

LINES = [
    '{"v":1,"ts":"1970-01-01T00:00:00.000001Z","ts_ns":1000,"level":"info",'
    '"trace":"0x1","span":"0x2","parent":"0","event":"http.request",'
    '"kv":{"dur":100,"queue":"inbound"}}',
    '{"v":1,"ts":"1970-01-01T00:00:00.000002Z","ts_ns":2000,"level":"info",'
    '"trace":"0x1","span":"0x3","parent":"0x2","event":"http.request",'
    '"kv":{"dur":300,"queue":"inbound"}}',
    '{"v":1,"ts":"1970-01-01T00:00:00.000003Z","ts_ns":3000,"level":"warn",'
    '"trace":"0x9","span":"0xa","parent":"0x2","event":"db.query",'
    '"kv":{"dur":50,"queue":"outbound"}}',
    '{"v":1,"ts":"1970-01-01T00:00:00.000004Z","ts_ns":4000,"level":"error",'
    '"trace":"0x9","span":"0xb","parent":"0x2","event":"db.query",'
    '"kv":{"dur":150}}',
]


class BridgeAggregateTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="t63-agg-")
        self.seg = os.path.join(self.dir, "seg.ndjson")
        with open(self.seg, "w", encoding="utf-8") as fh:
            fh.write("\n".join(LINES) + "\n")
        self.store = Store(os.path.join(self.dir, "trace.db"))
        self.store.sync(self.seg)

    def tearDown(self):
        self.store.close()

    def test_aggregate_modes_match_hand_computed_values(self):
        cases = [
            ("count", "", 4.0, 4, 0),
            ("sum", "dur", 600.0, 4, 0),
            ("avg", "dur", 150.0, 4, 0),
            ("p50", "dur", 100.0, 4, 0),
            ("p90", "dur", 300.0, 4, 0),
            ("p95", "dur", 300.0, 4, 0),
            ("p99", "dur", 300.0, 4, 0),
            ("sum", "missing", 0.0, 0, 4),
        ]
        for mode, field, value, samples, skipped in cases:
            with self.subTest(mode=mode, field=field):
                result, stats = self.store.aggregate(mode=mode, field=field)
                self.assertEqual(result.agg, mode)
                self.assertEqual(result.field, field)
                self.assertEqual(result.value, value)
                self.assertEqual(result.samples, samples)
                self.assertEqual(result.skipped, skipped)
                self.assertEqual(result.events, 4)
                self.assertEqual(stats.lines, 4)
                self.assertEqual(stats.matched, 4)
                self.assertEqual(stats.files, 0)
                self.assertEqual(stats.index_skipped, 0)

    def test_aggregate_matches_ndjson_helpers(self):
        for mode, field in (("count", ""), ("sum", "dur"), ("p95", "dur")):
            with self.subTest(mode=mode):
                got, _ = self.store.aggregate(mode=mode, field=field)
                want = aggregate(files=[self.seg], mode=mode, field=field)
                self.assertEqual(got.to_dict(), want.to_dict())
        for group_by in ("level", "event", "trace", "parent", "kv:queue"):
            with self.subTest(group_by=group_by):
                got, _ = self.store.aggregate_groups(
                    mode="count", group_by=group_by, top=0)
                want = aggregate_groups(
                    files=[self.seg], mode="count", group_by=group_by, top=0)
                self.assertEqual([row.to_dict() for row in got],
                                 [row.to_dict() for row in want])

    def test_aggregate_groups_values_and_order(self):
        rows, stats = self.store.aggregate_groups(
            mode="sum", field="dur", group_by="event", top=0)
        self.assertEqual(
            [(row.group, row.value, row.events) for row in rows],
            [("http.request", 400.0, 2), ("db.query", 200.0, 2)])
        self.assertEqual(stats.matched, 4)
        top, _ = self.store.aggregate_groups(
            mode="sum", field="dur", group_by="event", top=1)
        self.assertEqual([row.group for row in top], ["http.request"])

    def test_aggregate_honours_filters_and_limit(self):
        result, stats = self.store.aggregate(event="db.query", mode="count")
        self.assertEqual(result.value, 2.0)
        self.assertEqual(stats.lines, 2)
        limited, stats = self.store.aggregate(limit=1, mode="sum", field="dur")
        self.assertEqual((limited.value, limited.events), (100.0, 1))
        self.assertEqual(stats.matched, 1)

    def test_aggregate_validation(self):
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate(mode="median")
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate(mode="sum", field="  ")
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate_groups(group_by="")
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate_groups(group_by="kv:")
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate_groups(group_by="service")
        with self.assertRaises(bridge.BridgeError):
            self.store.aggregate_groups(group_by="event", top=-1)
        self.assertEqual(normalize_aggregate_mode(" p95 "), "p95")
        self.assertEqual(normalize_aggregate_group_by("kv: queue "), "kv:queue")
        self.assertEqual(AGG_MODES, "count|sum|avg|p50|p90|p95|p99")


class BridgeKVGroupKeyTest(unittest.TestCase):
    """T-71: bridge kv keys must match the NDJSON path byte for byte.

    Raw JSON number tokens (1e6 vs 1000000.0), composite values and stored kv
    serialization must all round-trip the same way Go's ``agg.FormatValue``
    and ``json.Marshal`` render them.
    """

    def test_raw_number_tokens_and_composites_match_ndjson(self):
        tokens = ["1e6", "1e-7", "0.000001", "1000000.0",
                  "0.5", "123456.789", "1e21"]
        lines = [
            '{"v":1,"ts_ns":%d,"level":"info","trace":"0x1","span":"0x2",'
            '"parent":"0","event":"nums","kv":{"ratio":%s}}' % (i + 1, token)
            for i, token in enumerate(tokens)
        ]
        lines.append(
            '{"v":1,"ts_ns":9,"level":"info","trace":"0x1","span":"0x2",'
            '"parent":"0","event":"composite","kv":{"obj":{"b":2,"a":"<x>"},'
            '"arr":[1,"x"],"text":"a b","empty":""}}')
        with tempfile.TemporaryDirectory() as tmp:
            seg = os.path.join(tmp, "seg.ndjson")
            with open(seg, "w", encoding="utf-8", newline="\n") as fh:
                fh.write("\n".join(lines) + "\n")
            store = Store(os.path.join(tmp, "trace.db"))
            try:
                store.sync(seg)
                for dim in ("kv:ratio", "kv:obj", "kv:arr",
                            "kv:text", "kv:empty"):
                    with self.subTest(dim=dim):
                        ndjson_rows = aggregate_groups(
                            files=[seg], mode="count", group_by=dim, top=0)
                        bridge_rows, _ = store.aggregate_groups(
                            mode="count", group_by=dim, top=0)
                        self.assertEqual(
                            [row.to_dict() for row in bridge_rows],
                            [row.to_dict() for row in ndjson_rows])
                        self.assertEqual(
                            store.group_counts(dim),
                            {row.group: row.events for row in ndjson_rows})
            finally:
                store.close()


if __name__ == "__main__":
    unittest.main()
