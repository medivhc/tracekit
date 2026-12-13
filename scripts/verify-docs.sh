#!/usr/bin/env bash
# Verify the Markdown documentation the way CI does.
#
# The docsite test suite walks every Markdown file, resolves local links,
# enforces the docs/index.md sitemap, and pins the API reference / query example
# hubs to their detailed pages. It also checks the mkdocs navigation and the
# Docs workflow; `scripts/verify-docsite.sh` performs the actual site build.
#
# Usage:
#   ./scripts/verify-docs.sh
#   GO=go ./scripts/verify-docs.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="${GO:-go}"

if ! command -v "$GO" >/dev/null 2>&1; then
  echo "verify-docs: $GO not found" >&2
  exit 1
fi

cd "$ROOT"

printf '\n==> resolve local Markdown links and the docs/index.md sitemap\n'
"$GO" test . -run 'TestDocs|TestMkdocs' -count=1 -v

printf '\ndocs verified: no broken local links; every docs/ page is reachable from docs/index.md; mkdocs nav is valid\n'
