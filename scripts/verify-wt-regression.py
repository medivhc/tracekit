#!/usr/bin/env python3
"""T-36 five-project W-T regression check against current checkouts.

Unlike ``verify-wt-coverage.py`` (which replays the pinned ``wt-tracekit``
snapshot recorded in ``testdata/wt-coverage.json``), this script audits the
current ``HEAD`` of each downstream checkout. For every project it:

* collects quoted event literals from non-test Go/Python production files;
* maps those literals to the A-E categories recorded in the matrix;
* requires at least ``--min-categories`` (default 3) non-empty categories;
* requires every event in ``testdata/event-catalog.json`` to be present;
* reports snapshot-only event drift as a warning unless ``--strict-drift``.

The script is read-only: it uses ``git ls-tree``/``git show`` and never checks
out or modifies a downstream repository. Missing project directories are
reported as SKIP so a tracekit-only CI checkout can still run it.
"""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path

from wt_coverage_lib import (
    CATEGORIES,
    collect_events,
    is_ancestor,
    load_json,
    short,
    validate_matrix,
)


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
        help="coverage matrix that defines key events and categories",
    )
    parser.add_argument(
        "--ref",
        default="HEAD",
        help="git revision to audit in each checkout (default: HEAD)",
    )
    parser.add_argument(
        "--min-categories",
        type=int,
        default=3,
        help="minimum number of A-E categories each project must cover (default: 3)",
    )
    parser.add_argument(
        "--strict-drift",
        action="store_true",
        help="fail when snapshot events are missing from the audited revision",
    )
    parser.add_argument(
        "--strict-main",
        action="store_true",
        help="fail when the audited revision differs from the matrix main_head",
    )
    parser.add_argument(
        "--json",
        action="store_true",
        help="write a machine-readable summary to stdout",
    )
    args = parser.parse_args()

    if args.min_categories < 1 or args.min_categories > len(CATEGORIES):
        parser.error(f"--min-categories must be between 1 and {len(CATEGORIES)}")

    matrix = load_json(Path(args.matrix))
    catalog_path = matrix.get("catalog")
    catalog = load_json(root / catalog_path) if isinstance(catalog_path, str) and catalog_path else {}
    schema_problems = validate_matrix(matrix, catalog)
    if schema_problems:
        if args.json:
            print(
                json.dumps(
                    {"valid": False, "problems": schema_problems},
                    ensure_ascii=False,
                    indent=2,
                )
            )
        else:
            print("FAIL matrix: schema validation")
            for problem in schema_problems:
                print(f"  - {problem}")
        return 1
    catalog_events = {
        project["name"]: {event["name"] for event in project["events"]}
        for project in catalog["projects"]
    }

    wt_root = Path(args.root)
    failures = 0
    checked = 0
    skipped = 0
    results = []

    for project in matrix["projects"]:
        name = project["name"]
        repo = wt_root / name
        if not repo.is_dir():
            if args.json:
                results.append({"name": name, "status": "SKIP", "reason": "missing checkout"})
            else:
                print(f"SKIP {name}: {repo} does not exist")
            skipped += 1
            continue

        try:
            head = short(repo, args.ref)
        except subprocess.CalledProcessError:
            if args.json:
                results.append({"name": name, "status": "FAIL", "reason": f"unknown ref {args.ref}"})
            else:
                print(f"FAIL {name}: cannot resolve {args.ref}")
            failures += 1
            continue

        actual = collect_events(repo, head, project.get("source_paths", ["."]))
        category_events = {
            category: set(project.get("categories", {}).get(category, []))
            for category in CATEGORIES
        }
        key_events = set().union(*category_events.values())
        covered = [category for category in CATEGORIES if category_events[category] & actual]
        missing_key = sorted(key_events - actual)

        want = catalog_events.get(name, set())
        catalog_missing = sorted(want - actual)
        catalog_hits = len(want) - len(catalog_missing)

        problems = []
        if len(covered) < args.min_categories:
            problems.append(
                f"covered {len(covered)} categories ({','.join(covered) or '-'}), "
                f"want at least {args.min_categories}"
            )
        if catalog_missing:
            problems.append(f"catalog events missing: {catalog_missing}")
        if args.strict_drift and missing_key:
            problems.append(f"snapshot key events missing: {missing_key}")

        recorded_main = project.get("main_head", "")
        main_moved = bool(recorded_main and recorded_main != head)
        if args.strict_main and main_moved:
            problems.append(
                f"matrix main_head {recorded_main} != audited {head}"
            )
        reachable = None
        if recorded_main and is_ancestor(repo, head, recorded_main):
            reachable = True

        status = "FAIL" if problems else "PASS"
        if not args.json:
            print(
                f"{status} {name}: categories={','.join(covered)} ({len(covered)}) "
                f"head={head} catalog={catalog_hits}/{len(want)}"
            )
            for problem in problems:
                print(f"  - {problem}")
            if missing_key and not args.strict_drift:
                print(f"  - snapshot event drift (warning): {missing_key}")
            if main_moved:
                print(f"  - matrix main_head {recorded_main} != audited {head}")

        results.append(
            {
                "name": name,
                "status": status,
                "head": head,
                "categories": covered,
                "categories_covered": len(covered),
                "catalog_hits": catalog_hits,
                "catalog_expected": len(want),
                "catalog_missing": catalog_missing,
                "snapshot_missing": missing_key,
                "main_head": recorded_main,
                "main_head_moved": main_moved,
                "reachable_from_main": reachable,
                "problems": problems,
            }
        )
        checked += 1
        if problems:
            failures += 1

    if args.json:
        payload = {
            "ref": args.ref,
            "min_categories": args.min_categories,
            "checked": checked,
            "skipped": skipped,
            "failed": failures,
            "projects": results,
        }
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        print(
            f"verify-wt-regression: checked={checked} skipped={skipped} "
            f"failed={failures} ref={args.ref} min_categories={args.min_categories}"
        )
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
