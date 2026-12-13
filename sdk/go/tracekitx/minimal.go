package tracekitx

import "medivhc/tracekit"

// ErrClosed is returned by Flush after the runtime has been closed.
var ErrClosed = tracekit.ErrClosed

// New is the smallest production entry point for the Go SDK:
//
//	rt, err := tracekitx.New("myapp", "./out")
//	if err != nil { return err }
//	defer rt.Close()
//	rt.Info("queue.enqueue", tracekitx.Int("len", 42))
//
// It configures a process root span and the default ring capacity. A non-empty
// dir enables NDJSON persistence; "" or "-" keeps events in memory only. Use
// Init/InitFromEnv when you need explicit tuning.
func New(service, dir string) (*Runtime, error) {
	return Init(Config{Service: service, Dir: dir})
}

// Trace emits a trace-level event on the process root span.
func (r *Runtime) Trace(event string, kv ...Field) { r.EmitRoot(LevelTrace, event, kv...) }

// Debug emits a debug-level event on the process root span.
func (r *Runtime) Debug(event string, kv ...Field) { r.EmitRoot(LevelDebug, event, kv...) }

// Info emits an info-level event on the process root span.
func (r *Runtime) Info(event string, kv ...Field) { r.EmitRoot(LevelInfo, event, kv...) }

// Warn emits a warn-level event on the process root span.
func (r *Runtime) Warn(event string, kv ...Field) { r.EmitRoot(LevelWarn, event, kv...) }

// Error emits an error-level event on the process root span.
func (r *Runtime) Error(event string, kv ...Field) { r.EmitRoot(LevelError, event, kv...) }

// Fatal emits a fatal-level event on the process root span. The SDK never exits
// the process; callers remain responsible for shutdown.
func (r *Runtime) Fatal(event string, kv ...Field) { r.EmitRoot(LevelFatal, event, kv...) }
