#!/usr/bin/env bash
# macOS/POSIX smoke test for the native SDK and CLI runtime paths.
#
# Usage:
#   ./scripts/macos-smoke.sh               # build, emit/query/stats/fleet + ring bench
#   ./scripts/macos-smoke.sh --skip-bench   # skip the ring bench (CI matrix step)
#
# Everything lives under a fresh mktemp directory inside TMPDIR (on macOS this
# is the per-user /var/folders/... location) and is removed on exit unless
# TRACEKIT_KEEP_SMOKE=1 is set.
set -euo pipefail

SKIP_BENCH=0
while [ $# -gt 0 ]; do
    case "$1" in
        --skip-bench)
            SKIP_BENCH=1
            shift
            ;;
        -h|--help)
            sed -n '2,12p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
            exit 0
            ;;
        *)
            echo "macos-smoke: unknown argument $1" >&2
            exit 2
            ;;
    esac
done

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
cd "$ROOT"

if ! command -v "$GO" >/dev/null 2>&1; then
    echo "macos-smoke: $GO not found" >&2
    exit 1
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/tracekit-macos-smoke.XXXXXX")"
if [ "${TRACEKIT_KEEP_SMOKE:-}" = "1" ]; then
    trap ':' EXIT
else
    trap 'rm -rf "$work"' EXIT
fi

bin="$work/tracekit"
if [ "$("$GO" env GOOS)" = "windows" ]; then
    bin="${bin}.exe"
fi

echo "macos-smoke: GOOS=$("$GO" env GOOS) GOARCH=$("$GO" env GOARCH)"
echo "macos-smoke: building CLI"
CGO_ENABLED=0 "$GO" build -o "$bin" ./cmd/tracekit

version="$("$bin" version)"
if ! printf '%s\n' "$version" | grep -Eq '^tracekit [0-9]+\.[0-9]+\.[0-9]+$'; then
    echo "macos-smoke: unexpected version output: $version" >&2
    exit 1
fi
echo "macos-smoke: $version"

out="$work/out"
echo "macos-smoke: emitting sdk-minimal events"
"$GO" run ./example/sdk-minimal -dir "$out"

count="$("$bin" query --dir "$out" --event 'job.*' --format jsonl | wc -l | tr -d ' ')"
if [ "${count:-0}" -lt 1 ]; then
    echo "macos-smoke: query produced no job.* events" >&2
    exit 1
fi

fleet="$work/fleet"
echo "macos-smoke: running fleet-integration -once"
"$GO" run ./example/fleet-integration -once -dir "$fleet" -fail

stats="$("$bin" stats --dir "$fleet" --by event --json)"
if ! printf '%s\n' "$stats" | grep -q '"events"'; then
    echo "macos-smoke: unexpected stats output: $stats" >&2
    exit 1
fi

if [ "$SKIP_BENCH" -eq 0 ]; then
    echo "macos-smoke: ring benchmark"
    "$GO" test -run '^$' -bench '^BenchmarkEmit$' -benchmem -benchtime=100ms .
fi

echo "macos-smoke: OK ($version, data in $work)"
