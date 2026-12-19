//go:build !windows

package platform

import (
	"os"
	"syscall"
)

// Signals returns the termination signals a long-running command should turn
// into context cancellation.
//
// SIGTERM is what containers, systemd, launchd and Termux use to ask a process
// to stop; os.Interrupt covers Ctrl+C/SIGINT. macOS and Android inherit the
// Unix definitions, so the same list works there without a separate build.
func Signals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
