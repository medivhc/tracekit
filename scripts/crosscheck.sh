#!/usr/bin/env sh
# Cross-build tracekit and compile every test/benchmark binary for one target.
#
# Usage: scripts/crosscheck.sh GOOS GOARCH [OUTDIR]
# Example: scripts/crosscheck.sh android arm64 /tmp/tracekit-android-arm64
#
# The shipped library and CLI are pure Go, so CGO_ENABLED is pinned to 0. The
# test binaries are compiled, not executed: use scripts/android-ci.sh (device)
# or scripts/windows-smoke.ps1 (Windows) for runtime smoke tests.
set -eu

os=${1:?GOOS is required}
arch=${2:?GOARCH is required}
out=${3:-"${TMPDIR:-/tmp}/tracekit-cross-${os}-${arch}"}

export CGO_ENABLED=0
export GOOS="$os"
export GOARCH="$arch"

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

mkdir -p "$out"
echo "crosscheck: GOOS=$GOOS GOARCH=$GOARCH CGO_ENABLED=$CGO_ENABLED"
go build ./...
go vet ./...

count=0
for pkg in $(go list ./...); do
	name=$(printf '%s' "$pkg" | tr '/' '_')
	if go test -c -o "$out/$name.test" "$pkg" >/dev/null 2>&1; then
		count=$((count + 1))
	else
		# Packages without test files still need to build. Re-run the compile
		# without suppressing output so a real failure is visible and fatal.
		go test -c -o "$out/$name.test" "$pkg"
	fi
done

echo "crosscheck: compiled $count test/benchmark packages into $out"
