"""Shared read-only helpers for the five-project W-T audit scripts.

The downstream repositories are only read through ``git show``/``git ls-tree``;
nothing is checked out, and missing directories are reported as SKIP by the
callers so a tracekit-only CI checkout can still run the checks.
"""

from __future__ import annotations

import json
import re
import subprocess
from pathlib import Path

EVENT_RE = re.compile(r'"([a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+)"')
CATEGORIES = ("A", "B", "C", "D", "E")
SKIP_DIRS = {"vendor", "third_party", "_vendor", "node_modules", ".git"}


def git(repo: Path, *args: str, check: bool = True) -> subprocess.CompletedProcess:
    return subprocess.run(
        ["git", "-C", str(repo), *args],
        capture_output=True,
        text=True,
        check=check,
    )


def rev_exists(repo: Path, rev: str) -> bool:
    return git(repo, "rev-parse", "--verify", f"{rev}^{{commit}}", check=False).returncode == 0


def short(repo: Path, rev: str) -> str:
    return git(repo, "rev-parse", "--short", f"{rev}^{{commit}}").stdout.strip()


def is_ancestor(repo: Path, rev: str, ancestor: str) -> bool:
    return git(repo, "merge-base", "--is-ancestor", rev, ancestor, check=False).returncode == 0


def collect_events(repo: Path, rev: str, paths: list[str]) -> set[str]:
    proc = git(repo, "ls-tree", "-r", "--name-only", rev, "--", *paths)
    events: set[str] = set()
    for name in proc.stdout.splitlines():
        if not name.endswith((".go", ".py")) or name.endswith("_test.go"):
            continue
        if any(part in SKIP_DIRS for part in name.split("/")):
            continue
        body = git(repo, "show", f"{rev}:{name}", check=False)
        if body.returncode != 0:
            continue
        events.update(EVENT_RE.findall(body.stdout))
    return events


def load_json(path: Path) -> dict:
    try:
        with path.open(encoding="utf-8") as handle:
            return json.load(handle)
    except (OSError, json.JSONDecodeError) as exc:
        raise SystemExit(f"{Path(__file__).name}: read {path}: {exc}")
