// Package tracekitx is the embed SDK for Go services that use tracekit.
//
// It wraps tracekit.Init with the conventions shared by the fleet projects
// (fwdstack, certwarden, ...): environment-driven configuration, a process
// root span, nil-safe emit/span helpers, context propagation and an HTTP
// middleware. A nil *Runtime is a no-op, so services can wire tracing before
// it is configured or after it is disabled.
//
// Minimal use:
//
//	rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer rt.Close()
//
//	rt.Emit(tracekitx.LevelInfo, "queue.enqueue", tracekitx.Str("queue", "inbound"))
//
// The environment variables are documented on InitFromEnv. With a Dir set,
// events are persisted as rotating NDJSON segments readable by the tracekit
// CLI and by the Python SDK in sdk/python.
//
// # API stability (v0.3)
//
// The exported surface is stable for the v0.3.x series: New, Init, InitFromEnv,
// Config, Runtime and its methods, the Level/Field/Span/Stats/Event aliases,
// ErrClosed, ErrInvalidConfig, Version and the field constructors. Changes in
// v0.3.x are additive and keep the NDJSON schema at v:1. A nil *Runtime and a
// disabled runtime are no-ops; Start always returns a non-nil context; Close is
// idempotent and rejects later emits with Stats.Rejected. Configuration
// failures wrap ErrInvalidConfig; query failures wrap "tracekitx: query".
//
// The v0.4 line adds typed aggregation (Aggregate, AggregateGroups, AggResult)
// and the event field-budget validator (FieldBudget, EventCatalog,
// DefaultFieldBudget, LoadEventCatalog) without changing the v0.3 surface.
//
// # Errors
//
// Configuration failures from New, Init and InitFromEnv wrap ErrInvalidConfig,
// name the field or environment variable, and state the accepted range, so one
// errors.Is check covers every bad setting:
//
//	rt, err := tracekitx.InitFromEnv("MYAPP", "myapp")
//	switch {
//	case errors.Is(err, tracekitx.ErrInvalidConfig):
//	    return fmt.Errorf("fix MYAPP_TRACE_*: %w", err)
//	case err != nil:
//	    return err
//	}
//	defer rt.Close()
//
// Read-side failures keep a stable prefix ("tracekitx: query:" or
// "tracekitx: aggregate:") and wrap the underlying filesystem or scan error,
// so errors.Is(err, fs.ErrNotExist) still works. A QueryFilter.Dir that points
// at a single .ndjson file is rejected with a hint to use QueryFilter.Files.
// Flush after Close returns tracekit.ErrClosed. Examples for the main entry
// points live in example_test.go and run under "go test".
//
// See docs/sdk-api-v0.4.md for the full contract.
package tracekitx

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tktext"
	"medivhc/tracekit/internal/tkwire"
)

// Span, Level, Field, Stats and Event alias tracekit's value types so callers
// can use the SDK without importing tracekit directly.
type (
	Span  = tracekit.Span
	Level = tracekit.Level
	Field = tracekit.Field
	Stats = tracekit.Stats
	Event = tracekit.Event

	// QueryFilter and KVFilter alias the read-side filter types so SDK users
	// can query persisted segments without importing tracekit directly.
	QueryFilter = tracekit.QueryFilter
	KVFilter    = tracekit.KVFilter

	// Backend/Sink alias the pluggable storage API so services can replace the
	// default NDJSON segments without importing tracekit directly.
	Backend       = tracekit.Backend
	Sink          = tracekit.Sink
	BackendConfig = tracekit.BackendConfig
	SinkStats     = tracekit.SinkStats
	SinkStatser   = tracekit.SinkStatser
	NDJSONBackend = tracekit.NDJSONBackend
)

// Levels mirror tracekit so callers can choose a severity without importing
// the core package. Their wire names are trace, debug, info, warn, error and
// fatal.
const (
	LevelTrace = tracekit.LevelTrace
	LevelDebug = tracekit.LevelDebug
	LevelInfo  = tracekit.LevelInfo
	LevelWarn  = tracekit.LevelWarn
	LevelError = tracekit.LevelError
	LevelFatal = tracekit.LevelFatal
)

// Field constructors mirror tracekit's allocation-free builders; they avoid
// an import of the core package in service code.

// Str builds a string field.
func Str(key, value string) Field { return tracekit.Str(key, value) }

// Int builds a signed integer field.
func Int(key string, value int64) Field { return tracekit.Int(key, value) }

