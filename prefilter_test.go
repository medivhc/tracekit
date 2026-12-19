package tracekit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func prefilterTestFilters() map[string]QueryFilter {
	warn := LevelWarn
	trace := uint64(1)
	span := uint64(2)
	parent := uint64(0)
	since := time.Unix(0, 2_000)
	until := time.Unix(0, 5_000)
	return map[string]QueryFilter{
		"event-exact":  {Event: "keep"},
		"event-star":   {Event: "http.*"},
		"event-mid":    {Event: "*drop*"},
		"event-q":      {Event: "k?ep"},
		"event-class":  {Event: "[k]eep"},
		"event-slash":  {Event: "*a"},
		"min-level":    {MinLevel: &warn},
		"levels":       {Levels: []Level{LevelInfo, LevelError}},
		"time-window":  {Since: since, Until: until},
		"trace":        {Trace: &trace},
		"span":         {Span: &span},
		"parent":       {Parent: &parent},
		"combined":     {Event: "http.*", MinLevel: &warn, Trace: &trace},
		"kv-plus-text": {Event: "keep", KV: []KVFilter{{Key: "n", Op: "exists"}}},
	}
}

func TestPrefilterHeaderLineEquivalence(t *testing.T) {
	lines := []string{
		`{"v":1,"ts":"2026-12-12T00:00:01Z","ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"keep","kv":{"n":1}}`,
		`{"v":1,"ts_ns":3000,"level":"warn","trace":"1","span":"0x2","parent":"0x0","event":"http.request","kv":{"n":2,"ok":true}}`,
		` {"event" : "http.request" , "ts_ns" : 2500 , "level" : "warning" , "trace" : "0x01" , "span" : " 2 " , "kv" : {"nested":{"a":[1,2,{"b":"x}y"}]}} } `,
		`{"unknown":{"deep":[true,false,null,-1.25e+2,"escaped\"quote\\"]},"event":"drop","ts_ns":1500,"level":"info","trace":"0x1","span":"0x2"}`,
		`{"event":"keep\n","ts_ns":2000,"level":"err"}`,
		`{"event":"ke\u0065p","ts_ns":2000,"level":"info"}`,
		`{"\u0065vent":"keep","ts_ns":2000,"level":"info"}`,
		`{"Event":"keep","ts_ns":2000,"level":"info"}`,
		`{"Event":"drop","ts_ns":2000,"level":"info"}`,
		`{"event":"drop","event":"keep","ts_ns":2000,"level":"info"}`,
		`{"event":"keep","event":"drop","ts_ns":2000,"level":"info"}`,
		`{"event":"drop","ts_ns":1000,"ts_ns":4000,"level":"info"}`,
		`{"event":"drop","ts_ns":4000,"ts_ns":1000,"level":"info"}`,
		`{"event":"drop","ts":"2026-12-12T00:00:03Z","ts_ns":0,"level":"info"}`,
		`{"event":"drop","ts":"not-a-time","ts_ns":0,"level":"info"}`,
		`{"event":"drop","ts_ns":null,"level":"info"}`,
		`{"event":null,"ts_ns":3000,"level":"info"}`,
		`{"event":"drop","ts_ns":"3000","level":"info"}`,
		`{"event":"drop","ts_ns":3000,"level":"bogus"}`,
		`{"event":"drop","ts_ns":3000,"level":"critical","trace":"0xffffffffffffffffffff","span":"-1","parent":"0X2"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trace":"0x1","span":"0x2","parent":"0"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","kv":"scalar"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","kv":null}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trunc_kv":null}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trunc_kv":false,"trunc_name":true}`,
		`{"event":"drop","ts_ns":-1,"level":"info"}`,
		`{"event":"drop","ts_ns":1e3,"level":"info"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","v":"1"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","ts":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","level":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trace":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","span":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","parent":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trunc_kv":"false"}`,
		`{"event":"drop","ts_ns":3000,"level":"info","trunc_name":1}`,
		`{"event":"drop","ts_ns":3000,"level":"info","kv":{"bad":}}`,
		`{"event":"drop","ts_ns":3000,"level":"info",}`,
		`{"event":"drop","ts_ns":3000,"level":"info"`,
		`{"event":"drop","ts_ns":3000,"level":"info"} trailing`,
		`{"event":"drop","ts_ns":01,"level":"info"}`,
		`[]`,
		`null`,
		`"event"`,
		"{\"event\":\"dr\xffop\",\"ts_ns\":3000,\"level\":\"info\"}",
		`{"event":"drop","ts_ns":3000,"level":"info","kv":{"utf":"héllo","ctrl":"line\tbreak"}}`,
	}
	filters := prefilterTestFilters()
	for name, f := range filters {
		for i, line := range lines {
			raw := []byte(line)
			_, ev, decodeErr := decodeWireHeader(raw)
			rejected := rejectHeaderLine(raw, &f)
			if rejected && (decodeErr != nil || f.matchHeader(ev)) {
				t.Fatalf("filter %s line %d: rejected line with decodeErr=%v headerMatch=%v\nline=%s",
					name, i+1, decodeErr, decodeErr == nil && f.matchHeader(ev), line)
			}
		}
	}
}

