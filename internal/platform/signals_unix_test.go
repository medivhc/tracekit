//go:build !windows

package platform

import (
	"os"
	"syscall"
	"testing"
)

func TestSignalsIncludeSIGTERM(t *testing.T) {
	for _, sig := range Signals() {
		if sig == syscall.SIGTERM {
			return
		}
	}
	t.Fatalf("Signals = %v, want syscall.SIGTERM (%v)", Signals(), os.Interrupt)
}
