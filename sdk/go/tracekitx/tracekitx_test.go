package tracekitx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medivhc/tracekit"
)

func queryDir(t *testing.T, dir string) []tracekit.Event {
	t.Helper()
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	return evs
}

func findEvent(evs []tracekit.Event, name string) *tracekit.Event {
	for i := range evs {
		if evs[i].Name == name {
			return &evs[i]
		}
	}
	return nil
}

func TestRuntimeEmitSpanAndQuery(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Service: "svc", Capacity: 1024})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	if !rt.Enabled() {
		t.Fatal("runtime should be enabled")
	}
	if rt.Dir() != dir || rt.Service() != "svc" {
		t.Fatalf("dir/service = %q/%q", rt.Dir(), rt.Service())
	}
	if rt.Root().TraceID == 0 {
		t.Fatal("root span has zero trace id")
	}

	ctx, span := rt.Start(context.Background(), "queue.enqueue")
	rt.EmitContext(ctx, LevelInfo, "queue.enqueue",
		Str("queue", "inbound"), Int("len", 42), Dur("wait", 1500*time.Microsecond))
	rt.EmitError(ctx, "queue.enqueue.error", errors.New("ring full"),
		Str("queue", "inbound"))
	rt.EmitSpan(span, LevelDebug, "queue.enqueue.debug")
	rt.EndContext(ctx)

	if id := TraceID(ctx); id == "" || !strings.HasPrefix(id, "0x") {
		t.Fatalf("TraceID = %q", id)
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	evs := queryDir(t, dir)
	if len(evs) == 0 {
		t.Fatal("no events persisted")
	}
	start := findEvent(evs, "trace.start")
	if start == nil {
		t.Fatal("trace.start missing")
	}
	if got := start.KV["sdk"]; got != "go" {
		t.Fatalf("trace.start sdk = %v, want go", got)
	}
	if got := start.KV["version"]; got != Version {
		t.Fatalf("trace.start version = %v, want %s", got, Version)
	}
	enqueue := findEvent(evs, "queue.enqueue")
	if enqueue == nil {
		t.Fatal("queue.enqueue missing")
	}
	if enqueue.TraceID == 0 || enqueue.SpanID == 0 {
		t.Fatalf("event has no span: trace=%d span=%d", enqueue.TraceID, enqueue.SpanID)
	}
	if enqueue.TraceID != span.TraceID {
		t.Fatalf("event trace %d != span trace %d", enqueue.TraceID, span.TraceID)
	}
	rt.EmitRoot(LevelInfo, "root.event")
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	evs = queryDir(t, dir)
	if root := findEvent(evs, "root.event"); root == nil || root.TraceID != start.TraceID {
		t.Fatalf("root event = %+v, want trace %d", root, start.TraceID)
	}
	matched, err := rt.Query(tracekit.QueryFilter{Event: "queue.enqueue*"})
	if err != nil {
		t.Fatalf("runtime Query: %v", err)
	}
	if len(matched) < 2 {
		t.Fatalf("runtime Query events = %v, want at least enqueue + error", names(matched))
	}
	if got := enqueue.KV["queue"]; got != "inbound" {
		t.Fatalf("queue kv = %v", got)
	}
	errev := findEvent(evs, "queue.enqueue.error")
	if errev == nil || errev.Level != LevelError {
		t.Fatalf("error event = %+v", errev)
	}
	msg, _ := errev.KV["error"].(string)
	if !strings.Contains(msg, "ring full") {
		t.Fatalf("error field = %v", errev.KV["error"])
	}
}

func TestInitFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TESTAPP_TRACE", "")
	t.Setenv("TESTAPP_TRACE_DIR", dir)
	t.Setenv("TESTAPP_TRACE_LEVEL", "warn")
	t.Setenv("TESTAPP_TRACE_CAPACITY", "128")
	t.Setenv("TESTAPP_TRACE_SERVICE", "testapp")

	rt, err := InitFromEnv("testapp", "")
	if err != nil {
		t.Fatalf("InitFromEnv: %v", err)
	}
	defer rt.Close()
	if rt.Service() != "testapp" || rt.Dir() != dir {
		t.Fatalf("service/dir = %q/%q", rt.Service(), rt.Dir())
	}
	rt.EmitRoot(LevelInfo, "filtered.info")
	rt.EmitRoot(LevelWarn, "kept.warn")
	snap := rt.Snapshot()
	var names []string
	for _, ev := range snap {
		names = append(names, ev.Name)
	}
	if contains(names, "filtered.info") {
		t.Fatalf("info event survived MinLevel=warn: %v", names)
	}
	if !contains(names, "kept.warn") {
		t.Fatalf("warn event missing: %v", names)
	}

	t.Setenv("TESTAPP_TRACE", "off")
	off, err := InitFromEnv("TESTAPP", "testapp")
	if err != nil {
		t.Fatalf("disabled InitFromEnv: %v", err)
	}
	if off.Enabled() {
		t.Fatal("off runtime should be disabled")
	}
	off.EmitRoot(LevelError, "noop")
	if err := off.Flush(); err != nil {
		t.Fatalf("disabled Flush: %v", err)
	}
	if err := off.Close(); err != nil {
		t.Fatalf("disabled Close: %v", err)
	}
}

func TestInitFromEnvInvalid(t *testing.T) {
	t.Setenv("BADAPP_TRACE_DIR", t.TempDir())
	t.Setenv("BADAPP_TRACE_LEVEL", "loud")
	if _, err := InitFromEnv("BADAPP", "badapp"); err == nil {
		t.Fatal("invalid level should fail")
	}
}

func TestMiddleware(t *testing.T) {
	dir := t.TempDir()
	rt, err := Init(Config{Dir: dir, Service: "httpd", Capacity: 512})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	h := rt.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("down"))
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/status")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Trace-ID") == "" {
		t.Fatal("missing X-Trace-ID")
	}
	if err := rt.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	evs := queryDir(t, dir)
	start := findEvent(evs, "http.request.start")
	end := findEvent(evs, "http.request.end")
	if start == nil || end == nil {
		t.Fatalf("http events missing: %v", names(evs))
	}
	if end.Level != LevelError {
		t.Fatalf("end level = %v, want error", end.Level)
	}
	if got, ok := end.KV["status"].(json.Number); !ok || got.String() != "503" {
		t.Fatalf("status kv = %v", end.KV["status"])
	}
	if start.TraceID != end.TraceID {
		t.Fatalf("start/end trace mismatch: %d/%d", start.TraceID, end.TraceID)
	}
}

func TestNilAndDisabledRuntime(t *testing.T) {
	var nilRT *Runtime
	nilRT.EmitRoot(LevelInfo, "noop")
	if nilRT.Enabled() {
		t.Fatal("nil runtime enabled")
	}
	nilRT.EmitRoot(LevelInfo, "noop")
	nilRT.End(Span{})
	nilRT.EndContext(context.Background())
	if err := nilRT.Close(); err != nil {
		t.Fatalf("nil Close: %v", err)
	}
	rt := &Runtime{disabled: true}
	h := rt.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("passthrough status = %d", rec.Code)
	}
}

func TestClip(t *testing.T) {
	if got := Clip("hello", 10); got != "hello" {
		t.Fatalf("Clip short = %q", got)
	}
	if got := Clip("hello", 3); got != "hel" {
		t.Fatalf("Clip = %q", got)
	}
	if got := Clip("héllo", 2); got != "h" {
		t.Fatalf("Clip rune boundary = %q", got)
	}
	if got := Clip("hello", 0); got != "" {
		t.Fatalf("Clip zero = %q", got)
	}
	if got := Clip("hello", -1); got != "" {
		t.Fatalf("Clip negative = %q", got)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func names(evs []tracekit.Event) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.Name)
	}
	return out
}
