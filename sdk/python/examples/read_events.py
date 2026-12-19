#!/usr/bin/env python3
"""Query tracekit NDJSON segments with the Python read SDK.

Run from the repository root against segments written by either SDK:

    PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
        --dir ./out --event 'queue.*' --kv 'len>=64' --format logfmt

    PYTHONPATH=sdk/python python3 sdk/python/examples/read_events.py \
        --dir ./out --event 'http.*' --agg p95 --agg-field dur

The output is NDJSON by default, so it composes with jq and with another
tracekit query. Filter semantics mirror ``tracekit query`` (all conditions are
AND; ``--kv`` is repeatable).
"""

from __future__ import annotations

import argparse
import json
import sys
from datetime import datetime, timezone
from typing import Any, Dict, List

from tracekit_embed import (
    QueryFilter,
    agg_results_to_csv,
    aggregate,
    aggregate_groups,
    scan,
)


def _csv(values: List[str]) -> List[str]:
    out: List[str] = []
    for value in values or ():
        out.extend(part.strip() for part in value.split(",") if part.strip())
    return out


def _format_value(value: Any) -> str:
    if isinstance(value, str):
        if value == "" or any(ch in value for ch in " \t\r\n\"'=\\"):
            return json.dumps(value, ensure_ascii=False)
        return value
    if isinstance(value, bool):
        return "true" if value else "false"
    if value is None:
        return "null"
    return str(value)


def _logfmt(event: Any) -> str:
    stamp = datetime.fromtimestamp(event.ts_ns / 1e9, timezone.utc)
    parts = [
        "ts=" + stamp.strftime("%Y-%m-%dT%H:%M:%S.") + "%09dZ" % (event.ts_ns % 1_000_000_000),
        "level=" + event.level.wire,
        "event=" + _format_value(event.name),
        "trace=" + event.trace,
        "span=" + event.span,
    ]
    if event.parent_id:
        parts.append("parent=" + event.parent)
    for key in sorted(event.kv):
        parts.append(key + "=" + _format_value(event.kv[key]))
    return " ".join(parts)


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="segment directory (default: ./out unless --file is given)")
    parser.add_argument("--file", action="append", default=[],
                        help="segment file or directory (repeatable/comma-separated)")
    parser.add_argument("--event", default="", help="event name or glob: queue.*")
    parser.add_argument("--kv", action="append", default=[],
                        help="kv filter: k=v | k!=v | k~substr | k>=n | k | !k")
    parser.add_argument("--level", default="", help="minimum level")
    parser.add_argument("--levels", default="", help="exact levels: warn,error")
    parser.add_argument("--trace", default=None, help="trace id (decimal or 0x hex)")
    parser.add_argument("--span", default=None, help="span id")
    parser.add_argument("--parent", default=None, help="parent span id")
    parser.add_argument("--since", default=None, help="RFC3339, date, unix, or 10m")
    parser.add_argument("--until", default=None, help="inclusive upper bound")
    parser.add_argument("--last", default=None, help="shortcut for --since now-D")
    parser.add_argument("--limit", type=int, default=0, help="stop after N matches")
    parser.add_argument("--skip-bad", action="store_true", help="skip malformed lines")
    parser.add_argument("--format", choices=("jsonl", "logfmt", "csv"), default="jsonl")
    parser.add_argument("--agg", choices=("count", "sum", "avg", "p50", "p90", "p95", "p99"), default=None)
    parser.add_argument("--agg-field", default="dur", help="numeric kv field (default: dur)")
    parser.add_argument("--group-by", default="",
                        help="aggregate group: level|event|trace|span|parent|kv:KEY")
    parser.add_argument("--top", type=int, default=0,
                        help="keep the top N aggregate groups (0 = all)")
    return parser


def main(argv=None) -> int:
    args = build_parser().parse_args(argv)
    since, until = args.since, args.until
    if args.last:
        if since or until:
            print("--last cannot be combined with --since/--until", file=sys.stderr)
            return 2
        since, until = args.last, "now"

    files = _csv(args.file)
    directory = args.dir if args.dir is not None else ("" if files else "./out")
    filters: Dict[str, Any] = {
        "dir": directory,
        "files": files,
        "event": args.event,
        "kv": _csv(args.kv),
        "min_level": args.level or None,
        "levels": args.levels or None,
        "trace": args.trace,
        "span": args.span,
        "parent": args.parent,
        "since": since,
        "until": until,
        "limit": args.limit,
        "skip_bad": args.skip_bad,
    }
    try:
        selection = QueryFilter(**filters)
        if args.agg:
            if args.group_by:
                results = aggregate_groups(
                    selection, mode=args.agg, field=args.agg_field,
                    group_by=args.group_by, top=args.top)
                if args.format == "csv":
                    sys.stdout.write(agg_results_to_csv(results))
                else:
                    for result in results:
                        print(result.to_json())
                return 0
            if args.top:
                raise ValueError("--top requires --group-by")
            result = aggregate(selection, mode=args.agg, field=args.agg_field)
            if args.format == "csv":
                sys.stdout.write(agg_results_to_csv([result]))
            else:
                print(result.to_json())
            return 0
        if args.group_by or args.top:
            raise ValueError("--group-by/--top require --agg")
        for event in scan(selection):
            if args.format == "logfmt":
                print(_logfmt(event))
            elif args.format == "csv":
                raise ValueError("--format csv requires --agg")
            else:
                print(event.to_json())
    except (ValueError, OSError) as exc:
        print("read_events:", exc, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
