"""Tests for the Python read-SDK conservative header prefilter (T-57).

The prefilter is a pure optimization: canonical lines proven not to match a
header filter are skipped before ``json.loads``, while every unusual or
malformed line still goes through ``decode_line``. These tests pin functional
equivalence, conservative fallback boundaries, diagnostics/stats and help
function parity with the core Python reader.
"""

from __future__ import annotations

import json
import os
import shutil
import tempfile
import unittest

from tracekit_embed import (
    QueryError,
    QueryFilter,
    decode_line,
    match_event_name,
    query,
    query_with_stats,
    rfc3339_ns,
    scan_with_stats,
)
from tracekit_embed._prefilter import (
    HeaderPrefilter,
    _LEVEL_BYTES,
    _parse_canonical_id,
    make_header_prefilter,
)
from tracekit_embed._schema import try_parse_level


TS = 1_700_000_000_123_456_789


def wire_line(ts_ns=TS, level="info", event="http.request", kv=None,
              trace=1, span=2, parent=0, trunc_kv=False,
              trunc_name=False):
    payload = {
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv if kv is not None else {},
    }
    if trunc_kv:
        payload["trunc_kv"] = True
    if trunc_name:
        payload["trunc_name"] = True
    return json.dumps(payload, ensure_ascii=False, separators=(",", ":"))


def write_raw(directory, name, lines):
    os.makedirs(directory, exist_ok=True)
    path = os.path.join(directory, name)
    with open(path, "wb") as fh:
        for line in lines:
            if isinstance(line, str):
                line = line.encode("utf-8")
            fh.write(line + b"\n")
    return path


def make_payload(ts_ns=TS, level="info", event="http.request", kv=None,
                 trace=1, span=2, parent=0):
    return {
        "v": 1,
        "ts": rfc3339_ns(ts_ns),
        "ts_ns": ts_ns,
        "level": level,
        "trace": "0x%x" % trace if trace else "0",
        "span": "0x%x" % span if span else "0",
        "parent": "0x%x" % parent if parent else "0",
        "event": event,
        "kv": kv if kv is not None else {},
    }


class PrefilterEquivalenceTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-prefilter-")
        reordered = make_payload(level="warn", event="queue.reordered", trace=0x22)
        reordered = {
            "event": reordered["event"],
            "kv": {"n": 1},
            "parent": reordered["parent"],
            "span": reordered["span"],
            "trace": reordered["trace"],
            "level": reordered["level"],
            "ts_ns": reordered["ts_ns"],
            "ts": reordered["ts"],
            "v": 1,
        }
        spaced = json.dumps(
            make_payload(level="error", event="http.spaced", span=0x33),
            ensure_ascii=False, separators=(", ", ": "),
        )
        escaped = wire_line(level="warn", event="http.request").replace(
            '"http.request"', '"http\\u002erequest"', 1)
        unicode_line = json.dumps(
            make_payload(level="warn", event="http.café", trace=0x22),
            ensure_ascii=False, separators=(",", ":"),
        )
        extra = make_payload(level="error", event="queue.extra")
        extra["extra"] = {"nested": [1, 2, 3]}
        duplicate_event = wire_line(level="info", event="queue.lost").replace(
            '"event":"queue.lost"',
            '"event":"queue.lost","event":"http.dup"', 1)
        ts_only = make_payload(ts_ns=0, level="warn", event="http.tsonly")
        ts_only["ts"] = rfc3339_ns(TS + 5_000_000_000)
        self.lines = [
            wire_line(TS, "trace", "db.trace", {"len": 1}, trace=0, span=0, parent=0),
            wire_line(TS + 1, "info", "http.request", {"status": 200},
                      trace=0x1, span=2, parent=0),
            wire_line(TS + 2, "warning", "queue.drop", {"len": 4, "ok": True},
                      trace=0x22, span=0x22, parent=0x1),
            wire_line(TS + 3, "err", "http.fail", {"status": 500, "dur": 1.5,
                                                   "note": "a\"b", "ratio": 0.5},
                      trace=0x33, span=0x44, parent=0x11, trunc_kv=True),
            wire_line(TS + 4, "fatal", "db.critical", {"ok": None},
                      trace=0x44, span=0x55, parent=0, trunc_name=True),
            wire_line(TS + 5, "debug", "queue.enqueue", {"len": 2},
                      trace=0x22, span=0x66, parent=0x22),
            wire_line(TS + 6, "info", "http.request", {}, trace=0x1, span=2,
                      parent=0),
            wire_line(TS + 7, "info", "queue.other", {"note": "ok"},
                      trace=0x22, span=0x77, parent=0x22),
            wire_line(TS + 8, "error", "http.escaped", {"s": "\\u0041"},
                      trace=0x55, span=0x88, parent=0x33),
            json.dumps(reordered, separators=(",", ":")),
            spaced,
            escaped,
            unicode_line,
            json.dumps(extra, separators=(",", ":")),
            duplicate_event,
            wire_line(TS + 9, "warn", "queue.flag", {"n": 9},
                      trace=0x22, span=0x99, parent=0x44, trunc_kv=True,
                      trunc_name=True),
            json.dumps(ts_only, separators=(",", ":")),
            wire_line(TS + 10, "trace", "db.zero", {}, trace=0, span=0,
                      parent=0),
        ]
        write_raw(self.dir, "a.ndjson", self.lines)
        self.decoded = [decode_line(line) for line in self.lines]

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def _assert_filter(self, **kwargs):
        f = QueryFilter(dir=self.dir, **kwargs)
        expected = [ev for ev in self.decoded if f.match(ev)]
        events, stats = query_with_stats(f)
        self.assertEqual(
            [ev.to_dict() for ev in events],
            [ev.to_dict() for ev in expected],
            kwargs,
        )
        self.assertEqual(
            [ev.to_dict() for ev in query(f)],
            [ev.to_dict() for ev in expected],
            kwargs,
        )
        self.assertEqual(stats.to_dict(), {
            "files": 1,
            "index_skipped": 0,
            "lines": len(self.lines),
            "bad_lines": 0,
            "skipped": 0,
            "matched": len(expected),
        }, kwargs)

    def test_header_filters_match_reference(self):
        cases = [
            {"event": "http.request"},
            {"event": "http.*"},
            {"event": "*"},
            {"event": "*drop*"},
            {"event": "http.?equest"},
            {"event": "[h]ttp.*"},
            {"event": "http.*/x"},
            {"event": "queue.*", "min_level": "warn"},
            {"min_level": "warn"},
            {"min_level": "trace"},
            {"levels": ["warn"]},
            {"levels": "warn,error"},
            {"levels": ["fatal", "error"], "min_level": "error"},
            {"since": TS + 2},
            {"until": TS + 3},
            {"since": TS + 2, "until": TS + 8},
            {"since": TS, "until": TS},
            {"trace": "0x22"},
            {"trace": 0},
            {"span": "0x22"},
            {"parent": "0x11"},
            {"parent": 0},
            {"event": "http.*", "kv": ["status>=500"]},
            {"event": "http.*", "min_level": "warn",
             "since": TS + 2, "until": TS + 9, "trace": "0x33"},
            {"event": "queue.*", "levels": ["warn", "fatal"]},
        ]
        for kwargs in cases:
            with self.subTest(kwargs=kwargs):
                self._assert_filter(**kwargs)

    def test_noncanonical_lines_fall_back_without_changing_output(self):
        f = QueryFilter(dir=self.dir, event="http.dup")
        events = query(f)
        self.assertEqual([ev.name for ev in events], ["http.dup"])
        # Reordered / spaced / escaped / unicode lines still decode exactly
        # like decode_line; any unusual shape was not prefiltered away.
        f = QueryFilter(dir=self.dir, event="http.café")
        self.assertEqual([ev.name for ev in query(f)], ["http.café"])
        f = QueryFilter(dir=self.dir, event="queue.reordered")
        self.assertEqual([ev.name for ev in query(f)], ["queue.reordered"])
        f = QueryFilter(dir=self.dir, event="http.spaced")
        self.assertEqual([ev.name for ev in query(f)], ["http.spaced"])
        f = QueryFilter(dir=self.dir, event="http.tsonly",
                        since=TS + 5_000_000_000,
                        until=TS + 5_000_000_000)
        events = query(f)
        self.assertEqual([ev.name for ev in events], ["http.tsonly"])
        self.assertEqual(events[0].ts_ns, TS + 5_000_000_000)


