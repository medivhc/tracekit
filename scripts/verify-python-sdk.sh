#!/usr/bin/env bash
# Pre-release check for the Python embed SDK.
#
# Fails fast on the things a release actually depends on:
#   1. a clean-process import (no site-packages, no TRACEKIT_* leakage);
#   2. the core Tracer calls (emit/span/stats/close) writing a readable segment;
#   3. the Go CLI reading that segment via `stats --json` and `tail --follow=false`;
#   4. the full stdlib unittest suite, with TRACEKIT_BIN set so the Go/Python
#      contract cases run instead of being skipped.
#
# Usage:
#   ./scripts/verify-python-sdk.sh
#   GO=go PYTHON=python3 ./scripts/verify-python-sdk.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
PYTHON="${PYTHON:-python3}"
SDK="$ROOT/sdk/python"

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "verify-python-sdk: $GO not found" >&2
  exit 1
fi
if ! command -v "$PYTHON" >/dev/null 2>&1; then
  echo "verify-python-sdk: $PYTHON not found" >&2
  exit 1
fi

TMP="$(mktemp -d "${TMPDIR:-/tmp}/tracekit-pysdk.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
BIN="$TMP/tracekit"
OUT="$TMP/out"

# Keep TRACEKIT_* out of the child so Config.from_env cannot pick up a stray
# developer shell, while still importing only this checkout on PYTHONPATH.
clean_env() {
  env -u TRACEKIT_DIR -u TRACEKIT_SERVICE -u TRACEKIT_CAPACITY \
    -u TRACEKIT_MIN_LEVEL -u TRACEKIT_PERSIST PYTHONPATH="$SDK" "$@"
}

cd "$ROOT"

printf '\n==> build CLI\n'
CGO_ENABLED=0 "$GO" build -o "$BIN" ./cmd/tracekit
"$BIN" version

printf '\n==> clean-process import\n'
clean_env "$PYTHON" -S -c '
import tracekit_embed
from tracekit_embed import Config, Reader, Tracer, VERSION, __version__
assert VERSION == __version__, (VERSION, __version__)
assert VERSION.count(".") == 2, VERSION
assert callable(Tracer) and callable(Reader) and callable(Config)
print("import ok:", VERSION)
'

printf '\n==> core Tracer calls\n'
clean_env "$PYTHON" - "$OUT" <<'PY'
import json
import sys

from tracekit_embed import Config, Int, Str, Tracer

out = sys.argv[1]
tracer = Tracer(Config(dir=out, service="verify-python-sdk", capacity=64))
try:
    tracer.info("release.import", Str("phase", "import"))
    with tracer.span("release.work") as span:
        tracer.emit_span(span, "info", "release.emit", Int("attempt", 2))
    tracer.warn("release.tail")
finally:
    tracer.close()

stats = tracer.stats()
assert stats.closed and stats.persist, stats
assert stats.write_errors == 0 and stats.last_error is None, stats
assert stats.ring_len == 0 and stats.dropped == 0, stats
assert stats.written == stats.emitted and stats.emitted > 0, stats
print(json.dumps({"emitted": stats.emitted, "written": stats.written,
                  "segments": stats.segments, "closed": stats.closed}))
PY

printf '\n==> CLI stats/tail against Python segments\n'
"$BIN" stats --dir "$OUT" --json | "$PYTHON" -c '
import json, sys
stats = json.load(sys.stdin)
assert stats["events"] > 0, stats
assert stats["levels"].get("warn") == 1, stats
assert stats["events_by_name"].get("release.tail") == 1, stats
print("stats ok:", stats["events"], "events,", stats["segments"], "segment(s)")
'
"$BIN" tail --dir "$OUT" --follow=false --event 'release.*' -n 20 > "$TMP/tail.jsonl"
"$PYTHON" - "$TMP/tail.jsonl" <<'PY'
import json
import sys

events = [json.loads(line) for line in open(sys.argv[1], encoding="utf-8") if line.strip()]
names = [event["event"] for event in events]
assert "release.import" in names and "release.tail" in names, names
assert all(event["v"] == 1 for event in events), events
print("tail ok:", ", ".join(names))
PY

