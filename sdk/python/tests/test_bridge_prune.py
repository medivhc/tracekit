"""Retention tests for the Python SQLite bridge (T-64).

``Store.prune`` mirrors Go ``bridge.Store.Prune`` and the CLI
``tracekit bridge prune`` subcommand. Before T-64 the only documented way to
enforce retention was hand-written ``DELETE`` + ``VACUUM`` SQL in
``docs/p5-bridge.md`` §7; these tests pin the shared predicate, counters and
``ingest_state`` policy.
"""

from __future__ import annotations

import os
import tempfile
import unittest

from tracekit_embed.bridge import BridgeError, Store

from tests.test_bridge import write_lines


def prune_line(ts_ns, event):
    import json

    payload = {
        "v": 1,
        "ts": "1970-01-01T00:00:00.%06dZ" % ts_ns,
        "ts_ns": ts_ns,
        "level": "info",
        "trace": "0x1",
        "span": "0x2",
        "parent": "0",
        "event": event,
        "kv": {"dur": 1},
    }
    return json.dumps(payload, separators=(",", ":"))


class PruneTest(unittest.TestCase):
    """Two segments: seg-1 (ts 1000, 2000) and seg-2 (ts 3000)."""

    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="t64-prune-")
        self.addCleanup(self._cleanup)
        self.seg1 = os.path.join(self.dir, "seg-1.ndjson")
        self.seg2 = os.path.join(self.dir, "seg-2.ndjson")
        write_lines(self.seg1, [prune_line(1000, "a.old"),
                                prune_line(2000, "a.mid")])
        write_lines(self.seg2, [prune_line(3000, "a.new")])
        self.store = Store(os.path.join(self.dir, "trace.db"))
        self.addCleanup(self.store.close)
        self.store.sync(self.seg1)
        self.store.sync(self.seg2)

    def _cleanup(self):
        import shutil

        shutil.rmtree(self.dir, ignore_errors=True)

    def names(self):
        return [event.name for event in self.store.query()]

    def test_before_bound_is_strict_and_keeps_boundary(self):
        result = self.store.prune(before_ns=2000)
        self.assertEqual(result.events_deleted, 1)
        self.assertEqual(result.events_before, 3)
        self.assertEqual(result.events_after, 2)
        # ts_ns == 2000 must survive: the bound is exclusive.
        self.assertEqual(self.names(), ["a.mid", "a.new"])

    def test_dry_run_matches_real_run_and_changes_nothing(self):
        dry = self.store.prune(before_ns=3000, dry_run=True)
        self.assertTrue(dry.dry_run)
        self.assertEqual(dry.events_deleted, 2)
        self.assertEqual(len(self.names()), 3)

        real = self.store.prune(before_ns=3000)
        self.assertFalse(real.dry_run)
        self.assertEqual(real.to_dict()["events_deleted"],
                         dry.to_dict()["events_deleted"])
        self.assertEqual(real.events_before, dry.events_before)
        self.assertEqual(real.events_after, dry.events_after)
        self.assertEqual(self.names(), ["a.new"])

    def test_before_accepts_an_absolute_timestamp(self):
        result = self.store.prune(before="1970-01-01T00:00:00.000002Z")
        self.assertEqual(result.events_deleted, 1)
        self.assertEqual(self.names(), ["a.mid", "a.new"])

    def test_source_filter_and_unknown_source(self):
        sources = self.store.sources()
        self.assertEqual(len(sources), 2)
        oldest = sources[0].source

        result = self.store.prune(before_ns=9999, sources=[oldest])
        self.assertEqual(result.events_deleted, 2)
        self.assertEqual(self.names(), ["a.new"])

        with self.assertRaises(BridgeError):
            self.store.prune(sources=["/nope.ndjson"])
        with self.assertRaises(BridgeError):
            self.store.prune(sources=["   "])

    def test_offsets_survive_so_resync_does_not_resurrect(self):
        before = [source.to_dict() for source in self.store.sources()]
        self.store.prune(before_ns=2500)
        after = [source.to_dict() for source in self.store.sources()]
        self.assertEqual(before, after)

        for source in self.store.sources():
            result = self.store.sync(source.source)
            self.assertEqual(result.inserted, 0)
        self.assertEqual(self.names(), ["a.new"])

    def test_drop_empty_sources_and_vacuum(self):
        self.store.prune(before_ns=9999)
        self.assertEqual(self.names(), [])
        # A plain prune keeps ingest_state: "pruned history" is not "file gone".
        self.assertEqual(len(self.store.sources()), 2)

        result = self.store.prune(drop_empty_sources=True, vacuum=True)
        self.assertEqual(result.sources_deleted, 2)
        self.assertEqual(result.sources_after, 0)
        self.assertTrue(result.vacuumed)
        self.assertEqual(self.store.sources(), [])

    def test_drop_empty_sources_dry_run_counts_newly_emptied_sources(self):
        # T-65: sources emptied by this same pass must be part of the dry-run
        # prediction, not only the sources that were already empty.
        dry = self.store.prune(before_ns=3000, drop_empty_sources=True,
                               dry_run=True)
        self.assertEqual(dry.events_deleted, 2)
        self.assertEqual(dry.sources_deleted, 1)
        self.assertEqual(dry.sources_before, 2)
        self.assertEqual(dry.sources_after, 1)
        self.assertEqual(len(self.names()), 3)
        self.assertEqual(len(self.store.sources()), 2)

        real = self.store.prune(before_ns=3000, drop_empty_sources=True)
        self.assertEqual(real.events_deleted, dry.events_deleted)
        self.assertEqual(real.sources_deleted, dry.sources_deleted)
        self.assertEqual(real.events_before, dry.events_before)
        self.assertEqual(real.events_after, dry.events_after)
        self.assertEqual(real.sources_before, dry.sources_before)
        self.assertEqual(real.sources_after, dry.sources_after)
        self.assertEqual(self.names(), ["a.new"])
        self.assertEqual(len(self.store.sources()), 1)

    def test_drop_empty_sources_dry_run_with_source_filter(self):
        oldest = self.store.sources()[0].source
        dry = self.store.prune(sources=[oldest], drop_empty_sources=True,
                               dry_run=True)
        self.assertEqual(dry.events_deleted, 2)
        self.assertEqual(dry.sources_deleted, 1)
        self.assertEqual(dry.sources_after, 1)
        self.assertEqual(len(self.store.sources()), 2)

        real = self.store.prune(sources=[oldest], drop_empty_sources=True)
        self.assertEqual(real.sources_deleted, 1)
        self.assertEqual(real.sources_after, 1)
        self.assertEqual([s.source for s in self.store.sources()],
                         [self.seg2])

    def test_drop_empty_sources_dry_run_with_epoch_bound_keeps_sources(self):
        dry = self.store.prune(before_ns=0, drop_empty_sources=True,
                               dry_run=True)
        self.assertEqual(dry.events_deleted, 0)
        self.assertEqual(dry.sources_deleted, 0)
        self.assertEqual(dry.sources_after, 2)
        real = self.store.prune(before_ns=0, drop_empty_sources=True)
        self.assertEqual(real.sources_deleted, 0)
        self.assertEqual(real.sources_after, 2)
        self.assertEqual(len(self.store.sources()), 2)

    def test_rejects_empty_and_negative_options(self):
        with self.assertRaises(BridgeError):
            self.store.prune()
        with self.assertRaises(BridgeError):
            self.store.prune(before_ns=-1)
        with self.assertRaises(BridgeError):
            self.store.prune(before_ns=1, before="1970-01-01T00:00:00Z")

    def test_result_json_shape_matches_go_field_names(self):
        result = self.store.prune(before_ns=9999, dry_run=True)
        payload = result.to_dict()
        self.assertEqual(
            sorted(payload),
            ["dry_run", "events_after", "events_before", "events_deleted",
             "sources_after", "sources_before", "sources_deleted", "vacuumed"],
        )


