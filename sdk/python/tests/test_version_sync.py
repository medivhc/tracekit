"""Keep the Python SDK version pinned to the cross-language canonical file.

``sdk/VERSION`` is the single source of truth read by the release metadata
test. This test checks the runtime value Python services actually report, and
-- when ``TRACEKIT_BIN`` is set, as it is in CI -- that the CLI reports the
same version.
"""

from __future__ import annotations

import os
import pathlib
import subprocess
import unittest

from tracekit_embed import VERSION, __version__

ROOT = pathlib.Path(__file__).resolve().parents[3]
CANONICAL = ROOT / "sdk" / "VERSION"


class VersionSyncTest(unittest.TestCase):
    def test_canonical_file_matches_python_runtime(self) -> None:
        canonical = CANONICAL.read_text(encoding="utf-8").strip()
        self.assertRegex(canonical, r"^\d+\.\d+\.\d+$")
        self.assertEqual(VERSION, canonical)
        self.assertEqual(__version__, canonical)

    def test_cli_reports_the_same_version(self) -> None:
        binary = os.environ.get("TRACEKIT_BIN", "").strip()
        if not binary:
            self.skipTest("TRACEKIT_BIN is not set")
        canonical = CANONICAL.read_text(encoding="utf-8").strip()
        output = subprocess.check_output([binary, "version"], text=True).strip()
        self.assertEqual(output, "tracekit " + canonical)


if __name__ == "__main__":
    unittest.main()
