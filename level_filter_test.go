package tracekit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func levelEventLine(ts int64, level, name string) string {
	return fmt.Sprintf(`{"v":1,"ts_ns":%d,"level":%q,"trace":"0x1","span":"0x2","parent":"0","event":%q,"kv":{}}`, ts, level, name)
}

func TestQueryExactLevels(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		levelEventLine(1, "debug", "debug.event"),
		levelEventLine(2, "info", "info.event"),
		levelEventLine(3, "warn", "warn.event"),
		levelEventLine(4, "error", "error.event"),
		levelEventLine(5, "fatal", "fatal.event"),
	}
	if err := os.WriteFile(filepath.Join(dir, "a.ndjson"),
		[]byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	names := func(events []Event) []string {
		out := make([]string, len(events))
		for i, ev := range events {
			out[i] = ev.Name
		}
		return out
	}

	events, err := Query(QueryFilter{Dir: dir, Levels: []Level{LevelWarn, LevelError}})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if got, want := names(events), []string{"warn.event", "error.event"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("exact levels = %v, want %v", got, want)
	}

	// Empty Levels keeps the old any-level behavior.
	all, err := Query(QueryFilter{Dir: dir, Levels: nil})
	if err != nil {
		t.Fatalf("Query all: %v", err)
	}
	if len(all) != len(lines) {
		t.Fatalf("empty Levels = %d events, want %d", len(all), len(lines))
	}

	// MinLevel and Levels combine as an intersection.
	minError := LevelError
	intersect, err := Query(QueryFilter{
		Dir:      dir,
		MinLevel: &minError,
		Levels:   []Level{LevelWarn, LevelError},
	})
	if err != nil {
		t.Fatalf("Query intersection: %v", err)
	}
	if got, want := names(intersect), []string{"error.event"}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("intersection = %v, want %v", got, want)
	}

	// Duplicate levels are harmless.
	dup, err := Query(QueryFilter{Dir: dir, Levels: []Level{LevelWarn, LevelWarn}})
	if err != nil {
		t.Fatalf("Query duplicate levels: %v", err)
	}
	if got := names(dup); len(got) != 1 || got[0] != "warn.event" {
		t.Fatalf("duplicate levels = %v, want [warn.event]", got)
	}
}

func TestMatchEventExactLevels(t *testing.T) {
	f := QueryFilter{Levels: []Level{LevelWarn}}
	if !MatchEvent(f, Event{Level: LevelWarn, Name: "warn.event"}) {
		t.Fatal("warn event should match exact warn set")
	}
	if MatchEvent(f, Event{Level: LevelError, Name: "error.event"}) {
		t.Fatal("error event should not match exact warn set")
	}
}
