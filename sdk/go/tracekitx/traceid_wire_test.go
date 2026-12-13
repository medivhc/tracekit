package tracekitx

import (
	"context"
	"strings"
	"testing"

	"medivhc/tracekit/internal/tkwire"
)

// TestTraceIDUsesWireFormat pins the context helper to the shared 0x-prefixed
// id rendering. TraceID used to format the id itself, so a change to the wire
// format could silently split these two spellings.
func TestTraceIDUsesWireFormat(t *testing.T) {
	rt, err := Init(Config{Service: "traceid", Capacity: 8})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	ctx, span := rt.Start(context.Background(), "traceid.op")
	defer rt.EndContext(ctx)
	if span.TraceID == 0 {
		t.Fatal("Start returned a zero trace id")
	}
	if got, want := TraceID(ctx), tkwire.FormatID(span.TraceID); got != want {
		t.Fatalf("TraceID = %q, want %q", got, want)
	}
	if !strings.HasPrefix(TraceID(ctx), "0x") {
		t.Fatalf("TraceID = %q, want 0x prefix", TraceID(ctx))
	}
	if got := TraceID(context.Background()); got != "" {
		t.Fatalf("TraceID(background) = %q, want empty", got)
	}
	if got := TraceID(nil); got != "" {
		t.Fatalf("TraceID(nil) = %q, want empty", got)
	}
}
