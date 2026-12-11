package tracekit

import "context"

type spanContextKey struct{}

// StartSpanContext creates a child of the span stored in ctx (if any), emits
// span.start and returns a context carrying the new span. This is the
// cross-package propagation mechanism: pass the returned context to callees,
// which call StartSpanContext again or read it with SpanFromContext.
func (t *Tracer) StartSpanContext(ctx context.Context, name string) (context.Context, Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	parent, _ := SpanFromContext(ctx)
	if t == nil {
		return ctx, Span{}
	}
	s := t.StartSpan(parent, name)
	return context.WithValue(ctx, spanContextKey{}, s), s
}

// SpanFromContext returns the span carried by ctx, if any.
func SpanFromContext(ctx context.Context) (Span, bool) {
	if ctx == nil {
		return Span{}, false
	}
	s, ok := ctx.Value(spanContextKey{}).(Span)
	return s, ok && !s.IsZero()
}

// EndSpanContext emits span.end for the span stored in ctx.
func (t *Tracer) EndSpanContext(ctx context.Context) {
	if s, ok := SpanFromContext(ctx); ok {
		t.End(s)
	}
}

// StartSpanContext is the package-level form using the default tracer.
func StartSpanContext(ctx context.Context, name string) (context.Context, Span) {
	return defaultTracer.Load().StartSpanContext(ctx, name)
}

// EndSpanContext emits span.end using the default tracer.
func EndSpanContext(ctx context.Context) {
	defaultTracer.Load().EndSpanContext(ctx)
}
