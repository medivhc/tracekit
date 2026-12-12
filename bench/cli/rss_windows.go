//go:build windows

package main

import "os"

// processPeakRSSKB reports that peak RSS is unavailable. Go's Windows
// ProcessState exposes creation/exit/kernel/user times, but not a peak working
// set; returning 0 with ok=false keeps the benchmark table honest ("n/a")
// instead of printing a misleading 0 MB.
func processPeakRSSKB(*os.ProcessState) (int64, bool) {
	return 0, false
}
