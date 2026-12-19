#!/usr/bin/env python3
"""Re-run the T-31 five-project W-T coverage audit against local checkouts.

The checked-in matrix (``testdata/wt-coverage.json``) is the reviewable
snapshot.  This script turns it into a repeatable check:

* for each project, read the recorded snapshot commit (T-46 records each
  downstream ``origin/main``; older matrices used ``wt-tracekit``);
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
import sys
from pathlib import Path

from wt_coverage_lib import (
    CATEGORIES,
    collect_events,
    is_ancestor,
    load_json,
    rev_exists,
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
        help="coverage matrix to verify",
    )
    parser.add_argument(
        "--strict-head",
        action="store_true",
        help="fail when the branch tip moved past the recorded commit",
    )
    parser.add_argument(
        "--validate-only",
        action="store_true",
        help="validate the matrix/catalog schema offline and skip the git audit",
    )
    parser.add_argument(
        "--json",
        action="store_true",
        help="write a machine-readable summary to stdout",
    )
    args = parser.parse_args()

    matrix = load_json(Path(args.matrix))
    catalog_path = matrix.get("catalog")
    catalog = load_json(root / catalog_path) if isinstance(catalog_path, str) and catalog_path else {}
    problems = validate_matrix(matrix, catalog)
    if problems:
        if args.json:
            print(json.dumps({"valid": False, "problems": problems}, ensure_ascii=False, indent=2))
        else:
            print("FAIL matrix: schema validation")
            for problem in problems:
                print(f"  - {problem}")
        return 1
    if args.validate_only:
        if args.json:
            print(json.dumps({"valid": True, "projects": len(matrix["projects"])}, indent=2))
        else:
            print(
                "verify-wt-coverage: matrix schema valid "
                f"({len(matrix['projects'])} projects, catalog {matrix['catalog']})"
            )
        return 0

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
            if not args.json:
                print(f"SKIP {name}: {repo} does not exist")
            results.append({"name": name, "status": "SKIP", "reason": "missing checkout"})
            skipped += 1
            continue

        if not rev_exists(repo, project["branch"]):
            if not args.json:
                print(f"FAIL {name}: branch {project['branch']} does not exist")
            results.append(
                {"name": name, "status": "FAIL", "reason": "branch missing"}
            )
            failures += 1
            continue

        target = project["head"]
        if rev_exists(repo, target):
            rev = target
        else:
            rev = project["branch"]
            if not args.json:
                print(f"WARN {name}: recorded commit {target} is gone; auditing {project['branch']}")
        head = short(repo, rev)
        tip = short(repo, project["branch"])
        head_moved = tip != project["head"]
        head_problem = None
        if head_moved:
            message = f"{name}: branch tip {tip} != recorded {project['head']}"
            if args.strict_head:
                head_problem = message
                if not args.json:
                    print(f"FAIL {message}")
            elif not args.json:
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
        if head_problem:
            problems.append(head_problem)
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
        if not args.json:
            print(
                f"{status} {name}: categories={','.join(covered)} ({len(covered)}) "
                f"head={head} catalog={hits}/{len(catalog_want)}"
            )
            for problem in problems:
                print(f"  - {problem}")
        results.append(
            {
                "name": name,
                "status": status,
                "head": head,
                "branch_tip": tip,
                "head_moved": head_moved,
                "categories": covered,
                "categories_covered": len(covered),
                "missing_events": missing,
                "catalog_hits": hits,
                "catalog_expected": len(catalog_want),
                "catalog_missing": catalog_missing,
                "reachable_from_main": reachable,
                "problems": problems,
            }
        )
        checked += 1
        if problems:
            failures += 1

    if args.json:
        payload = {
            "matrix": str(args.matrix),
            "generated_at": matrix.get("generated_at", ""),
            "strict_head": args.strict_head,
            "checked": checked,
            "skipped": skipped,
            "failed": failures,
            "projects": results,
        }
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        print(
            f"verify-wt-coverage: checked={checked} skipped={skipped} "
            f"failed={failures} (matrix {matrix.get('generated_at', '?')})"
        )
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
