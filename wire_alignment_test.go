package tracekit

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// canonicalWireFields is the fixed top-level NDJSON field order emitted by the
// Go writer. The Python SDK asserts the same order in
// sdk/python/tests/test_wire_alignment.py.
var canonicalWireFields = []string{
	"v", "ts", "ts_ns", "level", "trace", "span", "parent", "event", "kv",
}

// TestPythonSDKNDJSONFieldAlignment generates real segments with both writers
// and compares the top-level JSON key order and Go's decoded view. This is the
// cross-language half of the Python wire contract test.
func TestPythonSDKNDJSONFieldAlignment(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	pythonRoot, err := filepath.Abs(filepath.Join("sdk", "python"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(pythonRoot, "examples", "emit_fixture.py")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("python fixture: %v", err)
	}

	pythonDir := t.TempDir()
	cmd := exec.Command(python, script, pythonDir)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+pythonRoot)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("python fixture: %v\n%s", err, out)
	}

	goDir := t.TempDir()
	tr, err := Init(Config{
		Dir:           goDir,
		Capacity:      128,
		FlushInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	tr.Emit(LevelInfo, "wire.align",
		Str("queue", "inbound"),
		Int("len", 64),
		Bool("ok", true),
		Float("ratio", 0.5),
		Dur("dur", 1500*time.Microsecond),
	)
	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	want := strings.Join(canonicalWireFields, ",")
	for _, dir := range []string{pythonDir, goDir} {
		lines := readSegmentLines(t, dir)
		if len(lines) == 0 {
			t.Fatalf("%s: no NDJSON lines written", dir)
		}
		for _, line := range lines {
			if got := strings.Join(topLevelKeys(t, line), ","); got != want {
				t.Fatalf("%s: top-level fields = %s, want %s\nline: %s", dir, got, want, line)
			}
			if _, err := DecodeLine([]byte(line)); err != nil {
				t.Fatalf("%s: Go decoder rejected line: %v\nline: %s", dir, err, line)
			}
		}
	}
}

func readSegmentLines(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var lines []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".ndjson") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		for _, line := range strings.Split(string(body), "\n") {
			if strings.TrimSpace(line) != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func topLevelKeys(t *testing.T, line string) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewBufferString(line))
	token, err := dec.Token()
	if err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		t.Fatalf("line is not a JSON object: %q", line)
	}
	var keys []string
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			t.Fatalf("decode key: %v", err)
		}
		key, ok := token.(string)
		if !ok {
			t.Fatalf("non-string key %v in %q", token, line)
		}
		keys = append(keys, key)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			t.Fatalf("decode value for %q: %v", key, err)
		}
	}
	if _, err := dec.Token(); err != nil {
		t.Fatalf("decode closing brace: %v", err)
	}
	return keys
}