// Uint builds an unsigned integer field.
func Uint(key string, value uint64) Field { return tracekit.Uint(key, value) }

// Bool builds a boolean field.
func Bool(key string, value bool) Field { return tracekit.Bool(key, value) }

// Float builds a floating point field.
func Float(key string, value float64) Field {
	return tracekit.Float(key, value)
}

// Dur builds a duration field, encoded as integer nanoseconds.
func Dur(key string, value time.Duration) Field { return tracekit.Dur(key, value) }

// DefaultDir is the segment directory used when tracing is enabled without an
// explicit Dir. It mirrors the ./out convention used by the fleet projects.
const DefaultDir = "./out"

// Config controls the process tracer. The zero value is memory-only.
type Config struct {
	// Dir is the NDJSON segment directory. Empty or "-" keeps events in
	// memory only unless Backend is set.
	Dir string
	// Backend replaces the default NDJSON storage backend. Nil keeps the
	// default behavior selected by Dir.
	Backend Backend
	// Capacity is the ring capacity in events. Zero uses tracekit's default.
	Capacity int
	// SegmentBytes is the approximate segment rotation threshold.
	SegmentBytes int64
	// FlushInterval is the background drain period.
	FlushInterval time.Duration
	// MinLevel filters events below this level.
	MinLevel Level
	// Service names the process root span. Default "service".
	Service string
}

// Runtime owns the initialized tracer and the process root span. It is safe
// for concurrent use; a nil *Runtime is a no-op. Runtime contains a mutex and
// atomics and must not be copied after first use.
type Runtime struct {
	tracer  *tracekit.Tracer
	root    Span
	dir     string
	service string

	disabled  bool
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// validateConfig rejects negative sizes before touching the filesystem or the
// core tracer. All failures wrap ErrInvalidConfig so callers have one stable
// check for bad configuration.
func validateConfig(cfg Config) error {
	if cfg.Capacity < 0 {
		return fmt.Errorf("%w: capacity must be >= 0, got %d", ErrInvalidConfig, cfg.Capacity)
	}
	if cfg.SegmentBytes < 0 {
		return fmt.Errorf("%w: segment bytes must be >= 0, got %d", ErrInvalidConfig, cfg.SegmentBytes)
	}
	if cfg.FlushInterval < 0 {
		return fmt.Errorf("%w: flush interval must be >= 0, got %s", ErrInvalidConfig, cfg.FlushInterval)
	}
	return nil
}

// Init creates a tracer, installs it as tracekit's process default and creates
// a root span named after Config.Service. The caller must Close the runtime to
// flush pending events.
func Init(cfg Config) (*Runtime, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	service := strings.TrimSpace(cfg.Service)
	if service == "" {
		service = "service"
	}
	dir := strings.TrimSpace(cfg.Dir)
	if dir == "-" {
		dir = ""
	}
	tr, err := tracekit.Init(tracekit.Config{
		Capacity:      cfg.Capacity,
		Dir:           dir,
		Backend:       cfg.Backend,
		SegmentBytes:  cfg.SegmentBytes,
		FlushInterval: cfg.FlushInterval,
		MinLevel:      cfg.MinLevel,
	})
	if err != nil {
		return nil, fmt.Errorf("tracekitx: init: %w", err)
	}
	persist := tr.Stats().Persist
	rt := &Runtime{
		tracer:  tr,
		root:    tr.StartSpan(tracekit.Span{}, service),
		dir:     dir,
		service: service,
	}
	rt.EmitRoot(LevelInfo, "trace.start",
		Str("service", service),
		Str("dir", dir),
		Bool("persist", persist),
		Str("sdk", "go"),
		Str("version", Version),
	)
	return rt, nil
}

// InitFromEnv initializes the tracer from environment variables. prefix
// selects the variable namespace; an empty prefix means TRACEKIT. For example
// prefix "CERTWARDEN" reads:
//
//	CERTWARDEN_TRACE=off                disable tracing (also 0/false/no)
//	CERTWARDEN_TRACE_DIR=./out          NDJSON segment directory
//	CERTWARDEN_TRACE_PATH=./out/x.ndjson  file path; its parent is used
//	CERTWARDEN_TRACE_LEVEL=info         trace|debug|info|warn|error|fatal
//	CERTWARDEN_TRACE_CAPACITY=65536     ring capacity in events
//	CERTWARDEN_TRACE_SEGMENT_BYTES=8388608
//	CERTWARDEN_TRACE_FLUSH=100ms        drain interval
//	CERTWARDEN_TRACE_SERVICE=certwarden root span name
//
// If neither DIR nor PATH is set the default is ./out, matching the fleet
// projects. Set DIR=- for memory-only operation.
func InitFromEnv(prefix, service string) (*Runtime, error) {
	prefix = normalizePrefix(prefix)
	get := func(suffix string) string {
		return strings.TrimSpace(os.Getenv(prefix + suffix))
	}
	if traceDisabled(get("_TRACE")) {
		return &Runtime{disabled: true}, nil
	}
	cfg := Config{Service: service, MinLevel: LevelInfo}
	if cfg.Service == "" {
		cfg.Service = get("_TRACE_SERVICE")
	}
	if dir := get("_TRACE_DIR"); dir != "" {
		cfg.Dir = dir
	} else if path := get("_TRACE_PATH"); path != "" {
		cfg.Dir = resolveDir(path)
	} else {
		cfg.Dir = DefaultDir
	}
	if raw := get("_TRACE_LEVEL"); raw != "" {
		level, ok := tracekit.ParseLevel(strings.ToLower(raw))
		if !ok {
			return nil, fmt.Errorf("%w: %s_TRACE_LEVEL=%s (want trace|debug|info|warn|error|fatal)",
				ErrInvalidConfig, prefix, errValue(raw))
		}
		cfg.MinLevel = level
	}
	if raw := get("_TRACE_CAPACITY"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%w: %s_TRACE_CAPACITY=%s (want a non-negative integer)",
				ErrInvalidConfig, prefix, errValue(raw))
		}
		cfg.Capacity = n
	}
	if raw := get("_TRACE_SEGMENT_BYTES"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%w: %s_TRACE_SEGMENT_BYTES=%s (want a non-negative integer)",
				ErrInvalidConfig, prefix, errValue(raw))
		}
		cfg.SegmentBytes = n
	}
	if raw := get("_TRACE_FLUSH"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("%w: %s_TRACE_FLUSH=%s (want a positive duration such as 100ms)",
				ErrInvalidConfig, prefix, errValue(raw))
		}
		cfg.FlushInterval = d
	}
	return Init(cfg)
}

