#!/usr/bin/env sh
# Android/Termux smoke test. Run inside Termux from the repository root:
#
#   pkg install golang
#   scripts/termux-smoke.sh
#
# Termux sets TMPDIR to $PREFIX/tmp; the script keeps all data below
# $TMPDIR/tracekit-termux-smoke so it never relies on a root-owned /tmp or on
# shared-storage permissions.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

work="${TMPDIR:-$HOME/.cache}/tracekit-termux-smoke"
mkdir -p "$work"
export CGO_ENABLED=0

echo "termux-smoke: GOOS=$(go env GOOS) GOARCH=$(go env GOARCH)"
go build -o "$work/tracekit" ./cmd/tracekit
"$work/tracekit" version

dir="$work/out"
go run ./example/sdk-minimal -dir "$dir"

count=$("$work/tracekit" query --dir "$dir" --event 'job.*' --format jsonl | wc -l | tr -d ' ')
if [ "${count:-0}" -lt 1 ]; then
	echo "termux-smoke: query produced no job.* events" >&2
	exit 1
fi

echo "termux-smoke: ring benchmark"
go test -run '^$' -bench '^BenchmarkEmit$' -benchmem -benchtime=200ms .

echo "termux-smoke: OK (data in $work)"
