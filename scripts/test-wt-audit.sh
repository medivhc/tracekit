#!/usr/bin/env bash
# Offline gate for the five-project W-T audit tooling (T-40).
#
# Runs the shared-library unit tests and validates testdata/wt-coverage.json
# against testdata/event-catalog.json. It does not need the downstream
# checkouts, so it is safe in any CI checkout. The live audits are:
#
#   python3 scripts/verify-wt-coverage.py --strict-head --json
#   python3 scripts/verify-wt-regression.py --ref origin/main --strict-main --strict-drift
#
# Usage:
#   ./scripts/test-wt-audit.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON="${PYTHON:-python3}"
cd "$ROOT"

"$PYTHON" -m unittest discover -s scripts/tests -t scripts/tests -v
"$PYTHON" scripts/verify-wt-coverage.py --validate-only
"$PYTHON" scripts/verify-wt-coverage.py --validate-only --json >/dev/null

echo "test-wt-audit: library tests and matrix schema are valid"
