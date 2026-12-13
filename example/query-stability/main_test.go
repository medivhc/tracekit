package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// repoRoot is two levels up: example/query-stability -> repository root.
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

func runCLI(t *testing.T, bin string, stdin []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = repoRoot(t)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("tracekit %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

func TestRunWritesByteIdenticalDataset(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	a, err := run(dirA)
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(dirB)
	if err != nil {
		t.Fatal(err)
	}
	if a.Events != eventCount || b.Events != eventCount {
		t.Fatalf("events = %d/%d, want %d", a.Events, b.Events, eventCount)
	}
	if a.Bytes != b.Bytes || a.Segments != 2 || b.Segments != 2 {
		t.Fatalf("summaries differ: %+v vs %+v", a, b)
	}

	namesA := segmentNames(t, dirA)
	namesB := segmentNames(t, dirB)
	if strings.Join(namesA, ",") != strings.Join(namesB, ",") {
		t.Fatalf("segment names = %v vs %v", namesA, namesB)
	}
	if strings.Join(namesA, ",") != segmentA+","+segmentB {
		t.Fatalf("segment names = %v, want [%s %s]", namesA, segmentA, segmentB)
	}
	for _, name := range namesA {
		rawA, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatal(err)
		}
		rawB, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rawA, rawB) {
			t.Fatalf("%s is not byte-identical across runs", name)
		}
	}
}

// TestCLIOutputIsStable runs every documented query three times and requires
// byte-identical stdout, then compares it with the golden output printed in
// docs/query-output-stability.md. A stable run is the user-facing requirement;
// the golden file keeps the doc honest.
func TestCLIOutputIsStable(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(dir); err != nil {
		t.Fatal(err)
	}
	bin := buildCLI(t)

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "scan order and limit",
			args: []string{"query", "--dir", dir, "--limit", "3", "--format", "logfmt"},
			want: strings.Join([]string{
				"ts=2026-12-13T00:00:00Z level=info event=http.request.end trace=0x100 span=0x101 bytes=100 dur=1000000 path=/alpha status=200",
				"ts=2026-12-13T00:00:00.001Z level=info event=http.request.end trace=0x100 span=0x102 bytes=100 dur=1000000 path=/beta status=200",
				"ts=2026-12-13T00:00:00.002Z level=info event=http.request.end trace=0x100 span=0x103 bytes=100 dur=1000000 path=/gamma status=200",
				"",
			}, "\n"),
		},
		{
			name: "tie break by group name",
			args: []string{"query", "--dir", dir, "--event", "http.*",
				"--agg", "sum", "--agg-field", "bytes",
				"--group-by", "kv:path", "--format", "text"},
			want: strings.Join([]string{
				"sum bytes group=kv:path:/alpha = 100  events=1 samples=1 skipped=0",
				"sum bytes group=kv:path:/beta = 100  events=1 samples=1 skipped=0",
				"sum bytes group=kv:path:/gamma = 100  events=1 samples=1 skipped=0",
				"",
			}, "\n"),
		},
		{
			name: "p95 skips missing field",
			args: []string{"query", "--dir", dir, "--agg", "p95",
				"--agg-field", "dur", "--group-by", "event", "--format", "jsonl"},
			want: strings.Join([]string{
				`{"agg":"p95","field":"dur","group_by":"event","group":"db.query","events":1,"samples":1,"skipped":0,"value":3000000}`,
				`{"agg":"p95","field":"dur","group_by":"event","group":"queue.enqueue","events":2,"samples":1,"skipped":1,"value":2000000}`,
				`{"agg":"p95","field":"dur","group_by":"event","group":"http.request.end","events":3,"samples":3,"skipped":0,"value":1000000}`,
				"",
			}, "\n"),
		},
		{
			name: "csv schema and kv key order",
			args: []string{"query", "--dir", dir, "--event", "queue.*", "--format", "csv"},
			want: strings.Join([]string{
				"ts,ts_ns,level,event,trace,span,parent,kv",
				`2026-12-13T00:00:00.003Z,1797120000003000000,info,queue.enqueue,0x100,0x104,,"{""bytes"":256,""dur"":2000000,""len"":64,""queue"":""inbound""}"`,
				`2026-12-13T00:00:00.004Z,1797120000004000000,warn,queue.enqueue,0x100,0x105,,"{""bytes"":32,""len"":8,""queue"":""outbound""}"`,
				"",
			}, "\n"),
		},
		{
			name: "stats tie break and severity order",
			args: []string{"stats", "--dir", dir},
			want: "segments\t2\nevents\t6\nbytes\t1255\n" +
				"range\t2026-12-13T00:00:00Z .. 2026-12-13T00:00:00.005Z\n" +
				"truncated\t0\n" +
				"level\tinfo=5 warn=1\n" +
				"event\thttp.request.end=3 queue.enqueue=2 db.query=1\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first := runCLI(t, bin, nil, tc.args...)
			for i := 0; i < 2; i++ {
				if got := runCLI(t, bin, nil, tc.args...); got != first {
					t.Fatalf("run %d differs from run 0:\n--- first ---\n%s\n--- next ---\n%s", i+2, first, got)
				}
			}
			if first != tc.want {
				t.Fatalf("stdout:\n--- got ---\n%s\n--- want ---\n%s", first, tc.want)
			}
		})
	}
}

// TestStdinMatchesDirectory reinforces the scan-order contract: feeding the
// same segments in lexical order on stdin yields byte-identical output to
// --dir, because both paths use the same filter and renderer.
func TestStdinMatchesDirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(dir); err != nil {
		t.Fatal(err)
	}
	bin := buildCLI(t)

	var input []byte
	for _, name := range segmentNames(t, dir) {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		input = append(input, raw...)
	}
	for _, format := range []string{"logfmt", "text", "csv", "json-array"} {
		t.Run(format, func(t *testing.T) {
			fromDir := runCLI(t, bin, nil, "query", "--dir", dir, "--format", format)
			fromStdin := runCLI(t, bin, input, "query", "-", "--format", format)
			if fromDir != fromStdin {
				t.Fatalf("%s: --dir and stdin differ:\n--- dir ---\n%s\n--- stdin ---\n%s",
					format, fromDir, fromStdin)
			}
		})
	}
}

func segmentNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".ndjson") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}
