package tracekitx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

// Compile-time pins for the stable v0.2 surface. Changing any of these
// signatures is a breaking change and must go through a minor version bump.
var (
	_ func(string, string) (*Runtime, error) = New
	_ func(Config) (*Runtime, error)         = Init
	_ func(string, string) (*Runtime, error) = InitFromEnv

	_ func(string, string) Field        = Str
	_ func(string, int64) Field         = Int
	_ func(string, uint64) Field        = Uint
	_ func(string, bool) Field          = Bool
	_ func(string, float64) Field       = Float
	_ func(string, time.Duration) Field = Dur
	_ func(context.Context) string      = TraceID
	_ func(string, int) string          = Clip

	_ func(*Runtime) bool                                                                    = (*Runtime).Enabled
	_ func(*Runtime) bool                                                                    = (*Runtime).Closed
	_ func(*Runtime) Span                                                                    = (*Runtime).Root
	_ func(*Runtime) string                                                                  = (*Runtime).Dir
	_ func(*Runtime) string                                                                  = (*Runtime).Service
	_ func(*Runtime, Span, string) Span                                                      = (*Runtime).Child
	_ func(*Runtime, context.Context, string) (context.Context, Span)                        = (*Runtime).Start
	_ func(*Runtime, Span)                                                                   = (*Runtime).End
	_ func(*Runtime, context.Context)                                                        = (*Runtime).EndContext
	_ func(*Runtime, Span, Level, string, ...Field)                                          = (*Runtime).Emit
	_ func(*Runtime, Level, string, ...Field)                                                = (*Runtime).EmitRoot
	_ func(*Runtime, Span, Level, string, ...Field)                                          = (*Runtime).EmitSpan
	_ func(*Runtime, context.Context, Level, string, ...Field)                               = (*Runtime).EmitContext
	_ func(*Runtime, context.Context, string, error, ...Field)                               = (*Runtime).EmitError
	_ func(*Runtime) error                                                                   = (*Runtime).Flush
	_ func(*Runtime) []Event                                                                 = (*Runtime).Snapshot
	_ func(*Runtime, tracekit.QueryFilter) ([]Event, error)                                  = (*Runtime).Query
	_ func(*Runtime, tracekit.QueryFilter) ([]Event, tracekit.ScanStats, error)              = (*Runtime).QueryWithStats
	_ func(*Runtime, tracekit.QueryFilter, func(Event) error) (tracekit.ScanStats, error)    = (*Runtime).ScanWithStats
	_ func(*Runtime, tracekit.QueryFilter, string, string) (AggResult, error)                = (*Runtime).Aggregate
	_ func(*Runtime, tracekit.QueryFilter, string, string, string, int) ([]AggResult, error) = (*Runtime).AggregateGroups
	_ func(*Runtime) Stats                                                                   = (*Runtime).Stats
	_ func(*Runtime) error                                                                   = (*Runtime).LastError
	_ func(*Runtime) uint64                                                                  = (*Runtime).Dropped
	_ func(*Runtime) uint64                                                                  = (*Runtime).Rejected
	_ func(*Runtime) error                                                                   = (*Runtime).Close

	// ScanStats is the alias returned by QueryWithStats/ScanWithStats.
	_ = func(s tracekit.ScanStats) ScanStats { return s }
)

func TestVersionMatchesModule(t *testing.T) {
	if Version != tracekit.Version {
		t.Fatalf("tracekitx.Version = %q, want module version %q", Version, tracekit.Version)
	}
}

func TestInitRejectsNegativeConfig(t *testing.T) {
	cases := map[string]Config{
		"capacity":       {Capacity: -1},
		"segment bytes":  {SegmentBytes: -1},
		"flush interval": {FlushInterval: -time.Millisecond},
	}
	for name, cfg := range cases {
		_, err := Init(cfg)
		if err == nil {
			t.Fatalf("%s: Init = nil error", name)
		}
		if !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("%s: error = %v, want ErrInvalidConfig", name, err)
		}
		if !strings.Contains(err.Error(), "tracekitx: invalid config") {
			t.Fatalf("%s: error = %v, want tracekitx: invalid config prefix", name, err)
		}
	}
}

func TestContextContractWithNilContext(t *testing.T) {
	rt, err := Init(Config{Capacity: 64, Service: "ctx"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	ctx, span := rt.Start(nil, "nil.start")
	if ctx == nil {
		t.Fatal("Start(nil) returned nil context")
	}
	if span.IsZero() {
		t.Fatal("Start(nil) returned zero span")
	}
	rt.EmitContext(nil, LevelInfo, "nil.context")
	rt.EndContext(nil)
	rt.End(Span{})
	rt.EmitError(nil, "nil.error", nil, Str("kind", "expected"))
	if got := TraceID(nil); got != "" {
		t.Fatalf("TraceID(nil) = %q, want empty", got)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// A closed runtime still returns a usable context and a zero span.
	ctx, span = rt.Start(nil, "after.close")
	if ctx == nil || !span.IsZero() {
		t.Fatalf("Start after Close = ctx %v span %+v, want non-nil ctx and zero span", ctx, span)
	}

	var found bool
	for _, ev := range rt.Snapshot() {
		if ev.Name != "nil.error" {
			continue
		}
		found = true
		if ev.Level != LevelError {
			t.Fatalf("nil.error level = %v, want error", ev.Level)
		}
		if _, ok := ev.KV["error"]; ok {
			t.Fatalf("nil.error should not add error kv: %v", ev.KV)
		}
	}
	if !found {
		t.Fatal("nil.error event missing")
	}
}

func TestDisabledContextContract(t *testing.T) {
	off := &Runtime{disabled: true}
	ctx, span := off.Start(nil, "noop")
	if ctx == nil || !span.IsZero() {
		t.Fatalf("disabled Start = ctx %v span %+v, want non-nil ctx and zero span", ctx, span)
	}
	off.EmitContext(nil, LevelInfo, "noop")
	off.EndContext(nil)
	off.End(Span{})
	if err := off.Close(); err != nil {
		t.Fatalf("disabled Close: %v", err)
	}
	if !off.Closed() || off.Enabled() {
		t.Fatalf("disabled after Close: closed=%v enabled=%v", off.Closed(), off.Enabled())
	}
}
