//go:build race

package main

import "time"

// perfPerEventBudget is deliberately generous: the documented baseline is a
// few microseconds per event, and the race detector adds a large constant
// factor. This only catches order-of-magnitude regressions.
const perfPerEventBudget = 3 * time.Millisecond
