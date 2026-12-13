#!/usr/bin/env bash
# Repeat the Go and Python SDK test suites to measure SDK stability.
#
# Usage:
#   ./scripts/sdk-stability.sh
#   ./scripts/sdk-stability.sh --iterations 10 --count 3 --json
#   ./scripts/sdk-stability.sh --no-race --log-dir /tmp/sdk-stability
#
# Each iteration runs three independent processes:
#   go-sdk        go test -count=N ./sdk/go/tracekitx
#   go-sdk-race   go test -race -count=1 ./sdk/go/tracekitx
#   python-sdk    PYTHONPATH=sdk/python python -m unittest discover -s sdk/python/tests
#
# The script only reads the repository and writes temporary logs. Failing
# logs are copied to --log-dir and the last 80 lines are printed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ITERATIONS=5
COUNT=3
RACE=1
JSON=0
LOGDIR=""
GO="${GO:-go}"
PYTHON="${PYTHON:-python3}"
if ! command -v "$GO" >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
  GO=/usr/local/go/bin/go
fi

usage() {
  cat <<'EOF'
usage: scripts/sdk-stability.sh [options]

  --iterations N    independent process rounds (default 5)
  --count N         Go -count per go-sdk round (default 3)
  --no-race         skip the go test -race suite
  --log-dir DIR     copy failing logs into DIR
  --json            write a machine-readable summary to stdout
  -h, --help        show this help

Environment: GO (default: go), PYTHON (default: python3).
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --iterations) ITERATIONS="${2:?--iterations needs a value}"; shift 2 ;;
    --count) COUNT="${2:?--count needs a value}"; shift 2 ;;
    --no-race) RACE=0; shift ;;
    --log-dir) LOGDIR="${2:?--log-dir needs a value}"; shift 2 ;;
    --json) JSON=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "sdk-stability: unknown argument $1 (use --help)" >&2; exit 2 ;;
  esac
done

for pair in "iterations:$ITERATIONS" "count:$COUNT"; do
  name="${pair%%:*}"
  value="${pair#*:}"
  case "$value" in
    ''|*[!0-9]*)
      echo "sdk-stability: --$name must be a positive integer (got $value)" >&2
      exit 2
      ;;
  esac
  if [ "$value" -lt 1 ]; then
    echo "sdk-stability: --$name must be >= 1 (got $value)" >&2
    exit 2
  fi
done

if [ "$JSON" -eq 1 ]; then
  exec 3>&1
  log() { printf '%s\n' "$*" >&2; }
else
  log() { printf '%s\n' "$*"; }
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
DETAIL="$TMP/runs.tsv"
: >"$DETAIL"
if [ -n "$LOGDIR" ]; then
  mkdir -p "$LOGDIR"
fi

SUITES=(go-sdk go-sdk-race python-sdk)
[ "$RACE" -eq 1 ] || SUITES=(go-sdk python-sdk)
declare -A runs pass fail
for suite in "${SUITES[@]}"; do
  runs[$suite]=0
  pass[$suite]=0
  fail[$suite]=0
done

go_sdk() { (cd "$ROOT" && "$GO" test -count="$COUNT" ./sdk/go/tracekitx); }
go_sdk_race() { (cd "$ROOT" && "$GO" test -race -count=1 ./sdk/go/tracekitx); }
python_sdk() {
  (cd "$ROOT" && PYTHONPATH=sdk/python "$PYTHON" -m unittest discover -s sdk/python/tests)
}

