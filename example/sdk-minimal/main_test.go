package main

import (
	"testing"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func TestRunWritesLifecycleAndJobEvents(t *testing.T) {
	dir := t.TempDir()
	if err := run("sdk-minimal-test", dir); err != nil {
		t.Fatalf("run: %v", err)
	}
	rt, err := tracekitx.New("sdk-minimal-test", dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer rt.Close()
	evs, err := rt.Query(tracekitx.QueryFilter{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	counts := map[string]int{}
	for _, ev := range evs {
		counts[ev.Name]++
	}
	for name, want := range map[string]int{
		"lifecycle.start": 1,
		"job.process":     3,
		"queue.retry":     1,
		"lifecycle.stop":  1,
		"trace.start":     1,
		"trace.stop":      1,
	} {
		if counts[name] != want {
			t.Fatalf("%s count = %d, want %d (all=%v)", name, counts[name], want, counts)
		}
	}
}
