// Command ecosystem is a complete two-language tracekit sample: a Go gateway
// and a Python worker write to sibling project directories under one trace
// root, then the gateway reads both back with tracekit.Query.
//
// It is the smallest end-to-end check that the Go and Python SDKs agree on the
// wire format, lifecycle events and the version they report:
//
//	go run ./example/ecosystem
//	go run ./example/ecosystem -dir ./out/ecosystem -no-python
//
// The output ends with the exact query/tail commands for the generated data.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/sdk/go/tracekitx"
)

// workerScript is embedded so `go run` works from any working directory; the
// same file is also runnable directly with python3.
//
//go:embed worker.py
var workerScript []byte

const defaultRoot = "./out/ecosystem"

type summary struct {
	project string
	dir     string
	events  int
	sdk     string
	version string
	names   map[string]int
}

func main() {
	root := flag.String("dir", defaultRoot, "trace root; gateway/ and worker/ are created below it")
	python := flag.String("python", "python3", "Python interpreter for the worker sample")
	noPython := flag.Bool("no-python", false, "run only the Go gateway")
	flag.Parse()
	if err := run(*root, *python, *noPython); err != nil {
		fmt.Fprintln(os.Stderr, "ecosystem:", err)
		os.Exit(1)
	}
}

func run(root, python string, noPython bool) error {
	root = strings.TrimSpace(root)
	if root == "" {
		root = defaultRoot
	}
	gatewayDir := filepath.Join(root, "gateway")
	workerDir := filepath.Join(root, "worker")

	if err := writeGateway(gatewayDir); err != nil {
		return err
	}
	if !noPython {
		if err := runWorker(root, python, workerDir); err != nil {
			return err
		}
	}

	projects := []string{"gateway"}
	if !noPython {
		projects = append(projects, "worker")
	}
	for _, project := range projects {
		sum, err := summarize(project, filepath.Join(root, project))
		if err != nil {
			return err
		}
		fmt.Printf("%-8s events=%-3d sdk=%-6s version=%s\n",
			sum.project, sum.events, emptyDash(sum.sdk), emptyDash(sum.version))
		fmt.Printf("         %s\n", formatCounts(sum.names))
	}

	fmt.Printf("\necosystem: wrote NDJSON under %s\n", root)
	fmt.Printf("  tracekit query --dir %s --event 'http.*' --format text\n", gatewayDir)
	if !noPython {
		fmt.Printf("  tracekit query --dir %s --event 'job.*' --format text\n", workerDir)
		fmt.Printf("  tracekit tail  --dir %s --project worker --level info --json\n", root)
	}
	return nil
}

// writeGateway mirrors the request path of a small Go service: one request
// trace with an HTTP span, a database call and a response event.
func writeGateway(dir string) error {
	rt, err := tracekitx.Init(tracekitx.Config{
		Dir:      dir,
		Service:  "gateway",
		Capacity: 1024,
		MinLevel: tracekitx.LevelInfo,
	})
	if err != nil {
		return err
	}

	ctx, span := rt.Start(context.Background(), "checkout")
	rt.EmitContext(ctx, tracekitx.LevelInfo, "http.request",
		tracekitx.Str("method", "POST"),
		tracekitx.Str("path", "/checkout"),
		tracekitx.Str("remote", "10.0.0.7"))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "db.query",
		tracekitx.Str("op", "select"),
		tracekitx.Str("table", "orders"),
		tracekitx.Dur("dur", 2*time.Millisecond))
	rt.EmitContext(ctx, tracekitx.LevelInfo, "http.response",
		tracekitx.Int("status", 201),
		tracekitx.Int("bytes", 128),
		tracekitx.Dur("dur", 3*time.Millisecond))
	rt.End(span)
	return rt.Close()
}

// runWorker writes the embedded Python sample to the trace root and executes
// it with the Python SDK on PYTHONPATH. The script is embedded so the demo does
// not depend on the caller's working directory.
func runWorker(root, python, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	script := filepath.Join(root, "worker.py")
	if err := os.WriteFile(script, workerScript, 0o644); err != nil {
		return err
	}
	cmd := exec.Command(python, script, "--dir", dir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = pythonEnv()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("python worker (is tracekit_embed importable?): %w", err)
	}
	return nil
}

// pythonEnv prepends sdk/python to PYTHONPATH so the checkout is runnable
// without installing the package.
func pythonEnv() []string {
	env := os.Environ()
	sdk := sdkPythonDir()
	if sdk == "" {
		return env
	}
	path := os.Getenv("PYTHONPATH")
	if path == "" {
		return append(env, "PYTHONPATH="+sdk)
	}
	return append(env, "PYTHONPATH="+sdk+string(os.PathListSeparator)+path)
}

func sdkPythonDir() string {
	_, file, _, ok := runtime.Caller(0)
	if ok {
		root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
		dir := filepath.Join(root, "sdk", "python")
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
	}
	if wd, err := os.Getwd(); err == nil {
		dir := filepath.Join(wd, "sdk", "python")
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
	}
	return ""
}

func summarize(project, dir string) (summary, error) {
	evs, err := tracekit.Query(tracekit.QueryFilter{Dir: dir})
	if err != nil {
		return summary{}, fmt.Errorf("%s: %w", project, err)
	}
	sum := summary{project: project, dir: dir, events: len(evs), names: make(map[string]int, len(evs))}
	for _, ev := range evs {
		sum.names[ev.Name]++
		if ev.Name != "trace.start" {
			continue
		}
		sum.sdk = kvString(ev.KV["sdk"])
		sum.version = kvString(ev.KV["version"])
	}
	if sum.version == "" {
		return summary{}, fmt.Errorf("%s: trace.start has no sdk/version", project)
	}
	return sum, nil
}

func kvString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func formatCounts(names map[string]int) string {
	keys := make([]string, 0, len(names))
	for name := range names {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, name := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", name, names[name]))
	}
	return strings.Join(parts, " ")
}

func emptyDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}
