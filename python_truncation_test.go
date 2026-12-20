package tracekit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPythonSDKTruncationParity emits the same over-budget events through the
// Go core tracer and the Python writer, then checks both wire lines and the
// kv-truncation stats counter match the runtime budget contract.
func TestPythonSDKTruncationParity(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	pythonDir := t.TempDir()
	script := `
import json
import sys
from tracekit_embed import Config, Str, Tracer

tracer = Tracer(Config(dir=sys.argv[1], capacity=64, service="trunc"))
tracer.emit("info", "n" * 68)
tracer.emit("warn", "kv.only", Str("big", "v" * 306), Str("after", "dropped"))
tracer.emit("error", "both." + "b" * 60,
            Str("big", "v" * 300), Str("after", "dropped"))
tracer.close()
stats = tracer.stats()
print(json.dumps({
    "truncated": stats.truncated,
    "emitted": stats.emitted,
    "written": stats.written,
}))
`
	cmd := exec.Command(python, "-c", script, pythonDir)
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+pythonRoot,
		"PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python truncation writer: %v\n%s", err, out)
	}
	var pyStats struct {
		Truncated int `json:"truncated"`
		Emitted   int `json:"emitted"`
		Written   int `json:"written"`
	}
	if err := json.Unmarshal(out, &pyStats); err != nil {
		t.Fatalf("decode python stats %q: %v", out, err)
	}

	goDir := t.TempDir()
	tr, err := Init(Config{
		Dir:           goDir,
		Capacity:      64,
		FlushInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	tr.Emit(LevelInfo, strings.Repeat("n", 68))
	tr.Emit(LevelWarn, "kv.only",
		Str("big", strings.Repeat("v", 306)), Str("after", "dropped"))
	tr.Emit(LevelError, "both."+strings.Repeat("b", 60),
		Str("big", strings.Repeat("v", 300)), Str("after", "dropped"))
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	goStats := tr.Stats()
	if pyStats.Truncated != 2 || goStats.Truncated != 2 {
		t.Fatalf("truncated stats python=%d go=%d, want 2 (kv truncation only)",
			pyStats.Truncated, goStats.Truncated)
	}
	if pyStats.Emitted != pyStats.Written || pyStats.Emitted < 3 {
		t.Fatalf("python stats emitted=%d written=%d", pyStats.Emitted, pyStats.Written)
	}

	expected := []struct {
		event string
		level string
		keys  []string
	}{
		{
			event: strings.Repeat("n", maxNameBytes),
			level: "info",
			keys: append(append([]string{}, canonicalWireFields...),
				"trunc_name"),
		},
		{
			event: "kv.only",
			level: "warn",
			keys: append(append([]string{}, canonicalWireFields...),
				"trunc_kv"),
		},
		{
			event: "both." + strings.Repeat("b", maxNameBytes-len("both.")),
			level: "error",
			keys: append(append([]string{}, canonicalWireFields...),
				"trunc_kv", "trunc_name"),
		},
	}

	for _, surface := range []struct {
		name string
		dir  string
	}{
		{"python", pythonDir},
		{"go", goDir},
	} {
		var lines []string
		for _, line := range readSegmentLines(t, surface.dir) {
			var head struct {
				Event string `json:"event"`
			}
			if err := json.Unmarshal([]byte(line), &head); err != nil {
				t.Fatalf("%s: decode event name: %v\nline: %s",
					surface.name, err, line)
			}
			if head.Event == "kv.only" ||
				strings.HasPrefix(head.Event, "n") ||
				strings.HasPrefix(head.Event, "both.") {
				lines = append(lines, line)
			}
		}
		if len(lines) != len(expected) {
			t.Fatalf("%s: business lines = %d, want %d\n%s",
				surface.name, len(lines), len(expected), lines)
		}
		for i, want := range expected {
			line := lines[i]
			if got := strings.Join(topLevelKeys(t, line), ","); got !=
				strings.Join(want.keys, ",") {
				t.Fatalf("%s line %d: keys = %s, want %s\nline: %s",
					surface.name, i, got, strings.Join(want.keys, ","), line)
			}
			var body struct {
				Event string         `json:"event"`
				Level string         `json:"level"`
				KV    map[string]any `json:"kv"`
			}
			if err := json.Unmarshal([]byte(line), &body); err != nil {
				t.Fatalf("%s line %d decode: %v\nline: %s",
					surface.name, i, err, line)
			}
			if body.Event != want.event || body.Level != want.level ||
				len(body.KV) != 0 {
				t.Fatalf("%s line %d = %+v, want event=%q level=%q empty kv",
					surface.name, i, body, want.event, want.level)
			}
			event, err := DecodeLine([]byte(line))
			if err != nil {
				t.Fatalf("%s line %d DecodeLine: %v\nline: %s",
					surface.name, i, err, line)
			}
			if !event.Truncated || event.Name != want.event {
				t.Fatalf("%s line %d decoded = %+v, want truncated %q",
					surface.name, i, event, want.event)
			}
		}
	}
}
