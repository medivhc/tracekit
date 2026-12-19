//go:build !windows

package main

import (
	"os"
	"runtime"
	"syscall"
)

// processPeakRSSKB returns the child's peak resident set size in KiB from
// wait4 rusage. Linux and Android report ru_maxrss in KiB; Darwin reports it
// in bytes, so rusagePeakRSSKB normalizes both to the same unit.
func processPeakRSSKB(ps *os.ProcessState) (int64, bool) {
	if ps == nil {
		return 0, false
	}
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok || ru == nil {
		return 0, false
	}
	return rusagePeakRSSKB(runtime.GOOS, ru.Maxrss), true
}
