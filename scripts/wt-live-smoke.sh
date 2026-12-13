#!/usr/bin/env bash
# Real-link trace sampling for the five W-T projects.
#
# Each sample runs a real product path (or the project's own end-to-end trace
# test when the product has no trace-enabled daemon yet), writes NDJSON, and
# checks that the expected key events actually appear. The downstream
# repositories are only read: fwdstack uses `go test -overlay` to add a
# throwaway probe without touching its worktree.
#
# Usage:
#   WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh
#   WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --json
#   WT_ROOT=/home/appen/repos ./scripts/wt-live-smoke.sh --log-dir /tmp/t37-live
#
# Requirements: Linux, root/CAP_NET_ADMIN for the tun-cake daemon sample,
# curl, Go 1.23+, Python 3.8+, and a platoon `.venv` for its pytest sample.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WT_ROOT="${WT_ROOT:-$(cd "$ROOT/.." && pwd)}"
GO="${GO:-go}"
JSON=0
KEEP=0
LOGDIR=""
PROJECTS=()

usage() {
  cat <<'EOF'
usage: scripts/wt-live-smoke.sh [options]

  --project NAME   only run one project (repeatable)
  --log-dir DIR    copy result JSON and logs into DIR
  --keep           keep the temporary work directory and print its path
  --json           print a machine-readable summary to stdout
  -h, --help       show this help

Environment: WT_ROOT (default: parent of this checkout), GO.
The tun-cake sample needs root/CAP_NET_ADMIN; it creates and removes a
short-lived TUN interface. The fwdstack sample uses `go test -overlay` and
does not modify the downstream worktree.
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --project) PROJECTS+=("${2:?--project needs a value}"); shift 2 ;;
    --project=*) PROJECTS+=("${1#--project=}"); shift ;;
    --log-dir) LOGDIR="${2:?--log-dir needs a value}"; shift 2 ;;
    --keep) KEEP=1; shift ;;
    --json) JSON=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "wt-live-smoke: unknown argument $1 (use --help)" >&2; exit 2 ;;
  esac
done

if ! command -v "$GO" >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
  GO=/usr/local/go/bin/go
fi
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"
if [ "${#PROJECTS[@]}" -eq 0 ]; then
  PROJECTS=(platoon tun-cake agent-runtime fwdstack certwarden)
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/tracekit-t37-live.XXXXXX")"
RESULTS="$WORK/results"
mkdir -p "$RESULTS"

cleanup() {
  if [ "$KEEP" -eq 0 ]; then
    rm -rf "$WORK"
  else
    echo "wt-live-smoke: work directory kept at $WORK" >&2
  fi
}
trap cleanup EXIT

PROJECT_TRACE=""
PROJECT_LOG=""
PROJECT_MODE=""
PROJECT_ERROR=""

# stop_pid sends TERM, waits briefly, then KILLs. It always reaps the child.
stop_pid() {
  local pid="$1"
  kill -TERM "$pid" 2>/dev/null || true
  local i
  for i in $(seq 1 50); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  if kill -0 "$pid" 2>/dev/null; then
    kill -KILL "$pid" 2>/dev/null || true
  fi
  wait "$pid" 2>/dev/null || true
}

