"""Offline tests for the docsite performance budget (T-40)."""

from __future__ import annotations

import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(SCRIPTS))

import docsite_budget as budget  # noqa: E402


def write_page(site: Path, name: str, size: int) -> None:
    path = site / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"x" * size)


class MeasureSiteTest(unittest.TestCase):
    def test_counts_html_and_finds_largest(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = Path(tmp)
            write_page(site, "index.html", 100)
            write_page(site, "guide/index.html", 300)
            write_page(site, "assets/logo.svg", 10_000)  # not HTML
            metrics = budget.measure_site(site)
        self.assertEqual(metrics.pages, 2)
        self.assertEqual(metrics.html_bytes, 400)
        self.assertEqual(metrics.largest_page, "guide/index.html")
        self.assertEqual(metrics.largest_bytes, 300)
        self.assertAlmostEqual(metrics.mib, 400 / budget.MIB)

    def test_missing_site_is_an_error(self) -> None:
        with self.assertRaises(FileNotFoundError):
            budget.measure_site(Path(tempfile.gettempdir()) / "no-such-site-t40")


class CheckBudgetTest(unittest.TestCase):
    def metrics(self, **kwargs):
        values = dict(pages=100, html_bytes=10 * budget.MIB,
                      largest_page="benchmarks/index.html",
                      largest_bytes=budget.MIB // 2, seconds=2.0)
        values.update(kwargs)
        return budget.SiteMetrics(**values)

    def test_within_budget(self) -> None:
        self.assertEqual(budget.check_budget(self.metrics(), budget.Limits()), [])

    def test_each_budget_fails_independently(self) -> None:
        limits = budget.Limits(max_seconds=1.0, max_site_mib=5.0,
                               max_page_mib=0.25, min_pages=200)
        problems = budget.check_budget(self.metrics(), limits)
        joined = "\n".join(problems)
        self.assertIn("only 100 generated pages", joined)
        self.assertIn("build took 2.0s", joined)
        self.assertIn("HTML totals 10.0 MiB", joined)
        self.assertIn("single-page budget", joined)

    def test_largest_page_name_is_reported(self) -> None:
        problems = budget.check_budget(
            self.metrics(largest_page="benchmarks/index.html",
                         largest_bytes=3 * budget.MIB),
            budget.Limits(max_page_mib=1.0),
        )
        self.assertTrue(any("benchmarks/index.html" in problem for problem in problems))


class LimitsTest(unittest.TestCase):
    def test_defaults(self) -> None:
        limits = budget.Limits.from_env({})
        self.assertEqual(limits, budget.Limits())

    def test_environment_overrides(self) -> None:
        limits = budget.Limits.from_env({
            "DOCSITE_MAX_SECONDS": "30",
            "DOCSITE_MAX_SITE_MB": "20",
            "DOCSITE_MAX_PAGE_MB": "1.5",
            "DOCSITE_MIN_PAGES": "90",
        })
        self.assertEqual(limits, budget.Limits(30.0, 20.0, 1.5, 90))

    def test_invalid_values_exit_cleanly(self) -> None:
        with self.assertRaises(SystemExit) as ctx:
            budget.Limits.from_env({"DOCSITE_MAX_SECONDS": "fast"})
        self.assertIn("not a number", str(ctx.exception))
        with self.assertRaises(SystemExit) as ctx:
            budget.Limits.from_env({"DOCSITE_MAX_SITE_MB": "0"})
        self.assertIn("must be positive", str(ctx.exception))


if __name__ == "__main__":
    unittest.main()
