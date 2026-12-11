package tracekit

import (
	"path/filepath"
	"testing"
	"time"
)

func TestNDJSONPersistRotateAndQuery(t *testing.T) {
	dir := t.TempDir()
	tr := newTracer(t, Config{
		Dir:           dir,
		Capacity:      4096,
		SegmentBytes:  4096,
		FlushInterval: 5 * time.Millisecond,
	})

	root := tr.NewSpan(Span{})
	for i := 0; i < 500; i++ {
		lvl := LevelInfo
		if i%2 == 0 {
			lvl = LevelWarn
		}
		tr.EmitSpan(root, lvl, "persist.event", Int("i", int64(i)), Str("kind", "test"))
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st := tr.Stats()
	if st.Emitted != 500 || st.Dropped != 0 || st.Written != 500 {
		t.Fatalf("stats = %+v, want emitted=500 dropped=0 written=500", st)
	}
	if !st.Persist {
		t.Fatalf("Persist = false, want true")
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Fatalf("segments = %d, want >= 2 (rotation)", len(files))
	}

	all, err := Query(QueryFilter{Dir: dir})
	if err != nil {
		t.Fatalf("Query all: %v", err)
	}
	if len(all) != 500 {
		t.Fatalf("Query all = %d, want 500", len(all))
	}
	if got := all[0].KV["i"]; valueString(got) != "0" {
		t.Fatalf("first i = %v, want 0", got)
	}
	if got := all[len(all)-1].KV["i"]; valueString(got) != "499" {
		t.Fatalf("last i = %v, want 499", got)
	}
	if all[0].SpanID != root.ID || all[0].TraceID != root.TraceID {
		t.Fatalf("span/trace not preserved: %+v", all[0])
	}

	bySpan, err := Query(QueryFilter{Dir: dir, Span: &root.ID})
	if err != nil || len(bySpan) != 500 {
		t.Fatalf("Query by span = %d, %v; want 500", len(bySpan), err)
	}
	byEvent, err := Query(QueryFilter{Dir: dir, Event: "persist.*"})
	if err != nil || len(byEvent) != 500 {
		t.Fatalf("Query glob = %d, %v; want 500", len(byEvent), err)
	}
	byKV, err := Query(QueryFilter{Dir: dir, KV: []KVFilter{{Key: "i", Value: "250"}}})
	if err != nil || len(byKV) != 1 {
		t.Fatalf("Query kv = %d, %v; want 1", len(byKV), err)
	}
	warn := LevelWarn
	byLevel, err := Query(QueryFilter{Dir: dir, MinLevel: &warn})
	if err != nil || len(byLevel) != 250 {
		t.Fatalf("Query level = %d, %v; want 250", len(byLevel), err)
	}
	limited, err := Query(QueryFilter{Dir: dir, Limit: 10})
	if err != nil || len(limited) != 10 {
		t.Fatalf("Query limit = %d, %v; want 10", len(limited), err)
	}
	firstTime := time.Unix(0, all[0].TimeNS)
	lastTime := time.Unix(0, all[len(all)-1].TimeNS)
	inWindow, err := Query(QueryFilter{Dir: dir, Since: firstTime, Until: lastTime})
	if err != nil || len(inWindow) != 500 {
		t.Fatalf("Query window = %d, %v; want 500", len(inWindow), err)
	}
	after, err := Query(QueryFilter{Dir: dir, Since: lastTime.Add(time.Nanosecond)})
	if err != nil || len(after) != 0 {
		t.Fatalf("Query after = %d, %v; want 0", len(after), err)
	}

	explicit, err := Query(QueryFilter{Files: files})
	if err != nil || len(explicit) != 500 {
		t.Fatalf("Query files = %d, %v; want 500", len(explicit), err)
	}
	viaTracer, err := tr.Query(QueryFilter{})
	if err != nil || len(viaTracer) != 500 {
		t.Fatalf("tracer.Query = %d, %v; want 500", len(viaTracer), err)
	}
}

func TestNDJSONNoDropsWhenSinkKeepsUp(t *testing.T) {
	dir := t.TempDir()
	tr := newTracer(t, Config{
		Dir:           dir,
		Capacity:      8192,
		SegmentBytes:  1 << 20,
		FlushInterval: time.Millisecond,
	})
	for i := 0; i < 2000; i++ {
		tr.Emit(LevelInfo, "keepup.event", Int("i", int64(i)))
	}
	if err := tr.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	st := tr.Stats()
	if st.Dropped != 0 {
		t.Fatalf("Dropped = %d, want 0", st.Dropped)
	}
	if st.Written != 2000 {
		t.Fatalf("Written = %d, want 2000", st.Written)
	}
}

func TestQueryMissingFileFails(t *testing.T) {
	if _, err := Query(QueryFilter{Files: []string{"/does/not/exist.ndjson"}}); err == nil {
		t.Fatal("expected error for missing file")
	}
}
