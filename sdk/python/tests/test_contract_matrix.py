"""Cross-surface contract matrix for the Python SDK.

``testdata/contract-matrix.json`` is shared with the Go core, Go SDK and CLI
tests. Keeping the same fixture means a changed field-operator/level semantic
must be updated (and pass) on every surface at once.
"""

from __future__ import annotations

import json
import os
import tempfile
import unittest
from pathlib import Path

from tracekit_embed import (
    MAX_LINE_BYTES,
    Config,
    ErrClosed,
    ErrInvalidConfig,
    QueryError,
    Span,
    Tracer,
    encode_event,
    load_events,
    match_kv,
    parse_duration,
    parse_kv_filter,
    rfc3339_ns,
    scan,
    try_parse_level,
)
from tracekit_embed._schema import Field


REPO_ROOT = Path(__file__).resolve().parents[3]
MATRIX = json.loads(
    (REPO_ROOT / "testdata" / "contract-matrix.json").read_text(encoding="utf-8")
)
EVENTS = MATRIX["events"]
LEVEL_NAMES = ("trace", "debug", "info", "warn", "error", "fatal")


def _sorted_ids(items):
    return sorted(items)


def _span(event) -> Span:
    return Span(
        trace_id=int(event["trace"], 0),
        id=int(event["span"], 0),
        parent_id=int(event["parent"], 0),
    )


