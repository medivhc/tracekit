"""Hardening tests for the Python aggregate API and ``AggMode``.

The happy-path/CLI-parity coverage lives in ``test_reader.py`` and
``test_py_contract.py``. This file pins the edge cases that are easy to break
while adding Go parity: mode validation, non-finite values, grouped ties, kv
group formatting and the ``AggResult`` wire/CSV shape.
"""

from __future__ import annotations

import json
import os
import tempfile
import unittest
from typing import get_args

from tracekit_embed import (
    AGG_CSV_HEADER,
    AggMode,
    AggResult,
    QueryError,
    Reader,
    agg_results_to_csv,
)


def wire_line(ts_ns, level, event, kv=None):
    payload = {
        "v": 1,
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x1",
        "span": "0x2",
        "parent": "0",
        "event": event,
        "kv": kv or {},
    }
    return json.dumps(payload, separators=(",", ":"))


def write_segment(directory, name, lines):
    os.makedirs(directory, exist_ok=True)
    with open(os.path.join(directory, name), "w", encoding="utf-8", newline="\n") as fh:
        for line in lines:
            fh.write(line + "\n")


class AggModeContractTest(unittest.TestCase):
    def test_agg_mode_literal_lists_public_modes(self) -> None:
        self.assertEqual(get_args(AggMode), (
            "count", "sum", "avg", "p50", "p90", "p95", "p99"))

    def test_agg_mode_is_case_sensitive_and_rejects_non_strings(self) -> None:
        reader = Reader("")
        for mode in ("COUNT", "Avg", "median", "P99", "p75", "", None, 1):
            with self.subTest(mode=mode):
                with self.assertRaises(QueryError):
                    reader.aggregate(mode=mode, field="dur")

    def test_non_count_modes_require_a_field(self) -> None:
        reader = Reader("")
        for mode in ("sum", "avg", "p50", "p90", "p95", "p99"):
            with self.subTest(mode=mode):
                with self.assertRaises(QueryError) as caught:
                    reader.aggregate(mode=mode, field="")
                self.assertIn("field must not be empty", str(caught.exception))

        counted = reader.aggregate(mode="count", field="")
        self.assertEqual((counted.events, counted.samples, counted.value), (0, 0, 0))
        self.assertEqual(counted.field, "")


class AggregateEdgeCaseTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.dir = self._tmp.name
        write_segment(self.dir, "tracekit-agg.ndjson", [
            wire_line(1, "info", "agg.one", {"dur": 1_000_000, "kind": "beta"}),
            wire_line(2, "info", "agg.two", {"dur": "2ms", "kind": "alpha"}),
            wire_line(3, "info", "agg.three", {"dur": True, "kind": "alpha"}),
            wire_line(4, "info", "agg.four", {"dur": "not-a-number", "kind": "zzz"}),
            wire_line(5, "info", "agg.five", {"kind": "zzz"}),
            wire_line(6, "info", "agg.six", {"dur": float("nan"), "kind": "zzz"}),
            wire_line(7, "info", "agg.seven", {"dur": float("inf"), "kind": "zzz"}),
        ])

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def test_non_numeric_missing_and_nonfinite_values_are_skipped(self) -> None:
        reader = Reader(self.dir)
        result = reader.aggregate(mode="sum", field="dur", event="agg.*")
        self.assertEqual((result.events, result.samples, result.skipped), (7, 2, 5))
        self.assertEqual(result.value, 3_000_000)

        avg = reader.aggregate(mode="avg", field="dur", event="agg.*")
        self.assertEqual(avg.value, 1_500_000)

        for mode, want in (
            ("p50", 1_000_000), ("p90", 2_000_000),
            ("p95", 2_000_000), ("p99", 2_000_000),
        ):
            with self.subTest(mode=mode):
                got = reader.aggregate(mode=mode, field="dur", event="agg.*")
                # nearest-rank with two samples: p50 is the 1st, p90+ the 2nd.
                self.assertEqual(got.value, want)
                self.assertEqual((got.events, got.samples, got.skipped), (7, 2, 5))

    def test_grouped_ties_sort_by_group_ascending_and_keep_skipped_rows(self) -> None:
        reader = Reader(self.dir)
        rows = reader.aggregate_groups(
            mode="sum", field="dur", group_by="kv:kind", top=0)
        self.assertEqual(
            [(row.group, row.value, row.events, row.samples, row.skipped)
             for row in rows],
            [
                ("alpha", 2_000_000.0, 2, 1, 1),
                ("beta", 1_000_000.0, 1, 1, 0),
                ("zzz", 0.0, 4, 0, 4),
            ],
        )

        top = reader.aggregate_groups(
            mode="sum", field="dur", group_by="kv:kind", top=2)
        self.assertEqual([row.group for row in top], ["alpha", "beta"])

    def test_group_by_kv_formats_values_like_the_cli(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_segment(tmp, "tracekit-groups.ndjson", [
                wire_line(1, "info", "g.one", {"kind": "with space"}),
                wire_line(2, "info", "g.two", {"kind": ""}),
                wire_line(3, "info", "g.three", {"kind": "plain"}),
                wire_line(4, "info", "g.four", {"kind": True}),
                wire_line(5, "info", "g.five", {"kind": 3}),
                wire_line(6, "info", "g.six", {"kind": None}),
                wire_line(7, "info", "g.seven", {}),
            ])
            rows = Reader(tmp).aggregate_groups(mode="count", group_by="kv:kind")
            groups = {row.group for row in rows}
            self.assertEqual(
                groups,
                {'"with space"', '""', "plain", "true", "3", "null", "(missing)"},
            )
            self.assertEqual(len(rows), 7)

    def test_group_by_kv_preserves_raw_numbers_and_composites(self) -> None:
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
            write_segment(tmp, "tracekit-raw.ndjson", lines)
            reader = Reader(tmp)
            rows = reader.aggregate_groups(
                mode="count", group_by="kv:ratio", top=0)
            self.assertEqual(
                [row.group for row in rows],
                ["(missing)", "0.000001", "0.5", "1000000.0",
                 "123456.789", "1e-7", "1e21", "1e6"])
            self.assertEqual({row.events for row in rows}, {1})
            self.assertEqual(
                {row.group: row.events for row in rows
                 if row.group != "(missing)"},
                {token: 1 for token in tokens})
            for key, want in (
                ("obj", '{"a":"\\u003cx\\u003e","b":2}'),
                ("arr", '[1,"x"]'),
                ("text", '"a b"'),
                ("empty", '""'),
            ):
                with self.subTest(key=key):
                    counts = {
                        row.group: row.events
                        for row in reader.aggregate_groups(
                            mode="count", group_by="kv:" + key, top=0)
                    }
                    self.assertEqual(counts, {"(missing)": 7, want: 1})

    def test_percentiles_empty_and_single_sample(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_segment(tmp, "tracekit-p95.ndjson", [
                wire_line(1, "info", "p.one", {"dur": 42}),
            ])
            reader = Reader(tmp)
            for mode in ("p50", "p90", "p95", "p99"):
                with self.subTest(mode=mode):
                    self.assertEqual(
                        reader.aggregate(mode=mode, field="dur").value, 42)
                    self.assertEqual(
                        reader.aggregate(mode=mode, field="missing").value, 0)

    def test_percentiles_use_nearest_rank(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            write_segment(tmp, "tracekit-p95-20.ndjson", [
                wire_line(i, "info", "p.many", {"dur": i})
                for i in range(1, 101)
            ])
            reader = Reader(tmp)
            for mode, want in (
                ("p50", 50), ("p90", 90), ("p95", 95), ("p99", 99),
            ):
                with self.subTest(mode=mode):
                    self.assertEqual(
                        reader.aggregate(mode=mode, field="dur").value, want)

    def test_group_by_whitespace_is_normalized(self) -> None:
        reader = Reader(self.dir)
        by_level = reader.aggregate_groups(mode="count", group_by="  level  ")
        self.assertTrue(by_level)
        self.assertEqual({row.group_by for row in by_level}, {"level"})

        by_kind = reader.aggregate_groups(mode="count", group_by=" kv: kind ")
        self.assertTrue(by_kind)
        self.assertEqual({row.group_by for row in by_kind}, {"kv:kind"})

    def test_top_zero_and_oversized_top_keep_all_groups(self) -> None:
        reader = Reader(self.dir)
        all_rows = reader.aggregate_groups(mode="count", group_by="kv:kind")
        self.assertEqual(len(all_rows), 3)
        self.assertEqual(
            [row.group for row in reader.aggregate_groups(
                mode="count", group_by="kv:kind", top=0)],
            [row.group for row in all_rows])
        self.assertEqual(
            [row.group for row in reader.aggregate_groups(
                mode="count", group_by="kv:kind", top=99)],
            [row.group for row in all_rows])
        self.assertEqual(
            len(reader.aggregate_groups(mode="count", group_by="kv:kind", top=1)),
            1)

    def test_non_string_field_is_rejected_for_numeric_modes(self) -> None:
        reader = Reader(self.dir)
        for mode in ("sum", "avg", "p50", "p90", "p95", "p99"):
            with self.subTest(mode=mode):
                with self.assertRaises(QueryError):
                    reader.aggregate(mode=mode, field=None)
        # count ignores the field entirely, so a non-string value is harmless.
        counted = reader.aggregate(mode="count", field=None)
        self.assertEqual(counted.field, "")
        self.assertEqual(counted.events, 7)


class AggResultShapeTest(unittest.TestCase):
    def test_scalar_result_omits_group_fields(self) -> None:
        row = AggResult(agg="sum", field="dur", events=2, samples=1,
                        skipped=1, value=1.5)
        self.assertEqual(row.to_dict(), {
            "agg": "sum", "field": "dur", "events": 2,
            "samples": 1, "skipped": 1, "value": 1.5,
        })
        self.assertEqual(json.loads(row.to_json()), row.to_dict())
        self.assertNotIn("group_by", row.to_json())

    def test_grouped_result_keeps_group_fields_in_json_and_csv(self) -> None:
        row = AggResult(agg="count", field="", group_by="level", group="info",
                        events=3, samples=3, value=3)
        self.assertEqual(row.to_dict()["group_by"], "level")
        self.assertEqual(row.to_dict()["group"], "info")
        self.assertEqual(
            row.to_csv_row(),
            ["count", "", "level", "info", "3", "3", "3", "0"],
        )
        rendered = agg_results_to_csv([row])
        self.assertEqual(rendered.splitlines()[0], ",".join(AGG_CSV_HEADER))
        self.assertEqual(rendered.splitlines()[1], "count,,level,info,3,3,3,0")


if __name__ == "__main__":
    unittest.main()
