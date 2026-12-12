// Package platform contains the small OS-specific shims shared by the CLI,
// the runnable examples and the benchmark tools.
//
// tracekit itself is platform-neutral: the core library only uses the Go
// standard library and filepath. The helpers here exist for behaviour that
// genuinely differs between Unix (including Android) and Windows, most
// notably signal registration.
package platform
