package main

// rusagePeakRSSKB converts a wait4(2) ru_maxrss value to KiB. Linux and
// Android report KiB, while Darwin reports bytes. Keeping the conversion in a
// platform-neutral helper lets the benchmark table use the same MiB unit on
// Linux, macOS and Android without changing the Windows "n/a" path.
func rusagePeakRSSKB(goos string, maxrss int64) int64 {
	if maxrss <= 0 {
		return 0
	}
	if goos == "darwin" {
		return maxrss / 1024
	}
	return maxrss
}
