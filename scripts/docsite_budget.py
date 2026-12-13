#!/usr/bin/env python3
"""Build the documentation site and enforce its size/time budget (T-40).

``scripts/verify-docsite.sh`` used to check only that mkdocs produced
``site/index.html``. This helper adds the performance guard: it times the
strict build, measures the generated HTML, and fails when the site grows past
the checked-in thresholds or silently loses pages.

The measurement/check functions are pure enough to unit test offline; the
module only needs mkdocs when it actually builds. Run:

    python3 scripts/docsite_budget.py --root .
    python3 scripts/docsite_budget.py --no-build --site site

Thresholds come from the environment so CI can tighten them without editing
the script:

    DOCSITE_MAX_SECONDS   wall-clock build budget (default 120)
    DOCSITE_MAX_SITE_MB   total generated HTML budget (default 48)
    DOCSITE_MAX_PAGE_MB   largest single HTML page (default 2)
    DOCSITE_MIN_PAGES     minimum generated pages (default 80)
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Dict, List, Mapping, Optional

MIB = 1024 * 1024


@dataclass(frozen=True)
class Limits:
    """Checked-in docsite budget, overridable through the environment."""

    max_seconds: float = 120.0
    max_site_mib: float = 48.0
    max_page_mib: float = 2.0
    min_pages: int = 80

    @classmethod
    def from_env(cls, environ: Optional[Mapping[str, str]] = None) -> "Limits":
        env = os.environ if environ is None else environ
        return cls(
            max_seconds=_env_number(env, "DOCSITE_MAX_SECONDS", cls.max_seconds),
            max_site_mib=_env_number(env, "DOCSITE_MAX_SITE_MB", cls.max_site_mib),
            max_page_mib=_env_number(env, "DOCSITE_MAX_PAGE_MB", cls.max_page_mib),
            min_pages=int(_env_number(env, "DOCSITE_MIN_PAGES", cls.min_pages)),
        )


@dataclass(frozen=True)
class SiteMetrics:
    """What one built ``site/`` directory contains."""

    pages: int
    html_bytes: int
    largest_page: str
    largest_bytes: int
    seconds: float = 0.0

    @property
    def mib(self) -> float:
        return self.html_bytes / MIB


def measure_site(site: Path, seconds: float = 0.0) -> SiteMetrics:
    """Count generated HTML pages and find the heaviest one."""
    site = Path(site)
    if not site.is_dir():
        raise FileNotFoundError("site directory %s does not exist" % site)
    pages = 0
    total = 0
    largest_name = ""
    largest_bytes = 0
    for path in sorted(site.rglob("*.html")):
        size = path.stat().st_size
        pages += 1
        total += size
        if size > largest_bytes:
            largest_name = path.relative_to(site).as_posix()
            largest_bytes = size
    return SiteMetrics(
        pages=pages,
        html_bytes=total,
        largest_page=largest_name,
        largest_bytes=largest_bytes,
        seconds=seconds,
    )


def check_budget(metrics: SiteMetrics, limits: Limits) -> List[str]:
    """Return one human-readable problem per exceeded budget."""
    problems: List[str] = []
    if metrics.pages < limits.min_pages:
        problems.append(
            "only %d generated pages, want at least %d"
            % (metrics.pages, limits.min_pages)
        )
    if metrics.seconds > limits.max_seconds:
        problems.append(
            "build took %.1fs, budget is %.1fs"
            % (metrics.seconds, limits.max_seconds)
        )
    if metrics.mib > limits.max_site_mib:
        problems.append(
            "HTML totals %.1f MiB, budget is %.1f MiB"
            % (metrics.mib, limits.max_site_mib)
        )
    if metrics.largest_bytes > limits.max_page_mib * MIB:
        problems.append(
            "%s is %.1f MiB, single-page budget is %.1f MiB"
            % (metrics.largest_page, metrics.largest_bytes / MIB, limits.max_page_mib)
        )
    return problems


def build_site(root: Path) -> float:
    """Run the same strict build as CI and return the wall-clock duration."""
    start = time.monotonic()
    subprocess.run(
        [sys.executable, "-m", "mkdocs", "build", "--strict", "--clean"],
        cwd=str(root),
        check=True,
    )
    return time.monotonic() - start


def _env_number(env: Mapping[str, str], key: str, default: float) -> float:
    raw = env.get(key)
    if raw is None or not raw.strip():
        return float(default)
    try:
        value = float(raw)
    except ValueError:
        raise SystemExit("%s=%r is not a number" % (key, raw)) from None
    if value <= 0:
        raise SystemExit("%s=%r must be positive" % (key, raw))
    return value


def main(argv: Optional[List[str]] = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", default=".", help="repository root (default .)")
    parser.add_argument("--site", default="", help="site directory (default <root>/site)")
    parser.add_argument(
        "--no-build",
        action="store_true",
        help="measure an existing site directory without running mkdocs",
    )
    parser.add_argument(
        "--seconds",
        type=float,
        default=0.0,
        help="recorded build time for --no-build",
    )
    args = parser.parse_args(argv)

    root = Path(args.root).resolve()
    site = Path(args.site).resolve() if args.site else root / "site"
    limits = Limits.from_env()

    seconds = args.seconds
    if not args.no_build:
        seconds = build_site(root)
    metrics = measure_site(site, seconds)
    print(
        "docsite: %d pages, %.1f MiB HTML, largest %s (%.1f MiB), built in %.2fs"
        % (
            metrics.pages,
            metrics.mib,
            metrics.largest_page or "-",
            metrics.largest_bytes / MIB,
            metrics.seconds,
        )
    )
    problems = check_budget(metrics, limits)
    if problems:
        print("docsite: performance budget exceeded", file=sys.stderr)
        for problem in problems:
            print("  - " + problem, file=sys.stderr)
        return 1
    print(
        "docsite: within budget (pages>=%d, <=%.0fs, <=%.0f MiB, page<=%.1f MiB)"
        % (
            limits.min_pages,
            limits.max_seconds,
            limits.max_site_mib,
            limits.max_page_mib,
        )
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
