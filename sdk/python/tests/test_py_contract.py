"""Cross-surface contract tests for the Python SDK.

The cases here freeze the read-side promises shared with the Go CLI:

* ``Tracer.stats()`` counts and lifecycle accounting,
* ``tracekit tail --follow=false`` over Python-written segments,
* ``Reader.aggregate``/``aggregate_groups`` and CSV bytes,
* the public exception hierarchy and post-close behavior.

CLI cases are skipped unless ``TRACEKIT_BIN`` points at a built binary, matching
the rest of the Python suite. See ``docs/sdk-py-contract.md`` for the contract
and the command to run this module.
"""

from __future__ import annotations

import csv
import io
import json
import os
import subprocess
import tempfile
import unittest
from typing import List

from tracekit_embed import (
    AGG_CSV_HEADER,
    Config,
    Dur,
    ErrClosed,
    ErrInvalidConfig,
    Int,
    QueryError,
    Reader,
    Str,
    Tracer,
    TracekitError,
    agg_results_to_csv,
)

TRACEKIT_BIN = os.environ.get("TRACEKIT_BIN", "")

WIRE_KEYS = ["v", "ts", "ts_ns", "level", "trace", "span", "parent", "event", "kv"]

# Three business events plus the three lifecycle events every tracer emits:
# span.start, trace.start and trace.stop. Two events carry ``dur`` and one has
# no numeric field, so aggregates can exercise samples/skipped.
BUSINESS_EVENTS = (
    ("info", "contract.one", (Dur("dur", 0.010), Str("phase", "open"))),
    ("warn", "contract.two", (Dur("dur", 0.030), Int("n", 2))),
    ("info", "other.one", ()),
)


