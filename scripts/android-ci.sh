#!/usr/bin/env bash
# Run tracekit's platform smoke test and the ring benchmark on an Android
# emulator. The CI job supplies ANDROID_NDK_HOME; NDK/cgo is used only to link
# the amd64 test harness, while the shipped android/arm64 build stays pure Go.
set -euo pipefail

if [ -z "${ANDROID_NDK_HOME:-}" ]; then
	for sdk_root in "${ANDROID_SDK_ROOT:-}" "${ANDROID_HOME:-}"; do
		if [ -n "$sdk_root" ] && [ -d "$sdk_root/ndk" ]; then
			ANDROID_NDK_HOME=$(find "$sdk_root/ndk" -mindepth 1 -maxdepth 1 -type d | sort -V | tail -n 1)
			break
		fi
	done
fi
: "${ANDROID_NDK_HOME:?ANDROID_NDK_HOME is required for the Android test harness}"
export ANDROID_NDK_HOME

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

api=${ANDROID_API:-21}
host_tag=linux-x86_64
cc="$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/$host_tag/bin/x86_64-linux-android${api}-clang"
if [ ! -x "$cc" ]; then
	echo "android-ci: compiler not found: $cc" >&2
	exit 1
fi

work=${TMPDIR:-/tmp}/tracekit-android-ci
mkdir -p "$work"

export CC="$cc"
export CGO_ENABLED=1
export GOOS=android
export GOARCH=amd64

go test -c -o "$work/tracekit-core.test" .

adb shell rm -rf /data/local/tmp/tracekit
adb shell mkdir -p /data/local/tmp/tracekit
adb push "$work/tracekit-core.test" /data/local/tmp/tracekit/tracekit-core.test
adb shell chmod 755 /data/local/tmp/tracekit/tracekit-core.test

echo "android-ci: core platform tests"
adb shell "TMPDIR=/data/local/tmp/tracekit /data/local/tmp/tracekit/tracekit-core.test \
	-test.v -test.run '^TestAndroidPlatformSmoke$'"

echo "android-ci: ring benchmark"
adb shell "TMPDIR=/data/local/tmp/tracekit /data/local/tmp/tracekit/tracekit-core.test \
	-test.run '^$' -test.bench '^BenchmarkEmit$' -test.benchmem -test.benchtime=200ms"

echo "android-ci: OK"