check_project() {
  local name="$1" trace="$2" expected="$3" mode="$4" log="$5" start="$6" error="$7" branch="$8" head="$9"
  local out="$RESULTS/$name.json"
  python3 - "$name" "$trace" "$expected" "$mode" "$log" "$start" "$error" "$branch" "$head" "$out" <<'PY'
import collections, datetime, json, os, sys, time
from pathlib import Path

name, trace, expected_csv, mode, log, start, error, branch, head, out = sys.argv[1:11]
expected = [x for x in expected_csv.split(",") if x]
events = collections.Counter()
levels = collections.Counter()
trace_ids = set()
files = []
if trace:
    root = Path(trace)
    if root.exists():
        for path in sorted(root.rglob("*.ndjson")):
            files.append(str(path))
            try:
                with path.open(encoding="utf-8") as fh:
                    for line in fh:
                        line = line.strip()
                        if not line:
                            continue
                        try:
                            ev = json.loads(line)
                        except json.JSONDecodeError:
                            continue
                        events[str(ev.get("event", ""))] += 1
                        levels[str(ev.get("level", ""))] += 1
                        tid = ev.get("trace")
                        if tid:
                            trace_ids.add(str(tid))
            except OSError as exc:
                error = error or f"read {path}: {exc}"
missing = [x for x in expected if events.get(x, 0) == 0]
if not files:
    error = error or "no NDJSON segments found"
if missing:
    error = error or "missing expected events: " + ", ".join(missing)
status = "pass" if not error else "fail"
try:
    duration = round(float(start) - time.time(), 3)
except Exception:
    duration = None
result = {
    "schema": 1,
    "project": name,
    "status": status,
    "mode": mode,
    "git_branch": branch,
    "git_head": head,
    "checked_at": datetime.datetime.now().astimezone().isoformat(timespec="seconds"),
    "duration_s": abs(duration) if duration is not None else None,
    "trace_dir": trace,
    "files": files,
    "event_count": sum(events.values()),
    "events": dict(sorted(events.items())),
    "levels": dict(sorted(levels.items())),
    "trace_ids": len(trace_ids),
    "expected": expected,
    "missing": missing,
    "error": error,
    "log": log,
}
Path(out).write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
print(("PASS" if status == "pass" else "FAIL") + f" {name}: mode={mode} events={sum(events.values())} files={len(files)}" +
      (f" missing={missing}" if missing else "") + (f" error={error}" if error else ""))
sys.exit(0 if status == "pass" else 1)
PY
}

run_platoon() {
  local dir="$WT_ROOT/platoon" trace="$WORK/platoon/pytest"
  PROJECT_MODE="pytest-e2e"
  PROJECT_LOG="$WORK/platoon.log"
  mkdir -p "$trace" "$WORK/platoon"
  if [ ! -x "$dir/.venv/bin/python" ]; then
    PROJECT_ERROR="platoon .venv is missing"
    return 1
  fi
  if ! ( cd "$dir" && .venv/bin/python -m pytest tests/e2e/test_tracing.py -q --basetemp="$trace" ) >"$PROJECT_LOG" 2>&1; then
    PROJECT_ERROR="pytest tests/e2e/test_tracing.py failed"
    return 1
  fi
  PROJECT_TRACE="$trace"
}

run_certwarden() {
  local dir="$WT_ROOT/certwarden" trace="$WORK/certwarden/trace" data="$WORK/certwarden/data"
  PROJECT_MODE="cli-migrate"
  PROJECT_LOG="$WORK/certwarden.log"
  mkdir -p "$trace" "$data"
  if ! ( cd "$dir" && CERTWARDEN_TRACE_DIR="$trace" "$GO" run ./cmd/warden-server migrate \
      --data-dir "$data" --db "$data/certwarden.db" ) >"$PROJECT_LOG" 2>&1; then
    PROJECT_ERROR="certwarden migrate failed"
    return 1
  fi
  PROJECT_TRACE="$trace"
}

run_agent_runtime() {
  local dir="$WT_ROOT/agent-runtime" bin="$WORK/agent-runtime" trace="$WORK/agent/trace" data="$WORK/agent/data"
  local port pid token code i ok=0
  PROJECT_MODE="serve-healthz"
  PROJECT_LOG="$WORK/agent-runtime.log"
  mkdir -p "$trace" "$data" "$WORK/agent"
  if ! ( cd "$dir" && "$GO" build -o "$bin" ./cmd/agent-runtime ) >"$WORK/agent-runtime-build.log" 2>&1; then
    PROJECT_ERROR="agent-runtime build failed"
    return 1
  fi
  port="$(python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
)"
  AGENT_RUNTIME_LISTEN="127.0.0.1:$port" \
  AGENT_RUNTIME_DATA_DIR="$data" \
  AGENT_TRACE_DIR="$trace" \
  AGENT_TRACE_LEVEL=info \
    "$bin" serve >"$PROJECT_LOG" 2>&1 &
  pid=$!
  for i in $(seq 1 100); do
    [ -f "$data/api-token" ] && break
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  token="$(awk 'NF && $1 !~ /^#/ {print; exit}' "$data/api-token" 2>/dev/null || true)"
  for i in $(seq 1 100); do
    code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 2 \
      -H "Authorization: Bearer $token" "http://127.0.0.1:$port/v1/healthz" 2>/dev/null || true)"
    if [ "$code" = "200" ]; then ok=1; break; fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  stop_pid "$pid"
  if [ "$ok" -ne 1 ]; then
    PROJECT_ERROR="agent-runtime /v1/healthz did not return 200"
    return 1
  fi
  PROJECT_TRACE="$trace"
}

