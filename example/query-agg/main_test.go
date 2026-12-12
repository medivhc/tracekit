package main

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// These numbers are also printed in README.md; keep them in sync when the
// generator mix changes.
const (
	totalEvents    = 200
	httpEvents     = 120
	queueEvents    = 40
	dbEvents       = 40
	httpBytesSum   = 73260
	queueBytesSum  = 4020
	dbBytesSum     = 519680
	eventCSVHeader = "ts,ts_ns,level,event,trace,span,parent,kv"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("tests must run from the repository: %v", err)
	}
	return root
}

func TestRunWritesDeterministicDataset(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	a, err := run(dirA, totalEvents)
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(dirB, totalEvents)
	if err != nil {
		t.Fatal(err)
	}
	if a.Events != totalEvents || b.Events != totalEvents {
		t.Fatalf("events = %d/%d, want %d", a.Events, b.Events, totalEvents)
	}

	eventsA, err := tracekit.Query(tracekit.QueryFilter{Dir: dirA})
	if err != nil {
		t.Fatal(err)
	}
	eventsB, err := tracekit.Query(tracekit.QueryFilter{Dir: dirB})
	if err != nil {
		t.Fatal(err)
	}
	shape := func(events []tracekit.Event) map[string]int {
		names := map[string]int{}
		for _, ev := range events {
			names[ev.Name]++
		}
		return names
	}
	want := map[string]int{
		"http.request.end": httpEvents,
		"queue.enqueue":    queueEvents,
		"db.query":         dbEvents,
	}
	if got := shape(eventsA); !reflect.DeepEqual(got, want) {
		t.Fatalf("event mix = %v, want %v", got, want)
	}
	if got := shape(eventsB); !reflect.DeepEqual(got, want) {
		t.Fatalf("second run event mix = %v, want %v", got, want)
	}

	for _, ev := range eventsA {
		if ev.TraceID == 0 || ev.SpanID == 0 {
			t.Fatalf("%s has zero trace/span id: %+v", ev.Name, ev)
		}
		if _, ok := ev.KV["bytes"]; !ok {
			t.Fatalf("%s missing bytes: %v", ev.Name, ev.KV)
		}
	}
}

func TestCLIAggregationAndExport(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(dir, totalEvents); err != nil {
		t.Fatal(err)
	}
	bin := buildCLI(t)

	t.Run("count by event", func(t *testing.T) {
		out := runCLI(t, bin, "query", "--dir", dir,
			"--agg", "count", "--group-by", "event", "--top", "3", "--format", "jsonl")
		var rows []struct {
			Agg     string `json:"agg"`
			GroupBy string `json:"group_by"`
			Group   string `json:"group"`
			Value   int64  `json:"value"`
			Events  int64  `json:"events"`
		}
		decodeJSONLines(t, out, &rows)
		if len(rows) != 3 {
			t.Fatalf("rows = %d, want 3:\n%s", len(rows), out)
		}
		want := []struct {
			group string
			value int64
		}{{"http.request.end", httpEvents}, {"db.query", dbEvents}, {"queue.enqueue", queueEvents}}
		for i, w := range want {
			if rows[i].Agg != "count" || rows[i].GroupBy != "event" ||
				rows[i].Group != w.group || rows[i].Value != w.value || rows[i].Events != w.value {
				t.Fatalf("row %d = %+v, want group=%s value=%d", i, rows[i], w.group, w.value)
			}
		}
	})

	t.Run("sum bytes csv", func(t *testing.T) {
		out := runCLI(t, bin, "query", "--dir", dir,
			"--agg", "sum", "--agg-field", "bytes", "--group-by", "event", "--format", "csv")
		records := parseCSV(t, out)
		wantHeader := []string{"agg", "field", "group_by", "group", "value", "events", "samples", "skipped"}
		if !reflect.DeepEqual(records[0], wantHeader) {
			t.Fatalf("header = %v, want %v", records[0], wantHeader)
		}
		got := map[string]int64{}
		for _, row := range records[1:] {
			got[row[3]] = mustInt(t, row[4])
			if row[5] != row[6] {
				t.Fatalf("events != samples for %s: %v", row[3], row)
			}
		}
		want := map[string]int64{
			"http.request.end": httpBytesSum,
			"queue.enqueue":    queueBytesSum,
			"db.query":         dbBytesSum,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("sum bytes = %v, want %v", got, want)
		}
	})

	t.Run("level count json array", func(t *testing.T) {
		out := runCLI(t, bin, "query", "--dir", dir,
			"--agg", "count", "--group-by", "level", "--format", "json-array")
		var rows []map[string]any
		if err := json.Unmarshal([]byte(out), &rows); err != nil {
			t.Fatalf("json-array %q: %v", out, err)
		}
		if len(rows) != 4 {
			t.Fatalf("level groups = %d, want 4: %v", len(rows), rows)
		}
	})

	t.Run("event exports", func(t *testing.T) {
		csvOut := runCLI(t, bin, "query", "--dir", dir, "--format", "csv", "--limit", "1")
		records := parseCSV(t, csvOut)
		if len(records) != 2 {
			t.Fatalf("csv rows = %d, want header + 1:\n%s", len(records), csvOut)
		}
		if got := strings.Join(records[0], ","); got != eventCSVHeader {
			t.Fatalf("csv header = %q, want %q", got, eventCSVHeader)
		}
		var kv map[string]any
		if err := json.Unmarshal([]byte(records[1][7]), &kv); err != nil {
			t.Fatalf("csv kv %q: %v", records[1][7], err)
		}
		if _, ok := kv["bytes"]; !ok {
			t.Fatalf("csv kv missing bytes: %v", kv)
		}

		out := runCLI(t, bin, "query", "--dir", dir, "--format", "json-array", "--limit", "2")
		var events []map[string]any
		if err := json.Unmarshal([]byte(out), &events); err != nil {
			t.Fatalf("json-array %q: %v", out, err)
		}
		if len(events) != 2 {
			t.Fatalf("json-array events = %d, want 2", len(events))
		}
		for _, ev := range events {
			if ev["v"] != float64(1) || ev["event"] == "" {
				t.Fatalf("unexpected event shape: %v", ev)
			}
		}
	})
}

func buildCLI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tracekit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/tracekit")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/tracekit: %v\n%s", err, out)
	}
	return bin
}

func runCLI(t *testing.T, bin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = repoRoot(t)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("tracekit %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

func decodeJSONLines(t *testing.T, out string, dst any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var rows []json.RawMessage
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode jsonl %q: %v", out, err)
		}
		rows = append(rows, raw)
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, dst); err != nil {
		t.Fatalf("decode jsonl %q: %v", out, err)
	}
}

func parseCSV(t *testing.T, out string) [][]string {
	t.Helper()
	records, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatalf("parse csv %q: %v", out, err)
	}
	return records
}

func mustInt(t *testing.T, raw string) int64 {
	t.Helper()
	var n int64
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		t.Fatalf("parse int %q: %v", raw, err)
	}
	return n
}
