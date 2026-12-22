"""T-71: format names normalize consistently across every Python export path."""

from __future__ import annotations

import io
import os
import tempfile
import unittest

from tracekit_embed import (
    EventEncoder,
    ExportError,
    QueryError,
    Reader,
    export,
    export_file,
)


LINE = (
    '{"v":1,"ts":"2026-12-12T00:00:00.5Z",'
    '"ts_ns":1797033600500000000,"level":"info","trace":"0x1",'
    '"span":"0x2","parent":"0","event":"http.request",'
    '"kv":{"a":"first","status":200}}'
)

CASES = [
    ("jsonl", "  JSON  "),
    ("json-array", " Json-Arr "),
    ("csv", " CSV "),
    ("text", "\tText\n"),
    ("table", " TABLE "),
    ("logfmt", "logFMT"),
    ("jsonl", " NDJSON "),
]


class FormatNormalizationTest(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        with open(os.path.join(self.dir, "tracekit-000.ndjson"), "w",
                  encoding="utf-8", newline="\n") as fh:
            fh.write(LINE + "\n")
        self.reader = Reader(self.dir)

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def test_all_python_export_paths_normalize_format_names(self) -> None:
        for canonical, variant in CASES:
            # Canonical baseline from the legacy source-first module export.
            want = io.StringIO()
            export(self.dir, want, format=canonical)
            expected = want.getvalue()
            self.assertTrue(expected)
            self.assertIn("http.request", expected)

            # 1) Legacy module export(source, stream) -> _read.export.
            legacy = io.StringIO()
            export(self.dir, legacy, format=variant)
            self.assertEqual(legacy.getvalue(), expected, variant)

            # 2) Reader.export(stream) and Reader.export(path).
            reader_out = io.StringIO()
            self.reader.export(reader_out, format=variant)
            self.assertEqual(reader_out.getvalue(), expected, variant)
            target = os.path.join(self.dir, "reader-%s.out" % canonical)
            self.reader.export(target, format=variant, overwrite=True)
            with open(target, "r", encoding="utf-8") as fh:
                self.assertEqual(fh.read(), expected, variant)

            # 3) New stream-first module export -> _export.export.
            stream_out = io.StringIO()
            export(stream_out, self.dir, format=variant)
            self.assertEqual(stream_out.getvalue(), expected, variant)

            # 4) EventEncoder directly.
            event = next(iter(self.reader.scan()))
            encoder_out = io.StringIO()
            enc = EventEncoder(encoder_out, format=variant)
            enc.encode(event)
            enc.close()
            self.assertEqual(encoder_out.getvalue(), expected, variant)

            # 5) export_file (streaming temp-file path).
            file_target = os.path.join(self.dir, "file-%s.out" % canonical)
            export_file(file_target, self.dir, format=variant, overwrite=True)
            with open(file_target, "r", encoding="utf-8") as fh:
                self.assertEqual(fh.read(), expected, variant)

    def test_unknown_format_error_preserves_original_value(self) -> None:
        with self.assertRaises(QueryError) as legacy:
            export(self.dir, io.StringIO(), format="  yaml  ")
        self.assertIn("unknown export format", str(legacy.exception))
        self.assertIn("yaml", str(legacy.exception))

        with self.assertRaises(ExportError) as stream:
            export(io.StringIO(), self.dir, format="  yaml  ")
        self.assertIn("unknown export format", str(stream.exception))
        self.assertIn("yaml", str(stream.exception))


if __name__ == "__main__":
    unittest.main()