func normalizePrefix(prefix string) string {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	prefix = strings.TrimSuffix(prefix, "_")
	if prefix == "" {
		return "TRACEKIT"
	}
	return prefix
}

func traceDisabled(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "off", "0", "false", "no", "disabled":
		return true
	}
	return false
}

// resolveDir maps a configured NDJSON path to tracekit's segment directory.
func resolveDir(path string) string {
	if path == "-" {
		return ""
	}
	if filepath.Ext(path) == "" {
		return path
	}
	return filepath.Dir(path)
}

// ready reports whether the runtime was initialized and not disabled. It stays
// true after Close so observability calls (Stats/Snapshot/Query/LastError)
// remain usable.
func (r *Runtime) ready() bool {
	return r != nil && r.tracer != nil && !r.disabled
}

// Enabled reports whether the runtime can still accept new spans/events. It
// becomes false after Close; a nil or disabled runtime is also not enabled.
func (r *Runtime) Enabled() bool {
	return r.ready() && !r.closed.Load()
}

// Closed reports whether Close has started.
func (r *Runtime) Closed() bool {
	return r != nil && r.closed.Load()
}

// Root returns the process root span.
func (r *Runtime) Root() Span {
	if r == nil {
		return Span{}
	}
	return r.root
}

// Dir returns the configured segment directory ("" means memory-only).
func (r *Runtime) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// Service returns the root span name.
func (r *Runtime) Service() string {
	if r == nil {
		return ""
	}
	return r.service
}

// Child starts a child span. A zero parent uses the process root span, so
// every emitted event carries a non-zero trace id.
func (r *Runtime) Child(parent Span, name string) Span {
	if !r.Enabled() {
		return Span{}
	}
	if parent.IsZero() {
		parent = r.root
	}
	return r.tracer.StartSpan(parent, name)
}

// Start starts a context-carried child span for cross-package propagation.
// It always returns a non-nil context, including for nil ctx and disabled
// runtimes, so callers can safely defer EndContext.
func (r *Runtime) Start(ctx context.Context, name string) (context.Context, Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !r.Enabled() {
		return ctx, Span{}
	}
	return r.tracer.StartSpanContext(ctx, name)
}