run_suite() {
  local iteration="$1" suite="$2"; shift 2
  local logfile="$TMP/$suite-$iteration.log"
  local start end duration status
  start=$(date +%s%N)
  set +e
  "$@" >"$logfile" 2>&1
  status=$?
  set -e
  end=$(date +%s%N)
  duration=$(awk -v s="$start" -v e="$end" 'BEGIN { printf "%.2f", (e - s) / 1e9 }')

  runs[$suite]=$((runs[$suite] + 1))
  printf '%d\t%s\t%s\t%d\n' "$iteration" "$suite" "$duration" "$status" >>"$DETAIL"
  if [ "$status" -eq 0 ]; then
    pass[$suite]=$((pass[$suite] + 1))
    log "iteration $iteration/$ITERATIONS $suite: PASS (${duration}s)"
  else
    fail[$suite]=$((fail[$suite] + 1))
    log "iteration $iteration/$ITERATIONS $suite: FAIL exit=$status (${duration}s)"
    if [ -n "$LOGDIR" ]; then
      cp "$logfile" "$LOGDIR/$suite-$iteration.log"
      log "  failing log: $LOGDIR/$suite-$iteration.log"
    fi
    log "  --- last 80 lines of the failing $suite log ---"
    tail -n 80 "$logfile" | sed 's/^/  /' >&2 || true
  fi
}

log "sdk-stability: tracekit $(cat "$ROOT/sdk/VERSION") at $(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '?')"
log "sdk-stability: iterations=$ITERATIONS count=$COUNT race=$RACE"

for i in $(seq 1 "$ITERATIONS"); do
  run_suite "$i" go-sdk go_sdk
  if [ "$RACE" -eq 1 ]; then
    run_suite "$i" go-sdk-race go_sdk_race
  fi
  run_suite "$i" python-sdk python_sdk
done

log ""
log "suite           runs  pass  fail  pass_rate"
total_runs=0
total_pass=0
total_fail=0
for suite in "${SUITES[@]}"; do
  r=${runs[$suite]}
  pa=${pass[$suite]}
  fa=${fail[$suite]}
  total_runs=$((total_runs + r))
  total_pass=$((total_pass + pa))
  total_fail=$((total_fail + fa))
  if [ "$r" -gt 0 ]; then
    rate=$(awk -v p="$pa" -v r="$r" 'BEGIN { printf "%.1f", 100 * p / r }')
  else
    rate="n/a"
  fi
  log "$(printf '%-15s %5d %5d %5d %8s%%' "$suite" "$r" "$pa" "$fa" "$rate")"
done

if [ "$total_runs" -gt 0 ]; then
  total_rate=$(awk -v p="$total_pass" -v r="$total_runs" 'BEGIN { printf "%.1f", 100 * p / r }')
else
  total_rate="n/a"
fi
log "sdk-stability: runs=$total_runs pass=$total_pass fail=$total_fail pass_rate=${total_rate}%"

if [ "$JSON" -eq 1 ]; then
  {
    printf '{\n'
    printf '  "tracekit": "%s",\n' "$(tr -d '[:space:]' <"$ROOT/sdk/VERSION")"
    printf '  "commit": "%s",\n' "$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '?')"
    printf '  "iterations": %d,\n' "$ITERATIONS"
    printf '  "count": %d,\n' "$COUNT"
    printf '  "race": %s,\n' "$([ "$RACE" -eq 1 ] && echo true || echo false)"
    printf '  "ok": %s,\n' "$([ "$total_fail" -eq 0 ] && echo true || echo false)"
    printf '  "suites": {\n'
    first=1
    for suite in "${SUITES[@]}"; do
      [ "$first" -eq 1 ] || printf ',\n'
      first=0
      printf '    "%s": {"runs": %d, "pass": %d, "fail": %d}' \
        "$suite" "${runs[$suite]}" "${pass[$suite]}" "${fail[$suite]}"
    done
    printf '\n  },\n'
    printf '  "runs": [\n'
    awk -F '\t' 'BEGIN { first = 1 }
      {
        if (!first) printf ",\n"
        first = 0
        printf "    {\"iteration\": %d, \"suite\": \"%s\", \"duration_s\": %s, \"exit\": %d}", $1, $2, $3, $4
      }
      END { printf "\n" }' "$DETAIL"
    printf '  ]\n'
    printf '}\n'
  } >&3
fi

[ "$total_fail" -eq 0 ]