run_tun_cake() {
  local dir="$WT_ROOT/tun-cake" bin="$WORK/bin/tun-cake" trace="$WORK/tun-cake/trace" ctl="$WORK/tun-cake"
  local tun="t37t$$" pid i ok=0
  PROJECT_MODE="daemon-run"
  PROJECT_LOG="$WORK/tun-cake.log"
  mkdir -p "$trace" "$ctl" "$WORK/bin"
  if ! ( cd "$dir" && "$GO" build -o "$bin" ./cmd/tun-cake ) >"$WORK/tun-cake-build.log" 2>&1; then
    PROJECT_ERROR="tun-cake build failed"
    return 1
  fi
  "$bin" --run --tun "$tun" --trace-dir "$trace" --socket "$ctl/control.sock" \
    --metrics-listen '' >"$PROJECT_LOG" 2>&1 &
  pid=$!
  for i in $(seq 1 100); do
    if grep -q 'trace session started' "$PROJECT_LOG" 2>/dev/null; then ok=1; break; fi
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  if [ "$ok" -eq 1 ]; then sleep 0.5; fi
  stop_pid "$pid"
  ip link del "$tun" >/dev/null 2>&1 || true
  if [ "$ok" -ne 1 ]; then
    PROJECT_ERROR="tun-cake --run did not start a trace session (needs root/CAP_NET_ADMIN)"
    return 1
  fi
  PROJECT_TRACE="$trace"
}

run_fwdstack() {
  local dir="$WT_ROOT/fwdstack" trace="$WORK/fwdstack/trace" overlay="$WORK/fwdstack/overlay"
  PROJECT_MODE="udp-overlay-test"
  PROJECT_LOG="$WORK/fwdstack.log"
  mkdir -p "$trace" "$overlay"
  cat >"$overlay/t37_live_test.go" <<'GO'
package udp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/medivhc/fwdstack/internal/testutil"
	"github.com/medivhc/fwdstack/internal/trace"
)

// TestT37LiveTraceNDJSON exercises the real UDP mux with a disk tracer so the
// tracekit side can verify external NDJSON evidence without modifying fwdstack.
func TestT37LiveTraceNDJSON(t *testing.T) {
	dir := os.Getenv("T37_TRACE_DIR")
	if dir == "" {
		t.Skip("T37_TRACE_DIR not set")
	}
	tr, err := trace.New(trace.Config{Path: filepath.Join(dir, "fwdstack.ndjson")})
	if err != nil {
		t.Fatalf("trace.New: %v", err)
	}
	m := NewMux(Config{Trace: tr, MaxEndpoints: 8}, &captureTx{})
	local := mustAddrPort(t, "192.0.2.1:5353")
	ep, err := m.Bind(local)
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	remote := mustAddrPort(t, "198.51.100.10:12345")
	in := testutil.BuildIPv4UDP(remote, local, []byte("hello"))
	info := parseIPv4(t, in)
	handled, err := m.Deliver(in, info)
	if err != nil || !handled {
		t.Fatalf("Deliver = %v, %v", handled, err)
	}
	if _, err := ep.WriteTo([]byte("reply"), remote); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if err := ep.Close(); err != nil {
		t.Fatalf("endpoint Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("mux Close: %v", err)
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("trace Close: %v", err)
	}
}
GO
  cat >"$overlay/overlay.json" <<EOF
{"Replace": {"$dir/internal/udp/t37_live_test.go": "$overlay/t37_live_test.go"}}
EOF
  if ! ( cd "$dir" && T37_TRACE_DIR="$trace" "$GO" test -vet=off -overlay "$overlay/overlay.json" \
      ./internal/udp -run TestT37LiveTraceNDJSON -count=1 -v ) >"$PROJECT_LOG" 2>&1; then
    PROJECT_ERROR="fwdstack UDP overlay trace test failed"
    return 1
  fi
  PROJECT_TRACE="$trace"
}

