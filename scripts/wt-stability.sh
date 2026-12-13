#!/usr/bin/env bash
# Repeat the five-project W-T acceptance check to measure integration stability.
#
# Usage:
#   WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh
#   WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh --iterations 5 --count 3
#   WT_ROOT=/home/appen/repos ./scripts/wt-stability.sh --mode both --json
#
# Each iteration runs scripts/wt-acceptance.sh in a fresh process. --count N
# additionally repeats every test N times inside that process (WT_REPEAT), so
# state leakage and ordering flakes show up even when the first run is green.
# The script only reads the downstream repositories: --latest uses a temporary
# go.work and --pinned uses each project's own go.mod.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WT_ROOT="${WT_ROOT:-$(cd "$ROOT/.." && pwd)}"
ITERATIONS=3
REPEAT=3
MODE=latest
JSON=0
RUN_MATRIX=1
LOGDIR=""
GO="${GO:-go}"
PROJECTS=(platoon tun-cake agent-runtime fwdstack certwarden)

usage() {
  cat <<'EOF'
usage: scripts/wt-stability.sh [options]

  --iterations N   fresh acceptance processes to run (default 3)
  --count N        repeat each test N times per process (default 3)
  --mode MODE      latest, pinned, or both (default latest)
  --skip-matrix    skip verify-wt-coverage.py and TestWTCoverageMatrix
  --log-dir DIR    copy failing acceptance logs into DIR
  --json           write a machine-readable summary to stdout
  -h, --help       show this help

Environment: WT_ROOT (default: parent of this checkout), GO, WT_REPEAT.
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --iterations) ITERATIONS="${2:?--iterations needs a value}"; shift 2 ;;
    --count) REPEAT="${2:?--count needs a value}"; shift 2 ;;
    --mode) MODE="${2:?--mode needs a value}"; shift 2 ;;
    --skip-matrix) RUN_MATRIX=0; shift ;;
    --log-dir) LOGDIR="${2:?--log-dir needs a value}"; shift 2 ;;
    --json) JSON=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "wt-stability: unknown argument $1 (use --help)" >&2; exit 2 ;;
  esac
done

for pair in "iterations:$ITERATIONS" "count:$REPEAT"; do
  name="${pair%%:*}"
  value="${pair#*:}"
  case "$value" in
    ''|*[!0-9]*)
      echo "wt-stability: --$name must be a positive integer (got $value)" >&2
      exit 2
      ;;
  esac
  if [ "$value" -lt 1 ]; then
    echo "wt-stability: --$name must be >= 1 (got $value)" >&2
    exit 2
  fi
done

case "$MODE" in
  latest|pinned) modes=("$MODE") ;;
  both) modes=(latest pinned) ;;
  *)
    echo "wt-stability: --mode must be latest, pinned, or both (got $MODE)" >&2
    exit 2
    ;;
esac

if [ "$JSON" -eq 1 ]; then
  exec 3>&1
  log() { printf '%s\n' "$*" >&2; }
else
  log() { printf '%s\n' "$*"; }
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
DETAIL="$TMP/iterations.tsv"
: >"$DETAIL"
if [ -n "$LOGDIR" ]; then
  mkdir -p "$LOGDIR"
fi

declare -A pass fail skip runs
for p in "${PROJECTS[@]}"; do
  pass[$p]=0
  fail[$p]=0
  skip[$p]=0
  runs[$p]=0
done

log "wt-stability: tracekit $(cat "$ROOT/sdk/VERSION") at $(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '?')"
log "wt-stability: WT_ROOT=$WT_ROOT mode=$MODE iterations=$ITERATIONS repeat=$REPEAT"

coverage_status=skip
matrix_status=skip
if [ "$RUN_MATRIX" -eq 1 ]; then
  if WT_ROOT="$WT_ROOT" python3 "$ROOT/scripts/verify-wt-coverage.py" --strict-head \
      >"$TMP/coverage.log" 2>&1; then
    coverage_status=pass
  else
    coverage_status=fail
    sed 's/^/  /' "$TMP/coverage.log" >&2 || true
  fi
  log "coverage: $coverage_status ($(tail -n 1 "$TMP/coverage.log" 2>/dev/null || true))"

  if (cd "$ROOT" && "$GO" test -run TestWTCoverageMatrix -count=1 . \
      >"$TMP/matrix.log" 2>&1); then
    matrix_status=pass
  else
    matrix_status=fail
    sed 's/^/  /' "$TMP/matrix.log" >&2 || true
  fi
  log "matrix: $matrix_status"
fi

