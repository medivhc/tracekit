#!/usr/bin/env python3
"""Read-side probe used by the Go/Python SDK parity contract test.

    PYTHONPATH=sdk/python python3 sdk/python/tests/parity_probe.py <fixture-dir>

``sdk/go/tracekitx/parity_test.go`` writes the shared
``testdata/contract-matrix.json`` fixture into ``<fixture-dir>``, runs the Go
SDK against it, then runs this probe and compares the two JSON documents. The
probe and the Go test both read ``testdata/sdk-parity.json`` so the query,
aggregate and export inputs stay identical.

This is a test helper, not a user-facing example: it prints one JSON object on
stdout and exits non-zero on any SDK error.
"""

from __future__ import annotations

import io
import json
import os
import sys
import tempfile
from pathlib import Path
from typing import Any, Dict, List

from tracekit_embed import (
    Bool,
    Config,
    Dur,
    Float,
    Int,
    QueryError,
    QueryFilter,
    Str,
    Tracer,
    aggregate,
    aggregate_groups,
    export,
    load_events,
    query,
    scan,
    try_parse_level,
)

ROOT = Path(__file__).resolve().parents[3]
MATRIX = json.loads((ROOT / "testdata" / "contract-matrix.json").read_text(encoding="utf-8"))
SPEC = json.loads((ROOT / "testdata" / "sdk-parity.json").read_text(encoding="utf-8"))

BY_SPAN = {int(event["span"], 0): event["id"] for event in MATRIX["events"]}


def _filter(directory: str, case: Dict[str, Any]) -> QueryFilter:
    kwargs: Dict[str, Any] = {"dir": directory}
    for key in ("event", "min_level", "levels", "kv", "trace", "span", "parent"):
        if case.get(key):
            kwargs[key] = case[key]
    if case.get("since_ns"):
        kwargs["since"] = case["since_ns"]
    if case.get("until_ns"):
        kwargs["until"] = case["until_ns"]
    if case.get("limit"):
        kwargs["limit"] = case["limit"]
    return QueryFilter(**kwargs)


def _ids(events) -> List[str]:
    return [BY_SPAN[event.span_id] for event in events if event.span_id in BY_SPAN]


def _row(result) -> Dict[str, Any]:
    return {
        "group": result.group,
        "events": result.events,
        "samples": result.samples,
        "skipped": result.skipped,
        "value": result.value,
    }


def collect_queries(directory: str) -> Dict[str, List[str]]:
    out: Dict[str, List[str]] = {}
    for case in SPEC["query"]:
        out[case["id"]] = _ids(query(_filter(directory, case)))
    return out


def collect_aggregates(directory: str) -> Dict[str, List[Dict[str, Any]]]:
    out: Dict[str, List[Dict[str, Any]]] = {}
    for case in SPEC["aggregate"]:
        filt = _filter(directory, case)
        group_by = case.get("group_by", "")
        if group_by:
            rows = aggregate_groups(
                filt, mode=case["mode"], field=case["field"],
                group_by=group_by, top=case.get("top", 0))
            out[case["id"]] = [_row(row) for row in rows]
        else:
            out[case["id"]] = [_row(
                aggregate(filt, mode=case["mode"], field=case["field"]))]
    return out


def collect_exports(directory: str) -> Dict[str, str]:
    out: Dict[str, str] = {}
    for case in SPEC["export"]:
        buf = io.StringIO()
        export(_filter(directory, case), buf, format=case["format"])
        out[case["id"]] = buf.getvalue()
    return out


def collect_emit() -> Dict[str, Any]:
    spec = SPEC["emit"]
    kv = spec["kv"]
    level = try_parse_level(spec["level"])
    if level is None:
        raise RuntimeError("invalid emit level %r" % (spec["level"],))
    with tempfile.TemporaryDirectory(prefix="tracekit-parity-emit-") as out:
        tracer = Tracer(Config(dir=out, service="parity", capacity=64))
        try:
            tracer.emit(
                level,
                spec["event"],
                Str("domain", str(kv["domain"])),
                Int("len", int(kv["len"])),
                Dur("wait", int(kv["wait"]) / 1e9),
                Bool("ok", bool(kv["ok"])),
                Float("ratio", float(kv["ratio"])),
            )
        finally:
            tracer.close()
        events = query(QueryFilter(dir=out, event=spec["event"]))
    if len(events) != 1:
        raise RuntimeError("emit probe matched %d events, want 1" % len(events))
    event = events[0]
    return {
        "v": event.version,
        "event": event.name,
        "level": event.level.wire,
        "kv": event.kv,
    }


def collect_differences(directory: str) -> Dict[str, Any]:
    """Pin the intentional Python/Go behavior differences.

    The matching Go assertions live in ``parity_test.go``. Keep the fixture as
    the single source of truth for both sides: if Python becomes strict (or Go
    starts accepting relative time), the fixture has to change in the same
    commit, making the intentional difference visible to reviewers.
    """
    diff = SPEC["differences"]

    level = try_parse_level(diff["level_case"]["input"])
    relative_ns = QueryFilter(since=diff["relative_time"]["input"]).since_ns

    with tempfile.TemporaryDirectory(prefix="tracekit-parity-bad-") as bad:
        bad_path = os.path.join(bad, "bad.ndjson")
        with open(bad_path, "w", encoding="utf-8") as fh:
            fh.write("{not json}\n")
        load_ok = load_events(bad) == []
        scan_error = False
        location = False
        try:
            list(scan(QueryFilter(dir=bad)))
        except QueryError as exc:
            scan_error = True
            location = bad_path in str(exc) and ":1" in str(exc)

    buf = io.StringIO()
    stats = export(buf, QueryFilter(dir=directory), format="jsonl")

    return {
        "level_case": {"python_ok": level is not None},
        "relative_time": {"python_ok": relative_ns is not None},
        "load_events": {
            "python_load_events_ok": load_ok,
            "python_scan_error": scan_error,
        },
        "query_error": {"python_location": location},
        "export_elapsed": {
            "python_unit": "seconds" if isinstance(stats.elapsed, float) else "other",
        },
    }


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: parity_probe.py <fixture-dir>", file=sys.stderr)
        return 2
    directory = os.fspath(sys.argv[1])
    result = {
        "query": collect_queries(directory),
        "aggregate": collect_aggregates(directory),
        "export": collect_exports(directory),
        "emit": collect_emit(),
        "differences": collect_differences(directory),
    }
    print(json.dumps(result, ensure_ascii=False, separators=(",", ":"),
                     sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
