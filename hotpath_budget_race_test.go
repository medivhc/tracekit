//go:build race

package tracekit

import "time"

// The race detector adds instrumentation to every atomic and memory access, so
// the hot-path ceiling is not meaningful in this build. The normal CI job
// enforces the real budget; keep the constants defined so the shared test file
// still compiles under -race.
const raceBuild = true

const emitBudget = 200 * time.Nanosecond