idx=0
total=$((ITERATIONS * ${#modes[@]}))
infra_fail=0
for i in $(seq 1 "$ITERATIONS"); do
  for m in "${modes[@]}"; do
    idx=$((idx + 1))
    logfile="$TMP/iter-$idx.log"
    start=$(date +%s%N)
    set +e
    env WT_ROOT="$WT_ROOT" WT_REPEAT="$REPEAT" \
      "$ROOT/scripts/wt-acceptance.sh" "--$m" >"$logfile" 2>&1
    status=$?
    set -e
    end=$(date +%s%N)
    duration=$(awk -v s="$start" -v e="$end" 'BEGIN { printf "%.2f", (e - s) / 1e9 }')

    ipass=0
    ifail=0
    iskip=0
    while IFS= read -r line; do
      case "$line" in
        "PASS "*)
          p="${line#PASS }"
          p="${p%% *}"
          ipass=$((ipass + 1))
          pass[$p]=$((pass[$p] + 1))
          runs[$p]=$((runs[$p] + 1))
          ;;
        "FAIL "*)
          p="${line#FAIL }"
          p="${p%% *}"
          ifail=$((ifail + 1))
          fail[$p]=$((fail[$p] + 1))
          runs[$p]=$((runs[$p] + 1))
          ;;
        "SKIP "*)
          p="${line#SKIP }"
          p="${p%% *}"
          iskip=$((iskip + 1))
          skip[$p]=$((skip[$p] + 1))
          runs[$p]=$((runs[$p] + 1))
          ;;
      esac
    done <"$logfile"

    if [ "$status" -ne 0 ] && [ "$ifail" -eq 0 ]; then
      infra_fail=$((infra_fail + 1))
      log "  no per-project FAIL lines"
    fi

    printf '%d\t%s\t%s\t%d\t%d\t%d\t%d\n' \
      "$idx" "$m" "$duration" "$ipass" "$ifail" "$iskip" "$status" >>"$DETAIL"
    log "iteration $idx/$total ($m): exit=$status pass=$ipass fail=$ifail skip=$iskip duration=${duration}s"
    if [ "$status" -ne 0 ]; then
      if [ -n "$LOGDIR" ]; then
        cp "$logfile" "$LOGDIR/iteration-$idx-$m.log"
        log "  failing log: $LOGDIR/iteration-$idx-$m.log"
      fi
      log "  --- last 80 lines of the failing acceptance log ---"
      tail -n 80 "$logfile" | sed 's/^/  /' >&2 || true
    fi
  done
done

log ""
log "project          runs  pass  fail  skip  pass_rate"
total_pass=0
total_fail=0
total_skip=0
for p in "${PROJECTS[@]}"; do
  r=${runs[$p]}
  pa=${pass[$p]}
  fa=${fail[$p]}
  sk=${skip[$p]}
  total_pass=$((total_pass + pa))
  total_fail=$((total_fail + fa))
  total_skip=$((total_skip + sk))
  if [ "$r" -gt 0 ]; then
    rate=$(awk -v p="$pa" -v r="$r" 'BEGIN { printf "%.1f", 100 * p / r }')
  else
    rate="n/a"
  fi
  log "$(printf '%-15s %5d %5d %5d %5d %8s%%' "$p" "$r" "$pa" "$fa" "$sk" "$rate")"
done
total_runs=$((total_pass + total_fail + total_skip))
if [ "$total_runs" -gt 0 ]; then
  total_rate=$(awk -v p="$total_pass" -v r="$total_runs" 'BEGIN { printf "%.1f", 100 * p / r }')
else
  total_rate="n/a"
fi
log "wt-stability: runs=$total_runs pass=$total_pass fail=$total_fail skip=$total_skip pass_rate=${total_rate}% infra_fail=$infra_fail"

ok=1
[ "$total_fail" -eq 0 ] || ok=0
[ "$infra_fail" -eq 0 ] || ok=0
[ "$coverage_status" != fail ] || ok=0
[ "$matrix_status" != fail ] || ok=0

if [ "$JSON" -eq 1 ]; then
  json_escape() { printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'; }
  {
    printf '{\n'
    printf '  "tracekit": "%s",\n' "$(tr -d '[:space:]' <"$ROOT/sdk/VERSION")"
    printf '  "commit": "%s",\n' "$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo '?')"
    printf '  "wt_root": "%s",\n' "$(json_escape "$WT_ROOT")"
    printf '  "mode": "%s",\n' "$MODE"
    printf '  "iterations": %d,\n' "$ITERATIONS"
    printf '  "repeat": %d,\n' "$REPEAT"
    printf '  "coverage": "%s",\n' "$coverage_status"
    printf '  "matrix": "%s",\n' "$matrix_status"
    printf '  "ok": %s,\n' "$([ "$ok" -eq 1 ] && echo true || echo false)"
    printf '  "projects": {\n'
    first=1
    for p in "${PROJECTS[@]}"; do
      [ "$first" -eq 1 ] || printf ',\n'
      first=0
      printf '    "%s": {"runs": %d, "pass": %d, "fail": %d, "skip": %d}' \
        "$p" "${runs[$p]}" "${pass[$p]}" "${fail[$p]}" "${skip[$p]}"
    done
    printf '\n  },\n'
    printf '  "runs": [\n'
    awk -F '\t' 'BEGIN { first = 1 }
      {
        if (!first) printf ",\n"
        first = 0
        printf "    {\"iteration\": %d, \"mode\": \"%s\", \"duration_s\": %s, \"pass\": %d, \"fail\": %d, \"skip\": %d, \"exit\": %d}", $1, $2, $3, $4, $5, $6, $7
      }
      END { printf "\n" }' "$DETAIL"
    printf '  ]\n'
    printf '}\n'
  } >&3
fi

if [ "$ok" -eq 1 ]; then
  log "wt-stability: ok"
  exit 0
fi
log "wt-stability: FAIL"
exit 1