def run_cli(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [TRACEKIT_BIN, *args],
        check=False,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


def write_contract_segments(directory: str) -> Tracer:
    tracer = Tracer(Config(dir=directory, service="py-contract", capacity=64))
    for level, event, fields in BUSINESS_EVENTS:
        tracer.emit(level, event, *fields)
    tracer.close()
    return tracer


def cli_events(directory: str, *args: str) -> List[dict]:
    proc = run_cli("tail", "--dir", directory, "--follow=false", *args)
    if proc.returncode != 0:
        raise AssertionError(proc.stderr)
    return [json.loads(line) for line in proc.stdout.splitlines() if line.strip()]


class StatsContractTest(unittest.TestCase):
    @unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
    def test_persisted_stats_match_cli_stats(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = write_contract_segments(tmp)
            stats = tracer.stats()

            self.assertTrue(stats.persist)
            self.assertTrue(stats.closed)
            self.assertEqual(stats.capacity, 64)
            self.assertEqual(stats.emitted, 6)
            self.assertEqual(stats.written, 6)
            self.assertEqual(stats.dropped, 0)
            self.assertEqual(stats.rejected, 0)
            self.assertEqual(stats.write_errors, 0)
            self.assertEqual(stats.segments, 1)
            self.assertEqual(stats.ring_len, 0)
            self.assertIsNone(stats.last_error)

            proc = run_cli("stats", "--dir", tmp, "--json")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            cli = json.loads(proc.stdout)
            self.assertEqual(cli["events"], stats.written)
            self.assertEqual(cli["segments"], stats.segments)
            self.assertEqual(cli["levels"], {"info": 5, "warn": 1})
            self.assertEqual(
                cli["events_by_name"],
                {
                    "contract.one": 1,
                    "contract.two": 1,
                    "other.one": 1,
                    "span.start": 1,
                    "trace.start": 1,
                    "trace.stop": 1,
                },
            )

    def test_memory_only_stats_never_report_persistence(self) -> None:
        tracer = Tracer(Config(dir="", service="py-contract-mem", capacity=8))
        tracer.info("mem.one", Dur("dur", 0.001))
        tracer.close()
        stats = tracer.stats()

        self.assertFalse(stats.persist)
        self.assertTrue(stats.closed)
        self.assertEqual(stats.capacity, 8)
        self.assertEqual(stats.emitted, 4)
        self.assertEqual(stats.written, 0)
        self.assertEqual(stats.segments, 0)
        self.assertEqual(stats.ring_len, 4)
        self.assertEqual(stats.rejected, 0)
        self.assertIsNone(stats.last_error)

    def test_rejected_emit_after_close_only_changes_rejected(self) -> None:
        tracer = Tracer(Config(dir="", service="py-contract-mem"))
        tracer.close()
        before = tracer.stats()
        tracer.info("mem.after_close")
        after = tracer.stats()

        self.assertTrue(after.closed)
        self.assertEqual(after.rejected, before.rejected + 1)
        self.assertEqual(after.emitted, before.emitted)
        self.assertEqual(after.written, before.written)
        self.assertEqual(after.ring_len, before.ring_len)


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class TailContractTest(unittest.TestCase):
    def test_tail_preserves_wire_order_and_reader_order(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)
            events = cli_events(tmp)

            self.assertEqual(len(events), 6)
            for event in events:
                self.assertEqual(list(event), WIRE_KEYS)
            self.assertEqual(
                [event["event"] for event in events],
                [
                    "span.start",
                    "trace.start",
                    "contract.one",
                    "contract.two",
                    "other.one",
                    "trace.stop",
                ],
            )
            self.assertEqual(
                [event.name for event in Reader(tmp).scan()],
                [event["event"] for event in events],
            )
            self.assertEqual(events[2]["level"], "info")
            self.assertEqual(events[2]["kv"], {"dur": 10000000, "phase": "open"})
            self.assertEqual(events[3]["level"], "warn")
            self.assertEqual(events[3]["kv"], {"dur": 30000000, "n": 2})

    def test_tail_event_glob_and_limit_return_last_matches(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)

            events = cli_events(tmp, "--event", "contract.*")
            self.assertEqual(
                [event["event"] for event in events],
                ["contract.one", "contract.two"],
            )

            last = cli_events(tmp, "--event", "contract.*", "-n", "1")
            self.assertEqual([event["event"] for event in last], ["contract.two"])

            warned = cli_events(tmp, "--level", "warn")
            self.assertEqual([event["event"] for event in warned], ["contract.two"])


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class AggregateContractTest(unittest.TestCase):
    def test_scalar_aggregates_match_cli_json(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)
            reader = Reader(tmp)

            for mode, value in (
                ("count", 6.0),
                ("sum", 40000000.0),
                ("avg", 20000000.0),
                ("p50", 10000000.0),
                ("p90", 30000000.0),
                ("p95", 30000000.0),
                ("p99", 30000000.0),
            ):
                with self.subTest(mode=mode):
                    result = reader.aggregate(mode=mode, field="dur")
                    proc = run_cli(
                        "query", "--dir", tmp, "--agg", mode,
                        "--agg-field", "dur", "--format", "json-array",
                    )
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    cli = json.loads(proc.stdout)
                    self.assertEqual(len(cli), 1)
                    self.assertEqual(result.to_dict(), cli[0])
                    self.assertEqual(result.value, value)
                    self.assertEqual(result.events, 6)
                    self.assertEqual(result.samples, 6 if mode == "count" else 2)
                    self.assertEqual(result.skipped, 0 if mode == "count" else 4)

    def test_grouped_counts_sort_and_top_match_cli(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)
            reader = Reader(tmp)

            groups = reader.aggregate_groups(mode="count", group_by="level")
            self.assertEqual(
                [(row.group, int(row.value), row.events) for row in groups],
                [("info", 5, 5), ("warn", 1, 1)],
            )
            proc = run_cli(
                "query", "--dir", tmp, "--agg", "count",
                "--group-by", "level", "--format", "json-array",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual([row.to_dict() for row in groups], json.loads(proc.stdout))

            top = reader.aggregate_groups(mode="count", group_by="level", top=1)
            self.assertEqual([row.group for row in top], ["info"])

    def test_missing_kv_bucket_matches_cli(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)
            groups = Reader(tmp).aggregate_groups(mode="count", group_by="kv:phase")

            self.assertEqual(
                [(row.group, int(row.value)) for row in groups],
                [("(missing)", 5), ("open", 1)],
            )
            proc = run_cli(
                "query", "--dir", tmp, "--agg", "count",
                "--group-by", "kv:phase", "--format", "json-array",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual([row.to_dict() for row in groups], json.loads(proc.stdout))

    def test_csv_bytes_match_cli(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_contract_segments(tmp)
            reader = Reader(tmp)

            proc = run_cli(
                "query", "--dir", tmp, "--agg", "avg",
                "--agg-field", "dur", "--format", "csv",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            py_csv = agg_results_to_csv(
                [reader.aggregate(mode="avg", field="dur")])
            self.assertEqual(py_csv, proc.stdout)
            rows = list(csv.reader(io.StringIO(py_csv)))
            self.assertEqual(rows[0], AGG_CSV_HEADER)
            self.assertEqual(rows[1], ["avg", "dur", "", "", "20000000", "6", "2", "4"])

    def test_invalid_aggregate_arguments_raise_query_error(self) -> None:
        reader = Reader("")
        cases = (
            lambda: reader.aggregate(mode="median"),
            lambda: reader.aggregate(mode="avg", field=""),
            lambda: reader.aggregate_groups(group_by=""),
            lambda: reader.aggregate_groups(group_by="bogus"),
            lambda: reader.aggregate_groups(group_by="kv:"),
            lambda: reader.aggregate_groups(group_by="level", top=-1),
        )
        for case in cases:
            with self.subTest(case=case):
                with self.assertRaises(QueryError) as caught:
                    case()
                self.assertIsInstance(caught.exception, ValueError)
                self.assertIsInstance(caught.exception, TracekitError)


class ExceptionContractTest(unittest.TestCase):
    def test_invalid_config_is_a_tracekit_value_error(self) -> None:
        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(capacity=-1))
        self.assertIsInstance(caught.exception, TracekitError)
        self.assertIsInstance(caught.exception, ValueError)
        self.assertIn("capacity", str(caught.exception))

        with self.assertRaises(ErrInvalidConfig) as caught:
            Tracer(Config(min_level="loud"))
        self.assertIn("min_level", str(caught.exception))

    def test_closed_flush_is_a_tracekit_runtime_error(self) -> None:
        tracer = Tracer(Config(dir="", service="py-contract-errors"))
        tracer.close()
        with self.assertRaises(ErrClosed) as caught:
            tracer.flush()
        self.assertIsInstance(caught.exception, TracekitError)
        self.assertIsInstance(caught.exception, RuntimeError)

    def test_bad_segment_raises_query_error_and_skip_bad_recovers(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "bad.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("{not json\n")

            with self.assertRaises(QueryError) as caught:
                Reader(tmp).query()
            self.assertIsInstance(caught.exception, TracekitError)
            self.assertIsInstance(caught.exception, ValueError)
            self.assertIn("bad.ndjson", str(caught.exception))
            self.assertEqual(Reader(tmp).query(skip_bad=True), [])

    def test_invalid_filter_raises_query_error(self) -> None:
        for kwargs in (
            {"since": "not-a-time"},
            {"until": "-bad"},
            {"since": "2026-12-13T01:00:00Z", "until": "2026-12-13T00:00:00Z"},
            {"min_level": "loud"},
            {"limit": -1},
        ):
            with self.subTest(kwargs=kwargs):
                with self.assertRaises(QueryError) as caught:
                    Reader("").query(**kwargs)
                self.assertIsInstance(caught.exception, ValueError)
                self.assertIsInstance(caught.exception, TracekitError)


if __name__ == "__main__":
    unittest.main()