func TestPrefilterIsConservativeOnUnusualInput(t *testing.T) {
	f := QueryFilter{Event: "keep"}
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"canonical-mismatch", `{"event":"drop","ts_ns":1}`, true},
		{"canonical-match", `{"event":"keep","ts_ns":1}`, false},
		{"malformed", `{"event":"drop"`, false},
		{"wrong-type", `{"event":"drop","ts_ns":"1"}`, false},
		{"escaped-key", `{"\u0065vent":"keep"}`, false},
		{"escaped-value", `{"event":"ke\u0065p"}`, false},
		{"folded-key", `{"Event":"keep"}`, false},
		{"glob-question", `{"event":"drop"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filter := f
			if tc.name == "glob-question" {
				filter.Event = "k?ep"
			}
			if got := rejectHeaderLine([]byte(tc.line), &filter); got != tc.want {
				t.Fatalf("rejectHeaderLine = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPrefilterScanKeepsDiagnosticsAndStats(t *testing.T) {
	lines := []string{
		`{"v":1,"ts_ns":1000,"level":"info","event":"drop","kv":{"n":1}}`,
		`{"v":1,"ts_ns":2000,"level":"warn","event":"keep","kv":{"n":2}}`,
		`{"v":1,"ts_ns":3000,"level":"info","event":"drop","kv":{"broken":}}`,
		`{"v":1,"ts_ns":4000,"level":"warn","event":"keep","kv":{"n":4}}`,
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "seg.ndjson")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The two valid "drop" lines are rejected by the fast path; the malformed
	// line still reaches encoding/json and reports the same path:line.
	var strictGot []string
	stats, err := ScanWithStats(QueryFilter{Dir: dir, Event: "keep"}, func(ev Event) error {
		strictGot = append(strictGot, ev.Name)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "seg.ndjson:3:") {
		t.Fatalf("strict err = %v, want seg.ndjson:3", err)
	}
	if stats.Lines != 3 || stats.BadLines != 1 || stats.Skipped != 0 || stats.Matched != 1 {
		t.Fatalf("strict stats = %+v", stats)
	}
	if len(strictGot) != 1 || strictGot[0] != "keep" {
		t.Fatalf("strict events = %v, want [keep]", strictGot)
	}

	var skipGot []Event
	stats, err = ScanWithStats(QueryFilter{Dir: dir, Event: "keep", SkipBad: true}, func(ev Event) error {
		skipGot = append(skipGot, ev)
		return nil
	})
	if err != nil {
		t.Fatalf("SkipBad ScanWithStats: %v", err)
	}
	if stats.Lines != 4 || stats.BadLines != 1 || stats.Skipped != 1 || stats.Matched != 2 {
		t.Fatalf("skip-bad stats = %+v", stats)
	}
	if len(skipGot) != 2 || skipGot[0].KV["n"].(json.Number).String() != "2" {
		t.Fatalf("skip-bad events = %+v", skipGot)
	}

	// A wrong field type is not a syntax error and must not be silently
	// rejected by the prefilter even when the event name does not match.
	badType := `{"v":"1","ts_ns":1000,"level":"info","event":"drop"}`
	if err := os.WriteFile(path, []byte(badType+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stats, err = ScanWithStats(QueryFilter{Dir: dir, Event: "keep"}, func(Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "seg.ndjson:1:") {
		t.Fatalf("wrong-type err = %v, want seg.ndjson:1", err)
	}
	if stats.Lines != 1 || stats.BadLines != 1 || stats.Skipped != 0 || stats.Matched != 0 {
		t.Fatalf("wrong-type stats = %+v", stats)
	}
	stats, err = ScanWithStats(QueryFilter{Dir: dir, Event: "keep", SkipBad: true}, func(Event) error { return nil })
	if err != nil || stats.BadLines != 1 || stats.Skipped != 1 {
		t.Fatalf("wrong-type SkipBad stats = %+v, err = %v", stats, err)
	}
}

func TestPrefilterHelpersMatchCore(t *testing.T) {
	levels := []string{"trace", "debug", "info", "warn", "warning", "err", "error", "critical", "crit", "fatal", "", "INFO", "bogus"}
	for _, name := range levels {
		want, wantOK := ParseLevel(name)
		got, gotOK := parseLevelFast([]byte(name))
		if got != want || gotOK != wantOK {
			t.Fatalf("parseLevelFast(%q) = (%v,%v), want (%v,%v)", name, got, gotOK, want, wantOK)
		}
	}

	ids := []string{"", " ", "0", "1", "010", "0x1", "0X1f", " 0x10 ", "-1", "+1", "0x", "0xg", "18446744073709551615", "18446744073709551616"}
	for _, raw := range ids {
		want, _ := ParseID(raw)
		got, ok := parseIDFast([]byte(raw))
		if !ok || got != want {
			t.Fatalf("parseIDFast(%q) = (%d,%v), want %d", raw, got, ok, want)
		}
	}
	if _, ok := parseIDFast([]byte("\u00a01")); ok {
		t.Fatal("parseIDFast must defer non-ASCII whitespace to ParseID")
	}

	patterns := []struct {
		pattern string
		name    string
	}{
		{"keep", "keep"},
		{"keep", "drop"},
		{"http.*", "http.request"},
		{"http.*", "http.request.done"},
		{"http.*", "queue.drop"},
		{"*drop*", "queue.drop"},
		{"*drop*", "queue.drop.extra"},
		{"a*c", "abbbc"},
		{"a*c", "abbb"},
		{"a*c", "ac"},
		{"*", "a/b"},
		{"*a", "a"},
		{"*a", "ba"},
		{"a/*", "a/"},
		{"a/*", "a/b/c"},
		{"**", "anything"},
		{"", ""},
	}
	for _, tc := range patterns {
		want := matchEvent(tc.pattern, tc.name)
		got, ok := matchEventFast(tc.pattern, []byte(tc.name))
		if !ok || got != want {
			t.Fatalf("matchEventFast(%q,%q) = (%v,%v), want %v", tc.pattern, tc.name, got, ok, want)
		}
	}
	for _, pattern := range []string{"a?c", "[ab]*", `a\*b`} {
		if _, ok := matchEventFast(pattern, []byte("abc")); ok {
			t.Fatalf("matchEventFast must defer pattern %q to path.Match", pattern)
		}
	}
}

func TestPrefilterTimeFallsBackToTS(t *testing.T) {
	line := `{"v":1,"ts":"2026-12-12T00:00:03Z","ts_ns":0,"level":"info","event":"keep"}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "seg.ndjson"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 12, 12, 0, 0, 2, 0, time.UTC)
	until := time.Date(2026, 12, 12, 0, 0, 4, 0, time.UTC)
	evs, err := Query(QueryFilter{Dir: dir, Event: "keep", Since: since, Until: until})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(evs) != 1 || evs[0].Name != "keep" || evs[0].TimeNS != since.Add(time.Second).UnixNano() {
		t.Fatalf("events = %+v, want keep at 2026-12-12T00:00:03Z", evs)
	}
	// Same line outside the window must also be rejected through the fallback.
	evs, err = Query(QueryFilter{Dir: dir, Event: "keep", Since: until})
	if err != nil {
		t.Fatalf("Query outside window: %v", err)
	}
	if len(evs) != 0 {
		t.Fatalf("events outside window = %+v", evs)
	}
}

