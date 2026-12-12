//go:build !race

package tracekit

import "time"

// raceBuild lets the shared budget test skip itself under -race without
// duplicating the measurement body.
const raceBuild = false

// emitBudget is the documented hot-path ceiling: one Emit must stay below
// 200ns and perform no heap allocations on every supported platform.
const emitBudget = 200 * time.Nanosecond
