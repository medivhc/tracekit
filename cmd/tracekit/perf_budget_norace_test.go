//go:build !race

package main

import "time"

// perfPerEventBudget is deliberately generous: the documented baseline is a
// few microseconds per event, so this only catches order-of-magnitude
// regressions (for example accidental re-decoding or full-file buffering).
const perfPerEventBudget = 250 * time.Microsecond
