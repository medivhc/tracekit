package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTailLastBoundsOnlyInitialSnapshot proves tail --last uses the same
// now-D..now window as query/stats for the initial snapshot: events older than
// the window and events stamped in the future are excluded, while recent ones
// are printed.
func TestTailLastBoundsOnlyInitialSnapshot(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(now.Add(-3*time.Hour).UnixNano(), "info", "old", ``, 1, 1),
		testLine(now.Add(-1*time.Minute).UnixNano(), "info", "recent", ``, 1, 2),
		testLine(now.Add(time.Hour).UnixNano(), "info", "future", ``, 1, 3),
	)

	var out, errOut bytes.Buffer
	if err := runTailContext(context.Background(),
		[]string{"--dir", dir, "-f=false", "-n", "10", "--last", "1h"}, &out, &errOut); err != nil {
		t.Fatalf("tail --last: %v (%s)", err, errOut.String())
	}
	lines := nonEmptyLines(out.String())
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"recent"`) {
		t.Fatalf("tail --last lines = %v, want only recent", lines)
	}
}

// TestTailLastDoesNotStarveFollow proves the now upper bound of --last is
// scoped to the initial snapshot. A live event appended after startup must
// still be printed by follow mode even though its timestamp is after the
// snapshot's "until now".
func TestTailLastDoesNotStarveFollow(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeSeg(t, dir, "tracekit-1.ndjson",
		testLine(now.Add(-3*time.Hour).UnixNano(), "info", "old", ``, 1, 1),
		testLine(now.Add(-1*time.Minute).UnixNano(), "info", "recent", ``, 1, 2),
	)
	path := filepath.Join(dir, "tracekit-1.ndjson")

	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runTailContext(ctx,
			[]string{"--dir", dir, "-n", "10", "--last", "1h", "--interval", "5ms"}, &out, io.Discard)
	}()
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(out.String(), `"event":"recent"`)
	})
	if strings.Contains(out.String(), `"event":"old"`) {
		t.Fatalf("snapshot leaked event older than --last window:\n%s", out.String())
	}

	appendFile(t, path, testLine(time.Now().UnixNano(), "info", "live", ``, 1, 3))
	waitFor(t, 2*time.Second, func() bool {
		return strings.Contains(out.String(), `"event":"live"`)
	})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("tail: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("tail did not stop")
	}
	if strings.Contains(out.String(), `"event":"old"`) {
		t.Fatalf("follow leaked event older than --last window:\n%s", out.String())
	}
}

// TestTailLastValidation pins error handling before any output: invalid
// durations and combinations with explicit bounds fail with the shared
// filter messages, while --last composes with other selection flags.
func TestTailLastValidation(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "invalid", args: []string{"--last", "soon"}, want: "--last: invalid duration"},
		{name: "negative", args: []string{"--last", "-1m"}, want: "duration must be positive"},
		{name: "since-conflict", args: []string{"--last", "5m", "--since", "1h"}, want: "--last cannot be combined"},
		{name: "until-conflict", args: []string{"--last", "5m", "--until", "1h"}, want: "--last cannot be combined"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--dir", dir, "--follow=false"}, tc.args...)
			err := runTailContext(context.Background(), args, &out, &errOut)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("tail %v = %v, want error containing %q", tc.args, err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("tail %v wrote stdout on error: %s", tc.args, out.String())
			}
		})
	}
}
