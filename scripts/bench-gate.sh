#!/usr/bin/env bash
# Benchmark regression gate: fail when a key path is more than 10% worse than
# bench/baseline.json.
#
# Usage:
#   ./scripts/bench-gate.sh
#   GO=go PYTHON=python3 TRACEKIT_BENCH_GATE_THRESHOLD=0.15 ./scripts/bench-gate.sh
#
# The normal `go test ./...` and Python unittest runs skip the gate; CI runs it
# as a required check so a merge cannot silently trade away hot-path or SDK
# performance.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
PYTHON="${PYTHON:-python3}"

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "bench-gate: $GO not found" >&2
  exit 1
fi
if ! command -v "$PYTHON" >/dev/null 2>&1; then
  echo "bench-gate: $PYTHON not found" >&2
  exit 1
fi

cd "$ROOT"

printf '\n==> baseline\n'
"$PYTHON" - <<'PY'
import json
with open("bench/baseline.json", encoding="utf-8") as fh:
    data = json.load(fh)
print("bench-gate: baseline %s (schema %s), threshold %.0f%%"
      % (data.get("version", "?"), data.get("schema", "?"),
         float(data.get("threshold", 0.10)) * 100))
PY

printf '\n==> Go hot path (Emit / EmitSpan / SDKEmit)\n'
TRACEKIT_BENCH_GATE=1 "$GO" test -run '^TestBenchRegressionGate$' -count=1 -v .

printf '\n==> Python SDK key paths (emit / query / agg)\n'
TRACEKIT_BENCH_GATE=1 PYTHONPATH="$ROOT/sdk/python" \
  "$PYTHON" -m unittest discover -s sdk/python/tests -t sdk/python \
  -p 'test_bench_gate.py' -v

printf '\nbench-gate: all metrics within threshold\n'
