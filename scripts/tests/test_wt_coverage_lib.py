"""Unit tests for the read-only W-T audit helpers.

These run offline: they only need Python and git, not the five downstream
checkouts. Run with:

    python3 -m unittest discover -s scripts/tests -t scripts/tests -v
    ./scripts/test-wt-audit.sh
"""

from __future__ import annotations

import copy
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1]
ROOT = SCRIPTS.parent
sys.path.insert(0, str(SCRIPTS))

import wt_coverage_lib as lib  # noqa: E402


def repo_matrix() -> dict:
    return lib.load_json(ROOT / "testdata" / "wt-coverage.json")


def repo_catalog() -> dict:
    return lib.load_json(ROOT / "testdata" / "event-catalog.json")


class EventNameTest(unittest.TestCase):
    def test_accepts_catalog_names(self) -> None:
        for name in ("queue.enqueue", "trace.start", "alert.renewal.failed"):
            self.assertIsNone(lib.event_name_problem(name), name)

    def test_rejects_invalid_names(self) -> None:
        cases = {
            "": "non-empty",
            "Queue.Enqueue": "does not match",
            "single": "does not match",
            "bad..name": "does not match",
            "bad-name": "does not match",
            "a." * 30 + "b": "exceeds",
        }
        for name, needle in cases.items():
            problem = lib.event_name_problem(name)
            self.assertIsNotNone(problem, name)
            self.assertIn(needle, problem)

    def test_rejects_non_strings(self) -> None:
        self.assertIsNotNone(lib.event_name_problem(None))
        self.assertIsNotNone(lib.event_name_problem(1))


class ValidateMatrixTest(unittest.TestCase):
    def test_repository_matrix_is_valid(self) -> None:
        self.assertEqual(lib.validate_matrix(repo_matrix(), repo_catalog()), [])

    def test_unknown_category(self) -> None:
        matrix = copy.deepcopy(repo_matrix())
        matrix["projects"][0]["categories"]["F"] = ["queue.enqueue"]
        problems = lib.validate_matrix(matrix, repo_catalog())
        self.assertTrue(any("unknown category 'F'" in problem for problem in problems), problems)

    def test_duplicate_event_in_category(self) -> None:
        matrix = copy.deepcopy(repo_matrix())
        matrix["projects"][0]["categories"]["A"].append(
            matrix["projects"][0]["categories"]["A"][0]
        )
        problems = lib.validate_matrix(matrix, repo_catalog())
        self.assertTrue(any("duplicate event" in problem for problem in problems), problems)

    def test_duplicate_project(self) -> None:
        matrix = copy.deepcopy(repo_matrix())
        matrix["projects"].append(copy.deepcopy(matrix["projects"][0]))
        problems = lib.validate_matrix(matrix, repo_catalog())
        self.assertTrue(any("duplicate matrix project" in problem for problem in problems), problems)

    def test_bad_revision_and_bool(self) -> None:
        matrix = copy.deepcopy(repo_matrix())
        matrix["projects"][0]["head"] = "zzzzzzz"
        matrix["projects"][0]["reachable_from_main"] = "yes"
        problems = lib.validate_matrix(matrix, repo_catalog())
        self.assertTrue(any("hex revision" in problem for problem in problems), problems)
        self.assertTrue(
            any("reachable_from_main must be a boolean" in problem for problem in problems),
            problems,
        )

    def test_catalog_count_mismatch(self) -> None:
        matrix = copy.deepcopy(repo_matrix())
        matrix["projects"][0]["catalog"]["expected"] += 1
        problems = lib.validate_matrix(matrix, repo_catalog())
        self.assertTrue(any("catalog.expected" in problem for problem in problems), problems)

    def test_missing_catalog_project(self) -> None:
        catalog = copy.deepcopy(repo_catalog())
        catalog["projects"] = catalog["projects"][1:]
        problems = lib.validate_matrix(repo_matrix(), catalog)
        self.assertTrue(any("no matching catalog project" in problem for problem in problems), problems)

    def test_matrix_and_catalog_project_sets_must_match(self) -> None:
        catalog = copy.deepcopy(repo_catalog())
        catalog["projects"][0]["name"] = "extra"
        problems = lib.validate_matrix(repo_matrix(), catalog)
        self.assertTrue(any("!= catalog projects" in problem for problem in problems), problems)

    def test_bad_event_level(self) -> None:
        catalog = copy.deepcopy(repo_catalog())
        catalog["projects"][0]["events"][0]["levels"] = ["loud"]
        problems = lib.validate_matrix(repo_matrix(), catalog)
        self.assertTrue(any("unknown level 'loud'" in problem for problem in problems), problems)


class CollectEventsTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.repo = Path(self._tmp.name)
        self.git("init", "-q")
        self.git("config", "user.email", "t40@example.invalid")
        self.git("config", "user.name", "T-40")

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def git(self, *args: str) -> None:
        subprocess.run(
            ["git", "-C", str(self.repo), *args],
            check=True,
            capture_output=True,
            text=True,
        )

    def write(self, rel: str, body: str) -> None:
        path = self.repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(body, encoding="utf-8")

    def test_collects_production_events_and_skips_noise(self) -> None:
        self.write("src/a.go", 'tracing.Emit(ctx, "queue.enqueue")\n')
        self.write("src/a_test.go", 'tracing.Emit(ctx, "test.only")\n')
        self.write("vendor/dep/b.go", 'tracing.Emit(ctx, "vendor.event")\n')
        self.write("src/b.py", 'trace_emit("session.start")\n')
        self.write("README.md", '"not.an.event"\n')
        self.git("add", ".")
        self.git("commit", "-q", "-m", "fixture")

        events = lib.collect_events(self.repo, "HEAD", ["."])
        self.assertEqual(events, {"queue.enqueue", "session.start"})

    def test_source_paths_limit_the_scan(self) -> None:
        self.write("src/a.go", 'tracing.Emit(ctx, "queue.enqueue")\n')
        self.write("other/b.go", 'tracing.Emit(ctx, "other.event")\n')
        self.git("add", ".")
        self.git("commit", "-q", "-m", "fixture")

        self.assertEqual(lib.collect_events(self.repo, "HEAD", ["src"]), {"queue.enqueue"})


class LoadJSONTest(unittest.TestCase):
    def test_missing_file_is_a_clean_exit(self) -> None:
        with self.assertRaises(SystemExit) as ctx:
            lib.load_json(ROOT / "testdata" / "does-not-exist.json")
        self.assertIn("read", str(ctx.exception))

    def test_invalid_json_is_a_clean_exit(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "bad.json"
            path.write_text("{not json", encoding="utf-8")
            with self.assertRaises(SystemExit) as ctx:
                lib.load_json(path)
            self.assertIn("read", str(ctx.exception))


if __name__ == "__main__":
    unittest.main()