// End finishes a span and emits span.end.
func (r *Runtime) End(span Span) {
	if !r.Enabled() || span.IsZero() {
		return
	}
	r.tracer.End(span)
}

// EndContext finishes the span carried by ctx.
func (r *Runtime) EndContext(ctx context.Context) {
	if !r.Enabled() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.tracer.EndSpanContext(ctx)
}

// Emit records an event under span. A zero span falls back to the root span.
// After Close the event is rejected by the tracer and counted in Stats.Rejected.
func (r *Runtime) Emit(span Span, level Level, event string, kv ...Field) {
	if !r.ready() {
		return
	}
	if span.IsZero() {
		span = r.root
	}
	r.tracer.EmitSpan(span, level, event, kv...)
}

// EmitRoot records an event under the process root span.
func (r *Runtime) EmitRoot(level Level, event string, kv ...Field) {
	r.Emit(r.Root(), level, event, kv...)
}

// EmitSpan records an event under an explicit span. A zero span falls back to
// the root span.
func (r *Runtime) EmitSpan(span Span, level Level, event string, kv ...Field) {
	r.Emit(span, level, event, kv...)
}

// EmitContext records an event attached to the span carried by ctx. When ctx
// has no span the event is recorded on the root span instead.
func (r *Runtime) EmitContext(ctx context.Context, level Level, event string, kv ...Field) {
	if !r.ready() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if span, ok := tracekit.SpanFromContext(ctx); ok {
		r.Emit(span, level, event, kv...)
		return
	}
	r.EmitRoot(level, event, kv...)
}

// Clip budgets for the diagnostic fields the SDK writes itself. They are the
// single source of truth for EmitError and Middleware, and DefaultFieldBudget
// publishes the same values to catalog validators.
const (
	clipErrorBytes  = 160
	clipPathBytes   = 120
	clipRemoteBytes = 80
	clipPanicBytes  = 160
)

// EmitError records an error-level event and adds a clipped "error" field.
// When the message was clipped, it also appends "trunc_error"=true so callers
// can distinguish a short diagnostic from a truncated one. A nil error still
// emits the event, without an "error" field. It never appends into the caller's
// kv slice: a small stack buffer is used for the common case (fewer than eight
// caller fields), and a fresh slice otherwise.
func (r *Runtime) EmitError(ctx context.Context, event string, err error, kv ...Field) {
	if err == nil {
		r.EmitContext(ctx, LevelError, event, kv...)
		return
	}
	message := err.Error()
	extra := [2]Field{Str("error", Clip(message, clipErrorBytes))}
	n := 1
	if len(message) > clipErrorBytes && !hasField(kv, "trunc_error") {
		extra[1] = Bool("trunc_error", true)
		n = 2
	}
	if len(kv)+n <= 8 {
		var buf [8]Field
		copied := copy(buf[:], kv)
		copied += copy(buf[copied:], extra[:n])
		r.EmitContext(ctx, LevelError, event, buf[:copied]...)
		return
	}
	merged := make([]Field, 0, len(kv)+n)
	merged = append(merged, kv...)
	merged = append(merged, extra[:n]...)
	r.EmitContext(ctx, LevelError, event, merged...)
}

func hasField(fields []Field, key string) bool {
	for i := range fields {
		if fields[i].Key == key {
			return true
		}
	}
	return false
}

// TraceID returns the current context span's trace id as a 0x-prefixed hex
// string, or "" when the context has no span.
func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	span, ok := tracekit.SpanFromContext(ctx)
	if !ok || span.TraceID == 0 {
		return ""
	}
	return tkwire.FormatID(span.TraceID)
}

