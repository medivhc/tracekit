#!/usr/bin/env bash
# Repeatable W-T acceptance check for the five adoption projects.
#
# Usage:
#   WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --latest
#   WT_ROOT=/home/appen/repos ./scripts/wt-acceptance.sh --pinned
#
# --pinned runs each project's own tracing tests with its pinned dependency.
# --latest (default) points the Go projects at this checkout through a
# temporary go.work and puts this checkout's sdk/python on PYTHONPATH for
# platoon. It does not modify any downstream repository.
#
# WT_REPEAT=N repeats each test N times (Go: -count=N, platoon: N pytest
# invocations) to surface state leakage or flakiness without changing the
# downstream repositories. The default is 1.
#
# Missing project directories are reported as SKIP, so the script is safe in a
# tracekit-only CI checkout. Results are evidence for
# docs/adoption/wt-acceptance-v04.md; update testdata/wt-acceptance-v04.json
# when a project changes.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WT_ROOT="${WT_ROOT:-$(cd "$ROOT/.." && pwd)}"
MODE="${1:-latest}"
GO="${GO:-go}"
PYTHON="${PYTHON:-python3}"
REPEAT="${WT_REPEAT:-1}"

case "$REPEAT" in
  ''|*[!0-9]*)
    echo "wt-acceptance: WT_REPEAT must be a positive integer (got $REPEAT)" >&2
    exit 2
    ;;
esac
if [ "$REPEAT" -lt 1 ]; then
  echo "wt-acceptance: WT_REPEAT must be >= 1 (got $REPEAT)" >&2
  exit 2
fi

case "$MODE" in
  --latest|latest) MODE=latest ;;
  --pinned|pinned) MODE=pinned ;;
  -h|--help)
    sed -n '2,18p' "$0"
    exit 0
    ;;
  *)
    echo "wt-acceptance: unknown mode $MODE (use --latest or --pinned)" >&2
    exit 2
    ;;
esac

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "wt-acceptance: $GO not found" >&2
  exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

pass=0
fail=0
skip=0

project_dir() {
  printf '%s/%s' "$WT_ROOT" "$1"
}

project_pin() {
  local dir
  dir="$(project_dir "$1")"
  case "$1" in
    platoon)
      grep -h '^VERSION = ' "$dir/src/platoon/_vendor/tracekit_embed/_tracer.py" 2>/dev/null |
        sed 's/.*"\(.*\)".*/\1/' | head -1
      ;;
    tun-cake)
      cat "$dir/third_party/tracekit/VERSION" 2>/dev/null | tr -d '[:space:]'
      ;;
    *)
      grep -m1 'medivhc/tracekit v' "$dir/go.mod" 2>/dev/null |
        sed 's/.*tracekit //' | tr -d '[:space:]'
      ;;
  esac
}

go_work_for() {
  local name="$1" dir="$2" work gover toolchain
  work="$TMP/$name/go.work"
  mkdir -p "$TMP/$name"
  # Follow the downstream go.mod: pinning a fixed version here breaks as soon
  # as a project bumps its Go directive (certwarden needed go >= 1.26.0 while
  # this script still wrote 1.25.0).
  gover="$(awk '$1 == "go" {print $2; exit}' "$dir/go.mod" 2>/dev/null)"
  toolchain="$(awk '$1 == "toolchain" {print $2; exit}' "$dir/go.mod" 2>/dev/null)"
  [ -n "$gover" ] || gover="1.21.0"
  {
    printf 'go %s\n' "$gover"
    if [ -n "$toolchain" ]; then
      printf 'toolchain %s\n' "$toolchain"
    fi
    printf 'use (\n\t%s\n\t%s\n)\n' "$ROOT" "$dir"
  } >"$work"
  printf '%s' "$work"
}

run_case() {
  local name="$1"
  shift
  if [ ! -d "$(project_dir "$name")" ]; then
    echo "SKIP $name (missing $(project_dir "$name"))"
    skip=$((skip + 1))
    return 0
  fi
  echo
  echo "==> $name (pin $(project_pin "$name" || echo '?')) [$MODE]"
  if "$@"; then
    echo "PASS $name"
    pass=$((pass + 1))
  else
    echo "FAIL $name"
    fail=$((fail + 1))
  fi
}

platoon_case() {
  local dir py py_path i
  dir="$(project_dir platoon)"
  py="$dir/.venv/bin/python"
  [ -x "$py" ] || py="$PYTHON"
  if [ "$MODE" = latest ]; then
    py_path="$ROOT/sdk/python"
  else
    py_path="$dir/src"
  fi
  for ((i = 0; i < REPEAT; i++)); do
    (cd "$dir" && PYTHONPATH="$py_path${PYTHONPATH:+:$PYTHONPATH}" \
      "$py" -m pytest tests/e2e/test_tracing.py -q) || return 1
  done
}

go_case() {
  local name="$1" dir work
  shift
  dir="$(project_dir "$name")"
  if [ "$MODE" = latest ]; then
    work="$(go_work_for "$name" "$dir")"
    (cd "$dir" && GOWORK="$work" "$GO" test "$@" -count="$REPEAT")
  else
    (cd "$dir" && "$GO" test "$@" -count="$REPEAT")
  fi
}

tun_cake_case() {
  if [ "$MODE" = latest ]; then
    # The pin guard is expected to report the temporary override; behavioral
    # and docs contracts are the compatibility signal here.
    go_case tun-cake ./tests/contract \
      -run 'TestTraceVocabularyDocumented|TestVendorPinGates'
  else
    go_case tun-cake ./tests/contract \
      -run 'Tracekit|TraceDocs|VendorGate'
  fi
}

agent_runtime_case() {
  go_case agent-runtime ./internal/api -run 'TestTracekitIntegrationKeyEvents'
}

fwdstack_case() {
  go_case fwdstack ./internal/icmp ./internal/udp ./internal/route \
    -run 'Trace|Tracekit'
}

certwarden_case() {
  go_case certwarden \
    ./internal/tracing ./internal/alerts ./internal/api ./internal/acme \
    ./internal/renewal ./internal/drill ./internal/backup ./cmd/warden-server \
    -run 'Trace|Tracekit'
}

echo "wt-acceptance: tracekit $(cat "$ROOT/sdk/VERSION") at $(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '?')"
echo "wt-acceptance: WT_ROOT=$WT_ROOT mode=$MODE"

run_case platoon platoon_case
run_case tun-cake tun_cake_case
run_case agent-runtime agent_runtime_case
run_case fwdstack fwdstack_case
run_case certwarden certwarden_case

echo
echo "wt-acceptance: pass=$pass fail=$fail skip=$skip"
[ "$fail" -eq 0 ]