func TestPrefilterBaselineParity(t *testing.T) {
	// Compare scans with and without header filters against a straightforward
	// decode-all reference on a mixed corpus.
	lines := []string{
		`{"v":1,"ts_ns":1000,"level":"info","trace":"0x1","span":"0x2","parent":"0","event":"http.request","kv":{"dur":10}}`,
		`{"v":1,"ts_ns":2000,"level":"warn","trace":"0x1","span":"0x3","parent":"0x2","event":"queue.drop","kv":{"len":64}}`,
		`{"v":1,"ts_ns":3000,"level":"error","trace":"0x2","span":"0x4","parent":"0","event":"http.request","kv":{"dur":20}}`,
		`{"event":"http.request","ts_ns":4000,"level":"warning","trace":"0x2","span":"0x5","parent":"0x4"}`,
		`{"event":"queue.drop","ts_ns":5000,"level":"debug","trace":"0x3","span":"0x6","parent":"0"}`,
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "seg.ndjson"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := make([]Event, 0, len(lines))
	for _, line := range lines {
		ev, err := DecodeLine([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		ref = append(ref, ev)
	}
	warn := LevelWarn
	since := time.Unix(0, 1500)
	trace := uint64(1)
	filters := []QueryFilter{
		{Event: "http.*"},
		{Event: "*drop*", MinLevel: &warn},
		{Event: "http.request", Trace: &trace, Since: since},
		{Levels: []Level{LevelWarn, LevelDebug}, Since: since},
		{Event: "missing.*"},
		{Event: "http.*", SkipBad: true, Limit: 1},
	}
	for i, f := range filters {
		f.Dir = dir
		got, err := Query(f)
		if err != nil {
			t.Fatalf("filter %d Query: %v", i, err)
		}
		var want []Event
		for _, ev := range ref {
			if f.match(ev) {
				want = append(want, ev)
				if f.Limit > 0 && len(want) >= f.Limit {
					break
				}
			}
		}
		if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Fatalf("filter %d:\n got=%+v\nwant=%+v", i, got, want)
		}
	}
}
