//go:build !windows

package main

import (
	"os"
	"syscall"
)

// processPeakRSSKB returns the child's peak resident set size in KiB from
// wait4 rusage. Android/Termux uses the same fields as Linux.
func processPeakRSSKB(ps *os.ProcessState) (int64, bool) {
	if ps == nil {
		return 0, false
	}
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok || ru == nil {
		return 0, false
	}
	return ru.Maxrss, true
}
