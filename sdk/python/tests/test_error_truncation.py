"""Error values are bounded so one bad argument cannot flood logs (T-41).

The Go core clips echoed values to 120 UTF-8 bytes and marks the cut with
``...``. The Python SDK exposes the same contract through
``tracekit_embed._errors.error_value`` and applies it to ids, durations, times,
levels, formats, CSV columns, group_by and environment-derived config values.
Filesystem paths stay whole on purpose: an error that cannot name the file is
harder to act on.
"""

from __future__ import annotations

import os
import unittest

from tracekit_embed import (
    Config,
    ExportError,
    QueryError,
    QueryFilter,
    Tracer,
    parse_go_duration,
    parse_id,
    parse_time,
)
from tracekit_embed._errors import MAX_ERROR_VALUE_BYTES, error_value
from tracekit_embed._export import normalize_csv_columns, normalize_export_format

LONG = "x" * 4096


class ErrorValueTest(unittest.TestCase):
    def test_short_values_keep_repr(self) -> None:
        self.assertEqual(error_value("loud"), "'loud'")
        self.assertEqual(error_value(7), "7")

    def test_long_values_are_clipped_and_marked(self) -> None:
        rendered = error_value(LONG)
        self.assertLessEqual(len(rendered.encode("utf-8")), MAX_ERROR_VALUE_BYTES + 2)
        self.assertTrue(rendered.endswith("...'"))
        self.assertNotIn(LONG, rendered)

    def test_utf8_boundary_is_kept(self) -> None:
        rendered = error_value("é" * 200)
        rendered.encode("utf-8")  # must not raise
        self.assertIn("...", rendered)

    def test_huge_int_stays_bounded(self) -> None:
        # Python 3.11+ caps int<->str conversions; error_value must not let
        # that builtin ValueError replace the caller-facing diagnostic.
        rendered = error_value(10 ** 5000)
        self.assertLessEqual(len(rendered.encode("utf-8")), MAX_ERROR_VALUE_BYTES + 2)
        self.assertIn("...", rendered)


class ReadErrorsTest(unittest.TestCase):
    def assert_bounded(self, call, *args, **kwargs) -> str:
        with self.assertRaises(ValueError) as caught:
            call(*args, **kwargs)
        message = str(caught.exception)
        self.assertLessEqual(len(message), 400, message)
        self.assertIn("...", message)
        return message

    def test_parse_id(self) -> None:
        self.assert_bounded(parse_id, LONG)

    def test_parse_id_out_of_range_int(self) -> None:
        self.assert_bounded(parse_id, 10 ** 5000)

    def test_parse_duration(self) -> None:
        self.assert_bounded(parse_go_duration, LONG)

    def test_parse_time(self) -> None:
        self.assert_bounded(parse_time, LONG)

    def test_query_filter_levels(self) -> None:
        with self.assertRaises(QueryError) as caught:
            QueryFilter(min_level=LONG)
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))

        with self.assertRaises(QueryError) as caught:
            QueryFilter(levels=[LONG])
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))


class ExportErrorsTest(unittest.TestCase):
    def test_unknown_format(self) -> None:
        with self.assertRaises(ExportError) as caught:
            normalize_export_format(LONG)
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))

    def test_unknown_csv_column(self) -> None:
        with self.assertRaises(ExportError) as caught:
            normalize_csv_columns([LONG])
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))


class WriterErrorsTest(unittest.TestCase):
    def test_config_min_level(self) -> None:
        with self.assertRaises(ValueError) as caught:
            Tracer(Config(min_level=LONG))
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))

    def test_config_negative_capacity(self) -> None:
        with self.assertRaises(ValueError) as caught:
            Tracer(Config(capacity=-(10 ** 5000)))
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))

    def test_env_level(self) -> None:
        previous = os.environ.get("T41_TRACE_LEVEL")
        os.environ["T41_TRACE_LEVEL"] = LONG
        try:
            with self.assertRaises(ValueError) as caught:
                Config.from_env("T41")
        finally:
            if previous is None:
                os.environ.pop("T41_TRACE_LEVEL", None)
            else:
                os.environ["T41_TRACE_LEVEL"] = previous
        self.assertLessEqual(len(str(caught.exception)), 400)
        self.assertIn("...", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
