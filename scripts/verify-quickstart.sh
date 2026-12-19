#!/usr/bin/env bash
# Verify the documented quickstarts end to end:
#   1. README 3-step flow: build -> seed demo data -> stats/query.
#   2. SDK quickstart across all three documented surfaces: the Go SDK example,
#      the Python SDK example, and the query CLI.
#
# The SDK event contract lives in testdata/quickstart-events.json and is shared
# by example/sdk-quickstart/main_test.go, sdk/python/tests/test_quickstart_example.py
# and this script, so the three surfaces cannot drift apart silently.
#
# Usage:
#   ./scripts/verify-quickstart.sh
#   GO=go PYTHON=python3 ./scripts/verify-quickstart.sh
#
# Works on Linux, macOS and Windows Git Bash: the CLI gets the host .exe suffix
# when needed, and paths handed to native Python go through cygpath if present.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
PYTHON="${PYTHON:-python3}"

# Convert an MSYS/Git Bash POSIX path to a Windows path for a native Python
# process. Linux and macOS do not have cygpath, so this is a no-op there.
native_path() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -m "$1"
  else
    printf '%s' "$1"
  fi
}

CLI_DIR="$(mktemp -d)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP" "$CLI_DIR"' EXIT

# The examples pass an explicit --dir, but a stray TRACEKIT_TRACE=off in the
# caller's shell would still disable them. Keep the check hermetic.
unset TRACEKIT_TRACE TRACEKIT_TRACE_DIR TRACEKIT_TRACE_PATH TRACEKIT_TRACE_LEVEL \
      TRACEKIT_TRACE_CAPACITY TRACEKIT_TRACE_SEGMENT_BYTES TRACEKIT_TRACE_FLUSH \
      TRACEKIT_TRACE_SERVICE

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "verify-quickstart: $GO not found" >&2
  exit 1
fi
if ! command -v "$PYTHON" >/dev/null 2>&1; then
  echo "verify-quickstart: $PYTHON not found" >&2
  exit 1
fi

step() { printf '\n==> %s\n' "$*"; }

EXE=""
if [ "$("$GO" env GOOS)" = "windows" ]; then
  EXE=".exe"
fi
CLI="$CLI_DIR/tracekit$EXE"
SDK_NATIVE="$(native_path "$ROOT/sdk/python")"
ROOT_NATIVE="$(native_path "$ROOT")"
TMP_NATIVE="$(native_path "$TMP")"
CLI_NATIVE="$(native_path "$CLI")"

step "build CLI"
(cd "$ROOT" && "$GO" build -o "$CLI" ./cmd/tracekit)
"$CLI" version

step "README 3-step quickstart (seed -> stats -> query)"
(cd "$ROOT" && "$GO" run ./example/demo/seed -dir "$TMP/demo" -events 500 >/dev/null)
"$CLI" stats --dir "$TMP/demo" --by event --top 5
"$CLI" query --dir "$TMP/demo" --event 'http.request.done' --limit 3 --format text >/dev/null
"$PYTHON" - "$CLI_NATIVE" "$TMP_NATIVE/demo" <<'PY'
import json
import subprocess
import sys

cli, directory = sys.argv[1:3]
stats = json.loads(subprocess.run(
    [cli, "stats", "--dir", directory, "--json"],
    check=True, capture_output=True, text=True).stdout)
assert stats["segments"] > 0, stats
assert stats["events"] > 0, stats
rows = subprocess.run(
    [cli, "query", "--dir", directory, "--event", "http.request.done", "--limit", "3"],
    check=True, capture_output=True, text=True).stdout
assert rows.strip(), "README quickstart query returned no rows"
print("README quickstart: %d segment(s), %d events" % (stats["segments"], stats["events"]))
PY

step "docs/sdk-quickstart.md matches the embedded sources"
(cd "$ROOT" && "$GO" test ./example/sdk-quickstart -run TestDocAndExamplesStayInSync -count=1)

step "Go SDK example"
(cd "$ROOT" && "$GO" run ./example/sdk-quickstart -dir "$TMP/go")

step "Python SDK example"
(cd "$ROOT" && PYTHONPATH="$SDK_NATIVE" "$PYTHON" sdk/python/examples/quickstart.py --dir "$TMP_NATIVE/py")

step "CLI query + shared spec assertions"
"$PYTHON" - "$ROOT_NATIVE" "$TMP_NATIVE/go" "$TMP_NATIVE/py" "$CLI_NATIVE" <<'PY'
import json
import os
import subprocess
import sys

root, go_dir, py_dir, cli = sys.argv[1:5]
spec_path = os.path.join(root, "testdata", "quickstart-events.json")
with open(spec_path, encoding="utf-8") as fh:
    spec = json.load(fh)

business = {event["name"] for event in spec["events"]}


def query(directory):
    proc = subprocess.run(
        [cli, "query", "--dir", directory],
        check=True, capture_output=True, text=True)
    return [json.loads(line) for line in proc.stdout.splitlines() if line.strip()]


def check(label, events):
    by_name = {}
    for event in events:
        by_name.setdefault(event["event"], []).append(event)
    for want in spec["events"]:
        matches = by_name.get(want["name"])
        assert matches, "%s: missing event %s" % (label, want["name"])
        event = matches[0]
        assert event["level"] == want["level"], (
            "%s: %s level %s != %s"
            % (label, want["name"], event["level"], want["level"]))
        kv = event.get("kv") or {}
        for field in want["fields"]:
            assert field in kv, (
                "%s: %s missing field %s (%s)"
                % (label, want["name"], field, sorted(kv)))
        for field in want["numeric"]:
            value = kv[field]
            assert isinstance(value, (int, float)) and not isinstance(value, bool), (
                "%s: %s.%s = %r (%s), want a JSON number"
                % (label, want["name"], field, value, type(value).__name__))
    service = spec.get("service")
    if service:
        starts = by_name.get("trace.start") or []
        assert starts, "%s: missing trace.start" % label
        assert starts[0]["kv"].get("service") == service, (
            "%s: trace.start service %r != %r"
            % (label, starts[0]["kv"].get("service"), service))
    return set(by_name)


go_names = check("go", query(go_dir))
py_names = check("python", query(py_dir))
assert business <= go_names, "go example missing %s" % sorted(business - go_names)
assert business <= py_names, "python example missing %s" % sorted(business - py_names)
assert (go_names & business) == (py_names & business), (
    "go/python business event sets differ: go=%s python=%s"
    % (sorted(go_names & business), sorted(py_names & business)))

print("OK: %d events verified in Go, Python and CLI" % len(spec["events"]))
PY

printf '\nquickstart verified: Go SDK, Python SDK and CLI agree on testdata/quickstart-events.json\n'
