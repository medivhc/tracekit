//go:build windows

package platform

import "os"

// Signals returns the console signals supported by Windows.
//
// Go maps Ctrl+C and Ctrl+Break to os.Interrupt. Windows does not deliver
// Unix-style SIGTERM to console processes, so registering it would only hide
// that difference. Service managers should send a console interrupt or ask the
// process to shut down through its own control channel.
func Signals() []os.Signal {
	return []os.Signal{os.Interrupt}
}