run_project() {
  local name="$1"
  PROJECT_TRACE=""
  PROJECT_LOG="$WORK/$name.log"
  PROJECT_MODE=""
  PROJECT_ERROR=""
  case "$name" in
    platoon) run_platoon ;;
    tun-cake) run_tun_cake ;;
    agent-runtime) run_agent_runtime ;;
    fwdstack) run_fwdstack ;;
    certwarden) run_certwarden ;;
    *) PROJECT_ERROR="unknown project"; return 1 ;;
  esac
}

declare -A EXPECTED=(
  [platoon]="pipeline.stage.start,task.dispatch,task.deliver,acceptance.result"
  [tun-cake]="session.start,session.stop"
  [agent-runtime]="process.start,api.request"
  [fwdstack]="udp.mux.open,udp.endpoint.bind,udp.deliver,udp.write,udp.endpoint.close,udp.mux.close"
  [certwarden]="process.start,process.stop"
)

FAILED=0
for project in "${PROJECTS[@]}"; do
  start="$(date +%s)"
  PROJECT_BRANCH="$(git -C "$WT_ROOT/$project" rev-parse --abbrev-ref HEAD 2>/dev/null || echo unknown)"
  PROJECT_HEAD="$(git -C "$WT_ROOT/$project" rev-parse --short HEAD 2>/dev/null || echo unknown)"
  if run_project "$project"; then
    :
  else
    PROJECT_ERROR="${PROJECT_ERROR:-$project sample failed}"
  fi
  if ! check_project "$project" "$PROJECT_TRACE" "${EXPECTED[$project]:-}" \
      "$PROJECT_MODE" "$PROJECT_LOG" "$start" "$PROJECT_ERROR" "$PROJECT_BRANCH" "$PROJECT_HEAD"; then
    FAILED=$((FAILED + 1))
  fi
done

python3 - "$RESULTS" "$WT_ROOT" <<'PY' >"$WORK/summary.json"
import datetime, glob, json, os, sys
results_dir, wt_root = sys.argv[1:3]
projects = {}
for path in sorted(glob.glob(os.path.join(results_dir, "*.json"))):
    with open(path, encoding="utf-8") as fh:
        item = json.load(fh)
    projects[item["project"]] = item
summary = {
    "schema": 1,
    "generated_at": datetime.datetime.now().astimezone().isoformat(timespec="seconds"),
    "wt_root": wt_root,
    "checked": len(projects),
    "passed": sum(1 for p in projects.values() if p["status"] == "pass"),
    "failed": sum(1 for p in projects.values() if p["status"] != "pass"),
    "projects": projects,
}
summary["ok"] = summary["failed"] == 0
print(json.dumps(summary, ensure_ascii=False, indent=2))
PY

if [ -n "$LOGDIR" ]; then
  mkdir -p "$LOGDIR"
  cp -a "$RESULTS"/. "$LOGDIR"/
  cp -a "$WORK"/*.log "$LOGDIR"/ 2>/dev/null || true
  cp -a "$WORK/summary.json" "$LOGDIR"/
fi

if [ "$JSON" -eq 1 ]; then
  cat "$WORK/summary.json"
else
  python3 - "$WORK/summary.json" <<'PY'
import json, sys
s = json.load(open(sys.argv[1], encoding="utf-8"))
print(f"{'project':14} {'status':6} {'head':10} {'mode':20} {'events':>7}  expected")
for name, p in s["projects"].items():
    print(f"{name:14} {p['status']:6} {p.get('git_head',''):10} {p['mode']:20} {p['event_count']:7}  {','.join(p['expected'])}")
print(f"wt-live-smoke: checked={s['checked']} passed={s['passed']} failed={s['failed']}")
PY
fi

if [ "$FAILED" -gt 0 ]; then
  exit 1
fi