printf '\n==> Python export + CLI parity\n'
clean_env "$PYTHON" - "$OUT" "$TMP/export" <<'PY'
import sys

from tracekit_embed import Reader

out, base = sys.argv[1], sys.argv[2]
reader = Reader(out)
jsonl = reader.export_file(base + ".jsonl", event="release.*", overwrite=True)
csv = reader.export_file(base + ".csv", event="release.*", format="csv",
                         overwrite=True)
assert jsonl.matched == jsonl.written == 3, jsonl
assert jsonl.skipped == 0, jsonl
assert csv.matched == csv.written == 3, csv
print("export ok:", jsonl.written, "jsonl,", csv.written, "csv")
PY
"$BIN" query --dir "$OUT" --event 'release.*' --format jsonl > "$TMP/cli.jsonl"
"$BIN" query --dir "$OUT" --event 'release.*' --format csv > "$TMP/cli.csv"
cmp "$TMP/export.jsonl" "$TMP/cli.jsonl"
cmp "$TMP/export.csv" "$TMP/cli.csv"
echo "export parity ok: Python and CLI bytes match"

printf '\n==> exception paths\n'
clean_env "$PYTHON" - "$OUT" "$TMP" <<'PY'
import os
import sys

from tracekit_embed import (
    Config,
    ErrClosed,
    ErrInvalidConfig,
    QueryError,
    Reader,
    Tracer,
)

out, tmp = sys.argv[1], sys.argv[2]
try:
    Tracer(Config(capacity=-1))
except ErrInvalidConfig:
    pass
else:
    raise SystemExit("invalid config accepted")

tracer = Tracer(Config(dir="", service="verify-errors"))
tracer.close()
try:
    tracer.flush()
except ErrClosed:
    pass
else:
    raise SystemExit("flush after close accepted")

target = os.path.join(tmp, "bad.out")
try:
    Reader(out).export(target, format="yaml")
except QueryError as exc:
    assert "unknown export format" in str(exc), exc
else:
    raise SystemExit("unknown export format accepted")
assert not os.path.exists(target), target
print("exception paths ok: invalid config, closed flush, bad export format")
PY

if "$BIN" stats --dir "$TMP/missing" > "$TMP/err.out" 2> "$TMP/err.log"; then
  echo "stats on a missing dir unexpectedly succeeded" >&2
  exit 1
fi
grep -q 'tracekit stats:' "$TMP/err.log"
if "$BIN" tail --dir "$TMP/missing" --follow=false -n 0 > "$TMP/err.out" 2> "$TMP/err.log"; then
  echo "tail on a missing dir unexpectedly succeeded" >&2
  exit 1
fi
grep -q 'tracekit tail:' "$TMP/err.log"
if "$BIN" query --dir "$OUT" --format yaml > "$TMP/err.out" 2> "$TMP/err.log"; then
  echo "query with an unknown export format unexpectedly succeeded" >&2
  exit 1
fi
grep -q 'unknown' "$TMP/err.log"
echo "CLI error paths ok: stats/tail missing dir, unknown export format"

printf '\n==> sampling bench smoke (--quick)\n'
clean_env "$PYTHON" sdk/python/bench/bench_sampling.py --quick --json > "$TMP/bench.json"
"$PYTHON" - "$TMP/bench.json" <<'PY'
import json
import sys

snap = json.load(open(sys.argv[1], encoding="utf-8"))
assert not snap["problems"], snap["problems"]
cases = snap["cases"]
assert cases["disabled"]["emitted"] == 0, cases["disabled"]
assert cases["filtered-info"]["emitted"] == 0, cases["filtered-info"]
assert cases["sample-1/1"]["emitted"] == snap["count"], cases["sample-1/1"]
assert cases["sample-1/64"]["emitted"] > 0, cases["sample-1/64"]
print("sampling bench ok:", len(cases), "cases,", snap["count"], "logical ops")
PY

printf '\n==> Python unittest suite (TRACEKIT_BIN set)\n'
TRACEKIT_BIN="$BIN" PYTHONPATH="$SDK" \
  "$PYTHON" -m unittest discover -s sdk/python/tests -t sdk/python -q

printf '\npython SDK verified: import, core calls, CLI stats/tail and unittest suite are green\n'
