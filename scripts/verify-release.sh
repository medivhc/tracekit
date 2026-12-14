#!/usr/bin/env bash
# Verify a tracekit release package locally.
#
# Mirrors the "Build release binaries" step in .github/workflows/release.yml:
# cross-compile the CLI for Linux/macOS/Windows on amd64/arm64, write
# SHA256SUMS, and confirm the host binary reports sdk/VERSION.
#
# Usage:
#   scripts/verify-release.sh              # six targets into a temp dir
#   scripts/verify-release.sh --out DIR    # keep artifacts in DIR
#   scripts/verify-release.sh --quick      # host target only
#   scripts/verify-release.sh --tag-check  # require vX.Y.Z to be annotated
#
# The tag workflow is still the source of truth; this script is the pre-tag
# check and must stay in sync with it.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"
OUT=""
QUICK=0
TAG_CHECK=0

usage() {
  sed -n '2,15p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

while [ $# -gt 0 ]; do
  case "$1" in
    --out)
      if [ $# -lt 2 ]; then
        echo "verify-release: --out needs a directory" >&2
        exit 2
      fi
      OUT="$2"
      shift 2
      ;;
    --quick)
      QUICK=1
      shift
      ;;
    --tag-check)
      TAG_CHECK=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "verify-release: unknown argument $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

cd "$ROOT"

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "verify-release: $GO not found" >&2
  exit 1
fi

version="$(tr -d '[:space:]' < sdk/VERSION)"
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "verify-release: sdk/VERSION is not X.Y.Z: $version" >&2
  exit 1
fi

notes="docs/releases/v${version}.md"
if [ ! -f "$notes" ]; then
  echo "verify-release: missing release notes: $notes" >&2
  exit 1
fi

if [ "$TAG_CHECK" -eq 1 ]; then
  bash "$ROOT/scripts/verify-tag.sh" "v${version}"
fi

if command -v sha256sum >/dev/null 2>&1; then
  hash_cmd=(sha256sum)
elif command -v shasum >/dev/null 2>&1; then
  hash_cmd=(shasum -a 256)
else
  echo "verify-release: sha256sum/shasum not found" >&2
  exit 1
fi

if [ -z "$OUT" ]; then
  OUT="$(mktemp -d "${TMPDIR:-/tmp}/tracekit-release-XXXXXX")"
  trap 'rm -rf "$OUT"' EXIT
fi
mkdir -p "$OUT"

if [ "$QUICK" -eq 1 ]; then
  targets="$(go env GOOS)/$(go env GOARCH)"
else
  targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
fi

for target in $targets; do
  os="${target%/*}"
  arch="${target#*/}"
  ext=""
  if [ "$os" = "windows" ]; then
    ext=".exe"
  fi
  out="$OUT/tracekit_${version}_${os}_${arch}${ext}"
  echo "verify-release: building $out"
  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 \
    "$GO" build -trimpath -buildvcs=true -ldflags="-s -w" \
    -o "$out" ./cmd/tracekit
done

(
  cd "$OUT"
  rm -f SHA256SUMS
  "${hash_cmd[@]}" tracekit_* > SHA256SUMS
  "${hash_cmd[@]}" -c SHA256SUMS >/dev/null
)

host="$OUT/tracekit_${version}_$(go env GOOS)_$(go env GOARCH)"
if [ "$(go env GOOS)" = "windows" ]; then
  host="${host}.exe"
fi
if [ ! -x "$host" ]; then
  echo "verify-release: host binary not found: $host" >&2
  exit 1
fi
got="$("$host" version | awk '{print $2}')"
if [ "$got" != "$version" ]; then
  echo "verify-release: $host reports $got, want $version" >&2
  exit 1
fi

echo "verify-release: OK (v${version}, $(printf '%s\n' $targets | wc -w | tr -d ' ') target(s), $OUT)"