if __name__ == "__main__":
    unittest.main()


class PruneEpochBoundTest(unittest.TestCase):
    """``before_ns=0`` is a real bound, not "no bound" (T-64 review fix)."""

    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="t64-epoch-")
        self.addCleanup(self._cleanup)
        self.seg1 = os.path.join(self.dir, "seg-1.ndjson")
        write_lines(self.seg1, [prune_line(1000, "a.old"),
                                prune_line(2000, "a.mid")])
        self.store = Store(os.path.join(self.dir, "trace.db"))
        self.addCleanup(self.store.close)
        self.store.sync(self.seg1)

    def _cleanup(self):
        import shutil

        shutil.rmtree(self.dir, ignore_errors=True)

    def test_explicit_epoch_deletes_nothing(self):
        result = self.store.prune(before_ns=0)
        self.assertEqual(result.events_deleted, 0)
        self.assertEqual([e.name for e in self.store.query()],
                         ["a.old", "a.mid"])

    def test_epoch_with_source_deletes_nothing(self):
        # Before the fix this emptied the whole named source, because 0 was
        # read as "no time bound".
        result = self.store.prune(before_ns=0, sources=[self.seg1])
        self.assertEqual(result.events_deleted, 0)
        self.assertEqual(len([e for e in self.store.query()]), 2)

    def test_omitting_the_bound_still_means_no_bound(self):
        result = self.store.prune(sources=[self.seg1])
        self.assertEqual(result.events_deleted, 2)
        self.assertEqual([e.name for e in self.store.query()], [])

    def test_zero_bound_alone_is_rejected(self):
        with self.assertRaises(BridgeError):
            self.store.prune()