// Middleware traces HTTP requests with http.request.start/end/panic events,
// returns the trace id in X-Trace-ID and is a passthrough when tracing is not
// enabled.
func (r *Runtime) Middleware(next http.Handler) http.Handler {
	if next == nil {
		next = http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !r.Enabled() {
			next.ServeHTTP(w, req)
			return
		}
		ctx, _ := r.Start(req.Context(), "http.request")
		defer r.EndContext(ctx)
		if id := TraceID(ctx); id != "" {
			w.Header().Set("X-Trace-ID", id)
		}
		rec := &responseRecorder{ResponseWriter: w}
		start := time.Now()
		method := req.Method
		path := Clip(req.URL.Path, clipPathBytes)
		r.EmitContext(ctx, LevelInfo, "http.request.start",
			Str("method", method),
			Str("path", path),
			Str("remote", Clip(req.RemoteAddr, clipRemoteBytes)),
		)
		defer func() {
			if recovered := recover(); recovered != nil {
				r.EmitContext(ctx, LevelError, "http.request.panic",
					Str("method", method),
					Str("path", path),
					Str("panic", Clip(fmt.Sprint(recovered), clipPanicBytes)),
				)
				panic(recovered)
			}
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			level := LevelInfo
			switch {
			case status >= http.StatusInternalServerError:
				level = LevelError
			case status >= http.StatusBadRequest:
				level = LevelWarn
			}
			r.EmitContext(ctx, level, "http.request.end",
				Str("method", method),
				Str("path", path),
				Int("status", int64(status)),
				Int("bytes", rec.bytes),
				Dur("dur", time.Since(start)),
			)
		}()
		next.ServeHTTP(rec, req)
	})
}

// Middleware is the package-level form using tracekit's default tracer. It is
// useful when the service initialized tracing through tracekit.Init directly.
func Middleware(next http.Handler) http.Handler {
	rt := &Runtime{tracer: tracekit.Default()}
	return rt.Middleware(next)
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	wrote  bool
}

func (r *responseRecorder) WriteHeader(code int) {
	if r.wrote {
		return
	}
	r.status = code
	r.wrote = true
	r.ResponseWriter.WriteHeader(code)
}

func (r *responseRecorder) Write(body []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(body)
	r.bytes += int64(n)
	return n, err
}

// Flush preserves streaming handlers.
func (r *responseRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Flush drains the ring into NDJSON. It is a no-op without persistence and
// returns tracekit.ErrClosed after Close.
func (r *Runtime) Flush() error {
	if !r.ready() {
		return nil
	}
	if r.closed.Load() {
		return tracekit.ErrClosed
	}
	return r.tracer.Flush()
}

// Snapshot returns the events currently resident in the ring. It remains
// available after Close.
func (r *Runtime) Snapshot() []Event {
	if !r.ready() {
		return nil
	}
	return r.tracer.Snapshot()
}

// Query reads persisted segments, defaulting to the runtime's directory when
// the filter names no files or directory. It remains available after Close.
func (r *Runtime) Query(f tracekit.QueryFilter) ([]Event, error) {
	if !r.ready() {
		return nil, nil
	}
	// QueryFilter.Dir means a segment directory. Passing a single *.ndjson
	// file used to glob "<file>/*.ndjson" and return zero events with no
	// explanation; resolveFilter points the caller at Files instead.
	var err error
	if f, err = r.resolveFilter(f, "query"); err != nil {
		return nil, err
	}
	events, err := r.tracer.Query(f)
	if err != nil {
		return nil, fmt.Errorf("tracekitx: query: %w", err)
	}
	return events, nil
}

// Stats returns tracekit counters, including Dropped/Rejected/Closed. It
// remains available after Close.
func (r *Runtime) Stats() Stats {
	if !r.ready() {
		return Stats{}
	}
	return r.tracer.Stats()
}

// LastError returns the most recent sink write/flush error, if any.
func (r *Runtime) LastError() error {
	if !r.ready() {
		return nil
	}
	return r.tracer.LastError()
}

// Dropped returns the number of events evicted before they could be retained.
func (r *Runtime) Dropped() uint64 {
	if !r.ready() {
		return 0
	}
	return r.tracer.Stats().Dropped
}

// Rejected returns the number of Emit calls rejected after Close.
func (r *Runtime) Rejected() uint64 {
	if !r.ready() {
		return 0
	}
	return r.tracer.Stats().Rejected
}

// Close flushes pending events and closes the segment writer. It is idempotent
// and safe to call concurrently with Emit: the core tracer rejects and counts
// any event that arrives after the close watermark.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		if !r.ready() {
			// A disabled runtime has no tracer to close, but Close still marks
			// it closed so Closed()/Enabled() stay consistent for callers.
			r.closed.Store(true)
			return
		}
		r.EmitRoot(LevelInfo, "trace.stop", Str("service", r.service))
		r.closed.Store(true)
		r.closeErr = r.tracer.Close()
	})
	return r.closeErr
}

// Clip shortens s to at most n bytes without splitting a UTF-8 rune when the
// cut lands inside one. The result is not marked; callers use it for
// diagnostic fields such as paths and error text.
func Clip(s string, n int) string {
	return tktext.Clip(s, n)
}
