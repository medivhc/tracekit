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
EVENT_NAME_RE = re.compile(r"^[a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+$")
MAX_EVENT_NAME_BYTES = 48
LEVELS = ("trace", "debug", "info", "warn", "error", "fatal")
REV_RE = re.compile(r"^[0-9a-f]{7,40}$")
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


def event_name_problem(name: object) -> str | None:
    """Return why ``name`` is not a valid event name, or None."""
    if not isinstance(name, str) or not name:
        return "event name must be a non-empty string"
    if len(name.encode("utf-8")) > MAX_EVENT_NAME_BYTES:
        return "event name %r exceeds %d bytes" % (name, MAX_EVENT_NAME_BYTES)
    if not EVENT_NAME_RE.match(name):
        return "event name %r does not match %s" % (name, EVENT_NAME_RE.pattern)
    return None


def _validate_name_list(problems: list[str], prefix: str, value: object) -> None:
    if not isinstance(value, list) or not value:
        problems.append("%s must be a non-empty list" % prefix)
        return
    seen = set()
    for name in value:
        problem = event_name_problem(name)
        if problem:
            problems.append("%s: %s" % (prefix, problem))
            continue
        if name in seen:
            problems.append("%s: duplicate event %r" % (prefix, name))
        seen.add(name)


def validate_matrix(matrix: object, catalog: object) -> list[str]:
    """Validate the coverage matrix and event catalog schemas.

    The schemas are review artifacts, so a typo in a category key or an event
    name otherwise silently weakens every downstream check. The function is
    pure (no git, no filesystem) so it can run offline in CI.
    """
    problems: list[str] = []

    if not isinstance(matrix, dict):
        return ["matrix is not a JSON object"]
    for key in ("schema", "generated_at", "catalog", "projects"):
        if key not in matrix:
            problems.append("matrix is missing %r" % key)
    if "catalog" in matrix and not isinstance(matrix["catalog"], str):
        problems.append("matrix.catalog must be a path string")

    catalog_projects: dict[str, dict] = {}
    if not isinstance(catalog, dict):
        problems.append("event catalog is not a JSON object")
    else:
        entries = catalog.get("projects")
        if not isinstance(entries, list) or not entries:
            problems.append("catalog.projects must be a non-empty list")
            entries = []
        for index, entry in enumerate(entries):
            if not isinstance(entry, dict):
                problems.append("catalog project[%d] is not an object" % index)
                continue
            name = entry.get("name")
            if not isinstance(name, str) or not name:
                problems.append("catalog project[%d] has no name" % index)
                continue
            prefix = "catalog %s" % name
            if name in catalog_projects:
                problems.append("duplicate catalog project %r" % name)
            catalog_projects[name] = entry
            events = entry.get("events")
            if not isinstance(events, list) or not events:
                problems.append("%s: events must be a non-empty list" % prefix)
                continue
            seen = set()
            for ev in events:
                if not isinstance(ev, dict):
                    problems.append("%s: event entry is not an object" % prefix)
                    continue
                event_name = ev.get("name")
                problem = event_name_problem(event_name)
                if problem:
                    problems.append("%s: %s" % (prefix, problem))
                    continue
                if event_name in seen:
                    problems.append("%s: duplicate event %r" % (prefix, event_name))
                seen.add(event_name)
                levels = ev.get("levels")
                if not isinstance(levels, list) or not levels:
                    problems.append("%s %s: levels must be a non-empty list" % (prefix, event_name))
                else:
                    for level in levels:
                        if level not in LEVELS:
                            problems.append(
                                "%s %s: unknown level %r" % (prefix, event_name, level)
                            )
                kv = ev.get("kv")
                if kv is not None and (
                    not isinstance(kv, list) or any(not isinstance(key, str) for key in kv)
                ):
                    problems.append("%s %s: kv must be a list of strings" % (prefix, event_name))

    projects = matrix.get("projects")
    if not isinstance(projects, list) or not projects:
        problems.append("matrix.projects must be a non-empty list")
        projects = []

    seen_names = set()
    for index, project in enumerate(projects):
        if not isinstance(project, dict):
            problems.append("matrix project[%d] is not an object" % index)
            continue
        name = project.get("name")
        if not isinstance(name, str) or not name:
            problems.append("matrix project[%d] has no name" % index)
            continue
        prefix = "matrix %s" % name
        if name in seen_names:
            problems.append("duplicate matrix project %r" % name)
        seen_names.add(name)
        for key in ("branch", "head", "main_head"):
            value = project.get(key)
            if not isinstance(value, str) or not value:
                problems.append("%s: %s must be a non-empty string" % (prefix, key))
        for key in ("head", "main_head"):
            value = project.get(key)
            if isinstance(value, str) and value and not REV_RE.match(value):
                problems.append("%s: %s %r is not a 7-40 char hex revision" % (prefix, key, value))
        if not isinstance(project.get("reachable_from_main"), bool):
            problems.append("%s: reachable_from_main must be a boolean" % prefix)
        paths = project.get("source_paths")
        if (
            not isinstance(paths, list)
            or not paths
            or any(not isinstance(path, str) or not path for path in paths)
        ):
            problems.append("%s: source_paths must be a non-empty list of paths" % prefix)

        categories = project.get("categories")
        if not isinstance(categories, dict) or not categories:
            problems.append("%s: categories must be a non-empty object" % prefix)
            categories = {}
        for category, events in categories.items():
            if category not in CATEGORIES:
                problems.append("%s: unknown category %r" % (prefix, category))
            _validate_name_list(problems, "%s %s" % (prefix, category), events)

        meta = project.get("catalog")
        if not isinstance(meta, dict):
            problems.append("%s: catalog metadata must be an object" % prefix)
            meta = {}
        expected = meta.get("expected")
        if not isinstance(expected, int) or isinstance(expected, bool) or expected < 0:
            problems.append("%s: catalog.expected must be a non-negative integer" % prefix)
        for key in ("missing", "audit_only"):
            value = meta.get(key, [])
            if not isinstance(value, list):
                problems.append("%s: catalog.%s must be a list" % (prefix, key))
                continue
            for event_name in value:
                problem = event_name_problem(event_name)
                if problem:
                    problems.append("%s catalog.%s: %s" % (prefix, key, problem))

        entry = catalog_projects.get(name)
        if entry is None:
            problems.append("%s: no matching catalog project" % prefix)
        elif isinstance(expected, int) and isinstance(entry.get("events"), list):
            if expected != len(entry["events"]):
                problems.append(
                    "%s: catalog.expected=%d but catalog lists %d events"
                    % (prefix, expected, len(entry["events"]))
                )

    if catalog_projects and seen_names != set(catalog_projects):
        problems.append(
            "matrix projects %s != catalog projects %s"
            % (sorted(seen_names), sorted(catalog_projects))
        )
    return problems
