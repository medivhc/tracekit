#!/usr/bin/env bash
# Verify that a release tag is an annotated tag at the expected version.
#
# Usage:
#   scripts/verify-tag.sh            # check v$(tr -d '[:space:]' < sdk/VERSION)
#   scripts/verify-tag.sh vX.Y.Z     # check an explicit tag
#
# Environment:
#   TRACEKIT_TAG_REPO=DIR            # repository to inspect (default: repo root)
#
# Run this after `git tag -a ...` and before `git push origin vX.Y.Z`. The
# release workflow publishes GitHub Release assets from the pushed tag; a
# lightweight tag works for Git but loses the annotation (tagger, message) and
# is rejected by the release checklist.
set -euo pipefail

ROOT="${TRACEKIT_TAG_REPO:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
VERSION_FILE="$ROOT/sdk/VERSION"

if [ ! -f "$VERSION_FILE" ]; then
  echo "verify-tag: missing $VERSION_FILE" >&2
  exit 1
fi

version="$(tr -d '[:space:]' < "$VERSION_FILE")"
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "verify-tag: sdk/VERSION is not X.Y.Z: $version" >&2
  exit 1
fi

want="v${version}"
tag="${1:-$want}"
if ! printf '%s' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "verify-tag: tag must look like vX.Y.Z: $tag" >&2
  exit 1
fi
if [ "$tag" != "$want" ]; then
  echo "verify-tag: tag $tag does not match sdk/VERSION $want" >&2
  exit 1
fi

if ! git -C "$ROOT" rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
  echo "verify-tag: $tag does not exist" >&2
  echo "verify-tag: create it with: git tag -a $tag -m \"tracekit $want\"" >&2
  exit 1
fi

objtype="$(git -C "$ROOT" cat-file -t "refs/tags/$tag")"
if [ "$objtype" != "tag" ]; then
  echo "verify-tag: $tag is a $objtype object, not an annotated tag" >&2
  echo "verify-tag: delete and recreate it with: git tag -a $tag -m \"tracekit $want\"" >&2
  exit 1
fi

if ! git -C "$ROOT" for-each-ref --format='%(contents:subject)' "refs/tags/$tag" \
  | grep -q '[^[:space:]]'; then
  echo "verify-tag: $tag has an empty annotation" >&2
  exit 1
fi

tag_commit="$(git -C "$ROOT" rev-parse "refs/tags/$tag^{commit}")"
head_commit="$(git -C "$ROOT" rev-parse HEAD)"
if ! git -C "$ROOT" merge-base --is-ancestor "$tag_commit" "$head_commit"; then
  echo "verify-tag: $tag points at ${tag_commit:0:7}, which is not an ancestor of HEAD ${head_commit:0:7}" >&2
  exit 1
fi

echo "verify-tag: OK ($tag annotated at ${tag_commit:0:7})"
