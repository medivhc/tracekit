#!/usr/bin/env python3
"""Re-run the T-31 five-project W-T coverage audit against local checkouts.

The checked-in matrix (``testdata/wt-coverage.json``) is the reviewable
snapshot.  This script turns it into a repeatable check:

* for each project, read the recorded ``wt-tracekit`` commit (falling back to
  the branch tip with a warning if that commit is gone);
* collect quoted event literals from non-test Go/Python production files;
* require every event in the matrix to exist, and at least three of A-E;
* recompute the event-catalog gaps and compare them with the snapshot.

It never checks out or modifies a downstream repository, and missing project
directories are reported as SKIP so a tracekit-only CI checkout can run it.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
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
        raise SystemExit(f"verify-wt-coverage: read {path}: {exc}")


def main() -> int:
    root = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--root",
        default=os.environ.get("WT_ROOT", "/home/appen/repos"),
        help="directory containing the five downstream repositories",
    )
    parser.add_argument(
        "--matrix",
        default=str(root / "testdata" / "wt-coverage.json"),
        help="coverage matrix to verify",
    )
    parser.add_argument(
        "--strict-head",
        action="store_true",
        help="fail when the branch tip moved past the recorded commit",
    )
    args = parser.parse_args()

    matrix = load_json(Path(args.matrix))
    catalog = load_json(root / matrix["catalog"])
    catalog_events = {
        project["name"]: {event["name"] for event in project["events"]}
        for project in catalog["projects"]
    }

    wt_root = Path(args.root)
    failures = 0
    checked = 0
    skipped = 0

    for project in matrix["projects"]:
        name = project["name"]
        repo = wt_root / name
        if not repo.is_dir():
            print(f"SKIP {name}: {repo} does not exist")
            skipped += 1
            continue

        if not rev_exists(repo, project["branch"]):
            print(f"FAIL {name}: branch {project['branch']} does not exist")
            failures += 1
            continue

        target = project["head"]
        if rev_exists(repo, target):
            rev = target
        else:
            rev = project["branch"]
            print(f"WARN {name}: recorded commit {target} is gone; auditing {project['branch']}")
        head = short(repo, rev)
        tip = short(repo, project["branch"])
        if tip != project["head"]:
            message = f"{name}: branch tip {tip} != recorded {project['head']}"
            if args.strict_head:
                print(f"FAIL {message}")
                failures += 1
            else:
                print(f"WARN {message}")

        known = set(project.get("categories", {}))
        covered = sorted(category for category in CATEGORIES
                         if project.get("categories", {}).get(category))
        expected_events = {
            event
            for events in project.get("categories", {}).values()
            for event in events
        }
        actual_events = collect_events(repo, rev, project.get("source_paths", ["."]))
        missing = sorted(expected_events - actual_events)
        extra_categories = sorted(known - set(CATEGORIES))

        catalog_want = catalog_events.get(name, set())
        audit_only = set(project.get("catalog", {}).get("audit_only", []))
        catalog_missing = sorted(catalog_want - (actual_events - audit_only))
        recorded_missing = sorted(project.get("catalog", {}).get("missing", []))

        problems = []
        if extra_categories:
            problems.append(f"unknown categories {extra_categories}")
        if len(covered) < 3:
            problems.append(f"only {len(covered)} categories ({covered})")
        if missing:
            problems.append(f"events not found in {head}: {missing}")
        if catalog_missing != recorded_missing:
            problems.append(
                f"catalog gaps changed: recorded {recorded_missing}, computed {catalog_missing}"
            )
        reachable = is_ancestor(repo, rev, project["main_head"]) if rev_exists(repo, project["main_head"]) else None
        if reachable is not None and reachable != project["reachable_from_main"]:
            problems.append(
                f"reachable_from_main={project['reachable_from_main']}, git says {reachable}"
            )

        hits = len(catalog_want) - len(catalog_missing)
        status = "FAIL" if problems else "PASS"
        print(
            f"{status} {name}: categories={','.join(covered)} ({len(covered)}) "
            f"head={head} catalog={hits}/{len(catalog_want)}"
        )
        for problem in problems:
            print(f"  - {problem}")
        checked += 1
        if problems:
            failures += 1

    print(
        f"verify-wt-coverage: checked={checked} skipped={skipped} "
        f"failed={failures} (matrix {matrix.get('generated_at', '?')})"
    )
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
