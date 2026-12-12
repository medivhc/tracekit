"""Emit the shared contract-matrix events with the Python SDK.

Used by the Go SDK contract test to prove that the Python encoder produces
events with the same field-operator semantics as the Go SDK and CLI.

    PYTHONPATH=sdk/python python3 sdk/python/examples/emit_contract_fixture.py \
        testdata/contract-matrix.json /tmp/contract-out
"""

from __future__ import annotations

import json
import os
import sys

from tracekit_embed import Level, Span, encode_event
from tracekit_embed._schema import Field, parse_level


def main(argv: "list[str]") -> int:
    if len(argv) != 3:
        print("usage: emit_contract_fixture.py MATRIX.json OUT_DIR", file=sys.stderr)
        return 2
    matrix_path, out_dir = argv[1], argv[2]
    with open(matrix_path, "r", encoding="utf-8") as fh:
        matrix = json.load(fh)

    os.makedirs(out_dir, exist_ok=True)
    lines = []
    for event in matrix["events"]:
        span = Span(
            trace_id=int(event["trace"], 0),
            id=int(event["span"], 0),
            parent_id=int(event["parent"], 0),
        )
        level = parse_level(event["level"], default=Level.INFO)
        fields = [Field(str(k), v) for k, v in event.get("kv", {}).items()]
        lines.append(encode_event(span, level, event["event"], fields))

    path = os.path.join(out_dir, "contract-python.ndjson")
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(lines) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
