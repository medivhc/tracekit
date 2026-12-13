#!/usr/bin/env bash
# Validate the mkdocs site configuration and, when mkdocs is installed, build
# it exactly the way the Docs workflow does. The build is measured against the
# T-40 performance budget in scripts/docsite_budget.py (time, total HTML and
# largest page); override the limits with DOCSITE_MAX_SECONDS,
# DOCSITE_MAX_SITE_MB, DOCSITE_MAX_PAGE_MB and DOCSITE_MIN_PAGES.
#
# Usage:
#   ./scripts/verify-docsite.sh
#   PYTHON=python3 ./scripts/verify-docsite.sh
#
# CI runs `pip install -r requirements-docs.txt` first, so the build step is
# mandatory there. Local runs without mkdocs still validate nav targets.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-python3}"
cd "$ROOT"

"$PYTHON" - <<'PY'
import pathlib
import sys

try:
    import yaml
except ImportError:  # pragma: no cover - CI installs requirements-docs.txt
    sys.exit("verify-docsite: PyYAML is required (pip install -r requirements-docs.txt)")

root = pathlib.Path(".")
config_path = root / "mkdocs.yml"
if not config_path.is_file():
    sys.exit("verify-docsite: mkdocs.yml is missing")
config = yaml.safe_load(config_path.read_text(encoding="utf-8"))
if not isinstance(config, dict):
    sys.exit("verify-docsite: mkdocs.yml is not a mapping")

docs_dir = root / str(config.get("docs_dir", "docs"))
if not docs_dir.is_dir():
    sys.exit("verify-docsite: docs_dir %s is missing" % docs_dir)
required = [
    "python-sdk/index.md",
    "sdk/python.md",
    "wt-adoption-kit-v2.md",
    "benchmarks.md",
]

targets = []

def walk(node):
    if isinstance(node, str):
        targets.append(node)
    elif isinstance(node, list):
        for item in node:
            walk(item)
    elif isinstance(node, dict):
        for value in node.values():
            walk(value)

walk(config.get("nav") or [])
if not targets:
    sys.exit("verify-docsite: nav has no page targets")

seen = set()
problems = []
for target in targets:
    if target.startswith(("http://", "https://")):
        continue
    path = target.split("#", 1)[0]
    if not path:
        continue
    seen.add(path)
    if not (docs_dir / path).is_file():
        problems.append("nav target missing: %s" % path)
for path in required:
    if path not in seen:
        problems.append("nav does not include required page: %s" % path)
if problems:
    sys.exit("verify-docsite:\n  " + "\n  ".join(problems))

print("verify-docsite: mkdocs.yml nav is valid (%d pages, docs_dir=%s)"
      % (len(seen), docs_dir))
PY

if "$PYTHON" -c 'import mkdocs' >/dev/null 2>&1; then
  echo "verify-docsite: building with mkdocs under the performance budget"
  "$PYTHON" "$ROOT/scripts/docsite_budget.py" --root "$ROOT"
  test -f site/index.html
  echo "verify-docsite: site built at $ROOT/site"
else
  echo "verify-docsite: mkdocs not installed; skipping build" >&2
  echo "verify-docsite: pip install -r requirements-docs.txt to build the site" >&2
fi