def _write_matrix_events(directory: str) -> None:
    """Write the fixture events with their fixed timestamps."""
    lines = []
    for event in EVENTS:
        payload = {
            "v": 1,
            "ts": rfc3339_ns(event["ts_ns"]),
            "ts_ns": event["ts_ns"],
            "level": event["level"],
            "trace": event["trace"],
            "span": event["span"],
            "parent": event["parent"],
            "event": event["event"],
            "kv": event.get("kv") or {},
        }
        lines.append(json.dumps(payload, ensure_ascii=False, separators=(",", ":")))
    with open(os.path.join(directory, "contract.ndjson"), "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(lines) + "\n")


def _write_encoded(directory: str) -> None:
    """Write the fixture with the Python encoder (current timestamps, fixed ids)."""
    lines = []
    for event in EVENTS:
        level = try_parse_level(event["level"])
        fields = [Field(str(k), v) for k, v in (event.get("kv") or {}).items()]
        lines.append(encode_event(_span(event), level, event["event"], fields))
    with open(os.path.join(directory, "contract-python.ndjson"), "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(lines) + "\n")


def _event_line(event) -> str:
    """Serialize a fixture event using only canonical wire fields."""
    payload = {
        "v": 1,
        "ts": rfc3339_ns(event["ts_ns"]),
        "ts_ns": event["ts_ns"],
        "level": event["level"],
        "trace": event["trace"],
        "span": event["span"],
        "parent": event["parent"],
        "event": event["event"],
        "kv": event.get("kv") or {},
    }
    return json.dumps(payload, ensure_ascii=False, separators=(",", ":"))


def _by_span():
    return {int(event["span"], 0): event["id"] for event in EVENTS}


class FieldOperatorMatrixTest(unittest.TestCase):
    def test_python_parser_matches_shared_matrix(self) -> None:
        for case in MATRIX["field_operators"]:
            with self.subTest(case=case["id"]):
                filters = [parse_kv_filter(text) for text in case["filters"]]
                got = [
                    event["id"]
                    for event in EVENTS
                    if all(match_kv(event.get("kv") or {}, f) for f in filters)
                ]
                self.assertEqual(_sorted_ids(got), _sorted_ids(case["want"]))

    def test_double_equals_is_equality(self) -> None:
        self.assertEqual(parse_kv_filter("status==500").op, "")
        self.assertEqual(parse_kv_filter("status==500").value, "500")
        self.assertEqual(parse_kv_filter("path==/api/x").value, "/api/x")

    def test_invalid_kv_grammar(self) -> None:
        for text in ("", "=x", "k~"):
            with self.subTest(text=text):
                with self.assertRaises(ValueError):
                    parse_kv_filter(text)

    def test_duration_comparison_uses_nanoseconds(self) -> None:
        kv = {"dur": 1_500_000}
        self.assertTrue(match_kv(kv, parse_kv_filter("dur>=1ms")))
        self.assertTrue(match_kv(kv, parse_kv_filter("dur<2ms")))
        self.assertFalse(match_kv(kv, parse_kv_filter("dur>=2ms")))
        self.assertEqual(parse_duration("1h30m"), 5400.0)


class LevelMatrixTest(unittest.TestCase):
    def test_levels_match_shared_matrix(self) -> None:
        for case in MATRIX["levels"]:
            with self.subTest(input=case["input"]):
                parsed = try_parse_level(case["input"])
                if case["wire"]:
                    self.assertIsNotNone(parsed)
                    self.assertEqual(parsed.wire, case["wire"])
                else:
                    self.assertIsNone(parsed)


class EncodingMatrixTest(unittest.TestCase):
    def test_encoder_preserves_matrix_events(self) -> None:
        for event in EVENTS:
            with self.subTest(event=event["id"]):
                level = try_parse_level(event["level"])
                self.assertIsNotNone(level)
                fields = [Field(str(k), v) for k, v in (event.get("kv") or {}).items()]
                decoded = json.loads(encode_event(_span(event), level, event["event"], fields))
                self.assertEqual(decoded["v"], 1)
                self.assertEqual(decoded["event"], event["event"])
                self.assertEqual(decoded["level"], event["level"])
                self.assertEqual(decoded["trace"], event["trace"])
                self.assertEqual(decoded["span"], event["span"])
                self.assertEqual(decoded["parent"], event["parent"])
                self.assertEqual(decoded["kv"], event.get("kv") or {})

    def test_encoded_events_match_field_cases(self) -> None:
        by_span = _by_span()
        with tempfile.TemporaryDirectory() as tmp:
            _write_encoded(tmp)
            for case in MATRIX["field_operators"]:
                with self.subTest(case=case["id"]):
                    got = [
                        by_span[ev.span_id]
                        for ev in scan(tmp, kv=case["filters"])
                        if ev.span_id in by_span
                    ]
                    self.assertEqual(_sorted_ids(got), _sorted_ids(case["want"]))

    def test_encoded_events_match_patterns_and_levels(self) -> None:
        by_span = _by_span()
        ranks = {name: index for index, name in enumerate(LEVEL_NAMES)}
        with tempfile.TemporaryDirectory() as tmp:
            _write_encoded(tmp)
            for case in MATRIX["event_patterns"]:
                with self.subTest(pattern=case["filter"]):
                    got = [
                        by_span[ev.span_id]
                        for ev in scan(tmp, event=case["filter"])
                        if ev.span_id in by_span
                    ]
                    self.assertEqual(_sorted_ids(got), _sorted_ids(case["want"]))

            for case in MATRIX["levels"]:
                if not case["wire"]:
                    continue
                with self.subTest(level=case["input"]):
                    want = [
                        event["id"]
                        for event in EVENTS
                        if ranks[event["level"]] >= ranks[case["wire"]]
                    ]
                    got = [
                        by_span[ev.span_id]
                        for ev in scan(tmp, min_level=case["input"])
                        if ev.span_id in by_span
                    ]
                    self.assertEqual(_sorted_ids(got), _sorted_ids(want))


class TimeAndIdentityMatrixTest(unittest.TestCase):
    def test_inclusive_time_window(self) -> None:
        by_span = _by_span()
        with tempfile.TemporaryDirectory() as tmp:
            _write_matrix_events(tmp)
            since = EVENTS[1]["ts_ns"]
            until = EVENTS[2]["ts_ns"]
            got = [
                by_span[ev.span_id]
                for ev in scan(tmp, since=since, until=until)
                if ev.span_id in by_span
            ]
            self.assertEqual(
                _sorted_ids(got), _sorted_ids([EVENTS[1]["id"], EVENTS[2]["id"]])
            )

    def test_trace_and_span_filters(self) -> None:
        by_span = _by_span()
        with tempfile.TemporaryDirectory() as tmp:
            _write_matrix_events(tmp)
            traced = [
                by_span[ev.span_id]
                for ev in scan(tmp, trace=EVENTS[0]["trace"])
                if ev.span_id in by_span
            ]
            self.assertEqual(
                _sorted_ids(traced), _sorted_ids([EVENTS[0]["id"], EVENTS[1]["id"]])
            )
            spanned = [
                by_span[ev.span_id]
                for ev in scan(tmp, span=EVENTS[2]["span"])
                if ev.span_id in by_span
            ]
            self.assertEqual(spanned, [EVENTS[2]["id"]])


class StreamingBoundaryTest(unittest.TestCase):
    def test_partial_file_line_is_ignored(self) -> None:
        good = EVENTS[0]
        with tempfile.TemporaryDirectory() as tmp:
            with open(os.path.join(tmp, "a.ndjson"), "w", encoding="utf-8") as fh:
                fh.write(_event_line(good) + "\n" + '{"partial":true}')
            self.assertEqual([ev.name for ev in scan(tmp)], [good["event"]])

    def test_malformed_line_reports_path_and_line(self) -> None:
        good = EVENTS[0]
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "a.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(_event_line(good) + "\nnot json\n")
            with self.assertRaises(QueryError) as caught:
                list(scan(tmp))
            message = str(caught.exception)
            self.assertIn("a.ndjson:2:", message)
            kept = [ev.name for ev in scan(tmp, skip_bad=True)]
            self.assertEqual(kept, [good["event"]])

    def test_line_limit_includes_newline(self) -> None:
        prefix = '{"v":1,"ts_ns":1,"level":"info","trace":"0x1","span":"0x1","parent":"0","event":"max","kv":{"blob":"'
        suffix = '"}}'

        def line(content_len: int) -> str:
            return prefix + ("x" * (content_len - len(prefix) - len(suffix))) + suffix

        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "a.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(line(MAX_LINE_BYTES - 1) + "\n")
            self.assertEqual(len(list(scan(tmp))), 1)

            with open(path, "w", encoding="utf-8") as fh:
                fh.write(line(MAX_LINE_BYTES) + "\n")
            with self.assertRaises(QueryError) as caught:
                list(scan(tmp))
            self.assertIn("line exceeds", str(caught.exception))
            self.assertIn(str(MAX_LINE_BYTES), str(caught.exception))
            self.assertEqual(list(scan(tmp, skip_bad=True)), [])

    def test_crlf_blank_lines_and_limit_across_files(self) -> None:
        first = _event_line(EVENTS[0])
        second = _event_line(EVENTS[1])
        with tempfile.TemporaryDirectory() as tmp:
            with open(os.path.join(tmp, "a.ndjson"), "w", encoding="utf-8", newline="") as fh:
                fh.write("\n" + first + "\r\n\r\n")
            with open(os.path.join(tmp, "b.ndjson"), "w", encoding="utf-8", newline="") as fh:
                fh.write(second + "\r\n")
            self.assertEqual(len(list(scan(tmp))), 2)
            names = [ev.name for ev in scan(tmp, limit=1)]
            self.assertEqual(names, [EVENTS[0]["event"]])

    def test_load_events_is_lenient_and_ignores_partial_line(self) -> None:
        good = EVENTS[0]
        with tempfile.TemporaryDirectory() as tmp:
            with open(os.path.join(tmp, "a.ndjson"), "w", encoding="utf-8") as fh:
                fh.write(_event_line(good) + "\nnot json\n" + '{"partial":true')
            loaded = load_events(tmp)
            self.assertEqual([ev["event"] for ev in loaded], [good["event"]])
        self.assertEqual(load_events(os.path.join(tmp, "missing.ndjson")), [])


class ErrorSemanticsTest(unittest.TestCase):
    def test_invalid_config_is_sentinel(self) -> None:
        for cfg in (
            Config(capacity=-1),
            Config(segment_bytes=-1),
            Config(flush_interval=-1),
        ):
            with self.subTest(cfg=cfg):
                with self.assertRaises(ErrInvalidConfig) as caught:
                    Tracer(cfg)
                # Backward compatible with code that caught ValueError.
                self.assertIsInstance(caught.exception, ValueError)

    def test_env_config_errors_are_sentinel(self) -> None:
        cases = {
            "PYBAD_TRACE_LEVEL": "loud",
            "PYBAD_TRACE_CAPACITY": "many",
            "PYBAD_TRACE_SEGMENT_BYTES": "-1",
            "PYBAD_TRACE_FLUSH": "0",
        }
        for key, value in cases.items():
            with self.subTest(key=key):
                old = os.environ.get(key)
                os.environ[key] = value
                try:
                    with self.assertRaises(ErrInvalidConfig) as caught:
                        Config.from_env("PYBAD")
                    self.assertIn(key, str(caught.exception))
                finally:
                    if old is None:
                        os.environ.pop(key, None)
                    else:
                        os.environ[key] = old

    def test_close_and_flush_semantics(self) -> None:
        tracer = Tracer(Config(service="contract", dir=""))
        tracer.close()
        self.assertFalse(tracer.enabled)
        self.assertTrue(tracer.stats().closed)
        with self.assertRaises(ErrClosed):
            tracer.flush()
        rejected = tracer.stats().rejected
        tracer.emit(2, "after.close")
        self.assertEqual(tracer.stats().rejected, rejected + 1)
        tracer.close()  # idempotent

    def test_disabled_is_noop(self) -> None:
        tracer = Tracer(Config(disabled=True, dir="./should-not-exist"))
        self.assertFalse(tracer.enabled)
        tracer.emit(4, "noop")
        self.assertEqual(tracer.snapshot(), [])
        tracer.flush()
        tracer.close()


if __name__ == "__main__":
    unittest.main()
