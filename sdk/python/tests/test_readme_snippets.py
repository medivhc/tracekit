"""Keep the README quickstart executable, not just illustrative (T18).

Readers copy fenced snippets out of ``sdk/python/README.md``. This test compiles
every Python block and actually runs the two self-contained quickstart snippets
in a temporary directory, then asserts the promises made in the surrounding
prose (persisted files and event names). Bash blocks are checked for stale
example paths.
"""

from __future__ import annotations

import os
import pathlib
import re
import subprocess
import sys
import tempfile
import unittest

from tracekit_embed import Reader

PACKAGE = pathlib.Path(__file__).resolve().parents[1]
ROOT = PACKAGE.parents[1]
README = PACKAGE / "README.md"

PYTHON_BLOCK = re.compile(r"```python\n(.*?)\n```", re.S)
BASH_BLOCK = re.compile(r"```bash\n(.*?)\n```", re.S)
EXAMPLE_PATH = re.compile(r"(sdk/python/(?:examples|bench)/[\w./-]+\.py)")


def _env() -> dict:
    env = {}
    for key, value in os.environ.items():
        if key.startswith("TRACEKIT_"):
            continue
        env[key] = value
    env["PYTHONPATH"] = str(PACKAGE) + (
        os.pathsep + env["PYTHONPATH"] if env.get("PYTHONPATH") else ""
    )
    return env


def _run_block(code: str, directory: str) -> subprocess.CompletedProcess:
    script = os.path.join(directory, "readme_snippet.py")
    with open(script, "w", encoding="utf-8") as fh:
        fh.write(code + "\n")
    return subprocess.run(
        [sys.executable, script],
        cwd=directory,
        env=_env(),
        capture_output=True,
        text=True,
        timeout=120,
    )


class ReadmeSnippetTest(unittest.TestCase):
    def setUp(self) -> None:
        self.text = README.read_text(encoding="utf-8")
        self.blocks = PYTHON_BLOCK.findall(self.text)

    def test_readme_has_runnable_python_blocks(self) -> None:
        self.assertGreaterEqual(len(self.blocks), 2)

    def test_every_python_block_compiles(self) -> None:
        for index, code in enumerate(self.blocks):
            with self.subTest(block=index):
                compile(code, "README.md#python-block-%d" % index, "exec")

    def test_minimal_quickstart_runs_as_documented(self) -> None:
        block = self._single("from tracekit_embed import new, Int")
        with tempfile.TemporaryDirectory() as tmp:
            proc = _run_block(block, tmp)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            reader = Reader(os.path.join(tmp, "out"))
            self.assertTrue(reader.files(), "minimal snippet wrote no segments")
            names = [event.name for event in reader.query()]
            self.assertIn("cert.renew.start", names)
            self.assertIn("cert.renew.retry", names)

    def test_explicit_config_quickstart_runs_as_documented(self) -> None:
        block = self._single('Config(dir="./out", service="certwarden-agent")')
        with tempfile.TemporaryDirectory() as tmp:
            proc = _run_block(block, tmp)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            reader = Reader(os.path.join(tmp, "out"))
            self.assertTrue(reader.files(), "explicit snippet wrote no segments")
            names = [event.name for event in reader.query()]
            self.assertIn("cert.renew.start", names)
            self.assertIn("cert.renew.done", names)
            self.assertIn("span.end", names)
            done = reader.query(event="cert.renew.done")[0]
            self.assertIsInstance(done.kv.get("dur"), int)

    def test_documented_example_paths_exist(self) -> None:
        paths = set()
        for block in BASH_BLOCK.findall(self.text):
            paths.update(EXAMPLE_PATH.findall(block))
        self.assertTrue(paths, "README has no example commands to check")
        for relative in sorted(paths):
            with self.subTest(path=relative):
                self.assertTrue(
                    (ROOT / relative).is_file(), "%s is referenced but missing" % relative
                )

    def _single(self, needle: str) -> str:
        matches = [code for code in self.blocks if needle in code]
        self.assertEqual(
            len(matches), 1, "expected exactly one README block containing %r" % needle
        )
        return matches[0]


if __name__ == "__main__":
    unittest.main()