class PrefilterConservativeTest(unittest.TestCase):
    def test_reject_requires_canonical_shape_and_decidable_header(self):
        base = wire_line(event="http.request").encode("utf-8")
        never = QueryFilter(event="never.*")
        pf = HeaderPrefilter(never)
        self.assertTrue(pf.reject(base))

        payload = make_payload(event="http.request")
        reordered = {k: payload[k] for k in reversed(list(payload))}
        spaced = json.dumps(payload, separators=(", ", ": "))
        escaped = wire_line(event="http.request").replace(
            '"http.request"', '"http\\u002erequest"', 1).encode("utf-8")
        nonascii = json.dumps(
            make_payload(event="http.café"), ensure_ascii=False,
            separators=(",", ":")).encode("utf-8")
        extra = dict(payload, extra=1)
        nested = dict(payload, kv={"a": {"b": 1}})
        array_kv = dict(payload, kv={"a": [1, 2]})
        nonascii_kv = json.dumps(
            dict(payload, kv={"note": "café"}), ensure_ascii=False,
            separators=(",", ":")).encode("utf-8")
        float_ts = dict(payload, ts_ns=1.5)
        zero_ts = dict(payload, ts_ns=0, ts=rfc3339_ns(TS))
        duplicate = wire_line(event="http.request").replace(
            '"event":"http.request"',
            '"event":"http.request","event":"http.request"', 1)
        unknown_flag = wire_line(event="http.request")[:-1] + ',"trunc":true}'
        truncated = wire_line(event="http.request")[:-1] + ',"trunc_kv":true}'
        huge_digits = wire_line(event="http.request").replace(
            str(TS), "1" * 5000, 1)
        unusual = [
            json.dumps(reordered, separators=(",", ":")).encode("utf-8"),
            spaced.encode("utf-8"),
            escaped,
            nonascii,
            json.dumps(extra, separators=(",", ":")).encode("utf-8"),
            json.dumps(nested, separators=(",", ":")).encode("utf-8"),
            json.dumps(array_kv, separators=(",", ":")).encode("utf-8"),
            nonascii_kv,
            json.dumps(float_ts, separators=(",", ":")).encode("utf-8"),
            duplicate.encode("utf-8"),
            unknown_flag.encode("utf-8"),
            huge_digits.encode("utf-8"),
            b"not json",
            b"[]",
            base[:-10],
        ]
        for line in unusual:
            with self.subTest(line=line[:80]):
                self.assertFalse(pf.reject(line))
        self.assertTrue(pf.reject(truncated.encode("utf-8")))
        # ts_ns=0 with a non-empty ts needs RFC3339 fallback when a time bound
        # is set; header-only event mismatch is still decidable without it.
        zero_ts_bytes = json.dumps(zero_ts, separators=(",", ":")).encode("utf-8")
        self.assertTrue(pf.reject(zero_ts_bytes))
        self.assertFalse(HeaderPrefilter(QueryFilter(since=TS + 1))
                         .reject(zero_ts_bytes))

        # A known canonical header with an unknown level is not decided by
        # the fast map: decode_line defaults it to INFO only on fallback.
        weird_level = wire_line(level="weird", event="queue.drop").encode("utf-8")
        level_filter = HeaderPrefilter(QueryFilter(min_level="fatal"))
        self.assertFalse(level_filter.reject(weird_level))
        self.assertTrue(HeaderPrefilter(QueryFilter(min_level="warn"))
                        .reject(wire_line(level="info", event="queue.drop")
                                .encode("utf-8")))

        # Escaped-but-ASCII kv values and repeated trunc flags are canonical.
        escaped_kv = wire_line(event="http.request",
                               kv={"note": "a\\\"b"}).encode("utf-8")
        self.assertTrue(pf.reject(escaped_kv))
        self.assertTrue(pf.reject(truncated.encode("utf-8")))

    def test_make_header_prefilter_only_for_header_constraints(self):
        self.assertIsNone(make_header_prefilter(QueryFilter()))
        self.assertIsNone(make_header_prefilter(QueryFilter(kv=["len>=1"])))
        self.assertIsNotNone(make_header_prefilter(QueryFilter(event="http.*")))
        self.assertIsNotNone(make_header_prefilter(QueryFilter(min_level="warn")))
        self.assertIsNotNone(make_header_prefilter(QueryFilter(trace=1)))

    def test_helpers_match_core_parsers(self):
        for raw, expected in _LEVEL_BYTES.items():
            self.assertEqual(try_parse_level(raw.decode("ascii")), expected)
        ids = {
            "0": 0,
            "0x0": 0,
            "42": 42,
            "0x2a": 0x2A,
            "0xdeadBEEF": 0xDEADBEEF,
            "0xffffffffffffffff": 0xFFFFFFFFFFFFFFFF,
        }
        for raw, expected in ids.items():
            self.assertEqual(_parse_canonical_id(raw.encode("ascii")), expected)
        for raw in ("", "0x", "12x", "0x10000000000000000", "-1", "+1"):
            self.assertIsNone(_parse_canonical_id(raw.encode("ascii")))

    def test_event_matcher_parity_for_exact_star_and_complex_globs(self):
        names = [
            "http.request", "http.request/x", "http/request", "queue.drop",
            "db.query", "*", "a*b", "a?b", "a.b", "http..x",
        ]
        patterns = [
            "http.request", "http.*", "*", "*drop*", "**", "http.*/*",
            "http.?equest", "[h]ttp.*", "a\\*b", "no.match", "http.[r]equest",
        ]
        for pattern in patterns:
            pf = HeaderPrefilter(QueryFilter(event=pattern))
            for name in names:
                line = wire_line(event=name).encode("utf-8")
                expected_reject = not match_event_name(pattern, name)
                with self.subTest(pattern=pattern, name=name):
                    self.assertEqual(pf.reject(line), expected_reject)


class PrefilterStatsDiagnosticsTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="tracekit-prefilter-diag-")
        self.path = write_raw(self.dir, "a.ndjson", [
            wire_line(level="info", event="queue.one", trace=1, span=1),
            wire_line(level="info", event="http.reject", trace=2, span=2),
            "not json",
            wire_line(level="warn", event="queue.two", trace=3, span=3),
            wire_line(level="info", event="http.request").replace(
                '"event":"http.request"', '"event":"http\\u002eother"', 1),
            wire_line(level="error", event="queue.three", trace=4, span=4),
            "",
        ])

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_strict_skip_bad_and_counts_are_preserved(self):
        with self.assertRaises(QueryError) as ctx:
            query(QueryFilter(dir=self.dir, event="queue.*"))
        self.assertIn("%s:3:" % self.path, str(ctx.exception))

        events, stats = query_with_stats(self.dir, event="queue.*",
                                         skip_bad=True)
        self.assertEqual([ev.name for ev in events],
                         ["queue.one", "queue.two", "queue.three"])
        self.assertEqual(stats.to_dict(), {
            "files": 1,
            "index_skipped": 0,
            "lines": 6,
            "bad_lines": 1,
            "skipped": 1,
            "matched": 3,
        })

        stream, lazy = scan_with_stats(self.dir, event="queue.*",
                                       skip_bad=True)
        self.assertEqual([ev.name for ev in stream],
                         ["queue.one", "queue.two", "queue.three"])
        self.assertEqual(lazy.to_dict(), stats.to_dict())

    def test_limit_skips_rejected_lines_without_changing_counts(self):
        limit_dir = tempfile.mkdtemp(prefix="tracekit-prefilter-limit-")
        try:
            write_raw(limit_dir, "a.ndjson", [
                wire_line(level="info", event="queue.first", span=1),
                wire_line(level="error", event="http.skip", span=2),
                wire_line(level="warn", event="queue.second", span=3),
                wire_line(level="error", event="http.skip", span=4),
                wire_line(level="error", event="queue.third", span=5),
            ])
            events, stats = query_with_stats(limit_dir, event="queue.*",
                                             limit=2)
            self.assertEqual([ev.name for ev in events],
                             ["queue.first", "queue.second"])
            self.assertEqual(stats.lines, 3)
            self.assertEqual(stats.matched, 2)
            self.assertEqual(stats.bad_lines, 0)
            self.assertEqual(stats.skipped, 0)

            events, stats = query_with_stats(limit_dir, event="queue.*",
                                             limit=1)
            self.assertEqual([ev.name for ev in events], ["queue.first"])
            self.assertEqual((stats.lines, stats.matched), (1, 1))
        finally:
            shutil.rmtree(limit_dir, ignore_errors=True)


if __name__ == "__main__":
    unittest.main()
