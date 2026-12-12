"""Read-side error messages name the field, the file and the fix (T17).

The writer-side diagnostics were tightened in t16. These cases cover the read
SDK and the three symptoms documented in ``docs/sdk-quickstart.md`` §7.1:
missing payloads/fields, a file passed as a directory, and malformed NDJSON.
"""

from __future__ import annotations

import json
import os
import tempfile
import unittest

from tracekit_embed import (
    MAX_LINE_BYTES,
    QueryError,
    QueryFilter,
    Reader,
    aggregate,
    decode_line,
    parse_kv_filter,
)


class DecodeErrorTest(unittest.TestCase):
    def test_empty_and_non_object_lines_name_the_wire_format(self) -> None:
        with self.assertRaises(QueryError) as empty:
            decode_line("")
        self.assertIn("NDJSON", str(empty.exception))
        self.assertIn("one JSON object per line", str(empty.exception))

        for line in ("[]", '"text"', "42"):
            with self.subTest(line=line):
                with self.assertRaises(QueryError) as caught:
                    decode_line(line)
                message = str(caught.exception)
                self.assertIn("JSON object", message)
                self.assertIn(type(json.loads(line)).__name__, message)

    def test_invalid_json_names_the_line_format(self) -> None:
        with self.assertRaises(QueryError) as caught:
            decode_line("{not json")
        message = str(caught.exception)
        self.assertIn("invalid NDJSON", message)
        self.assertIn("one compact JSON object per line", message)


class FilterErrorTest(unittest.TestCase):
    def test_empty_kv_filter_names_the_grammar(self) -> None:
        with self.assertRaises(QueryError) as caught:
            parse_kv_filter("")
        message = str(caught.exception)
        self.assertIn("empty kv filter", message)
        self.assertIn("key=value", message)
        self.assertIn("key>=number", message)

    def test_unknown_min_level_names_the_field(self) -> None:
        with self.assertRaises(QueryError) as caught:
            QueryFilter(min_level="loud")
        message = str(caught.exception)
        self.assertIn("min_level", message)
        self.assertIn("trace|debug|info|warn|error|fatal", message)

    def test_relative_time_error_names_the_field(self) -> None:
        with self.assertRaises(QueryError) as caught:
            QueryFilter(since="sometime")
        message = str(caught.exception)
        self.assertIn("since:", message)
        self.assertIn("RFC3339", message)
        self.assertIn("10m", message)


class ReaderErrorTest(unittest.TestCase):
    def test_file_passed_as_dir_names_reader_files(self) -> None:
        with tempfile.NamedTemporaryFile(suffix=".ndjson") as fh:
            with self.assertRaises(QueryError) as caught:
                Reader(fh.name).query()
        message = str(caught.exception)
        self.assertIn("is a file", message)
        self.assertIn("Reader(files=[...])", message)

    def test_oversized_line_names_skip_bad(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "tracekit-1.ndjson")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write("x" * (MAX_LINE_BYTES + 1) + "\n")
            with self.assertRaises(QueryError) as caught:
                list(Reader(tmp).scan())
        message = str(caught.exception)
        self.assertIn("tracekit-1.ndjson:1", message)
        self.assertIn("line exceeds", message)
        self.assertIn("skip_bad=True", message)

    def test_aggregate_empty_field_names_the_fix(self) -> None:
        with self.assertRaises(QueryError) as caught:
            aggregate(field="")
        message = str(caught.exception)
        self.assertIn("agg field", message)
        self.assertIn("field='dur'", message)


if __name__ == "__main__":
    unittest.main()
