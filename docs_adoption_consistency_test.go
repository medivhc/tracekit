package tracekit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// adoptionProjects ties each 10-minute guide to its runnable example and the
// command the guide prints. TestGuidesEmbedRunnableCode (example/adoption)
// already enforces snippet equality; this table keeps the surrounding prose
// (run commands, defaults, dependency shape) from drifting away from it.
var adoptionProjects = []struct {
	name string
	doc  string
	src  string
	runs []string
}{
	{
		name: "platoon",
		doc:  "docs/adoption/platoon.md",
		src:  "example/adoption/platoon/main.py",
		runs: []string{"python3 example/adoption/platoon/main.py --dir ./out"},
	},
	{
		name: "tun-cake",
		doc:  "docs/adoption/tun-cake.md",
		src:  "example/adoption/tun-cake/main.go",
		runs: []string{"go run ./example/adoption/tun-cake -dir ./out"},
	},
	{
		name: "agent-runtime",
		doc:  "docs/adoption/agent-runtime.md",
		src:  "example/adoption/agent-runtime/main.go",
		runs: []string{"go run ./example/adoption/agent-runtime -dir ./out"},
	},
	{
		name: "fwdstack",
		doc:  "docs/adoption/fwdstack.md",
		src:  "example/adoption/fwdstack/main.go",
		runs: []string{"go run ./example/adoption/fwdstack -path ./out/trace.ndjson"},
	},
	{
		name: "certwarden",
		doc:  "docs/adoption/certwarden.md",
		src:  "example/adoption/certwarden/main.go",
		runs: []string{"go run ./example/adoption/certwarden -dir ./out"},
	},
}

func readAdoptionDoc(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.FromSlash(path))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(body)
}

// TestAdoptionDocsMatchExamples keeps the five guides, the runnable examples and
// the index in one shape: every project has a guide, a source file, the run
// command is copy-pasteable, and the index links all five.
func TestAdoptionDocsMatchExamples(t *testing.T) {
	index := readAdoptionDoc(t, "docs/adoption/README.md")
	exampleIndex := readAdoptionDoc(t, "example/adoption/README.md")

	for _, p := range adoptionProjects {
		t.Run(p.name, func(t *testing.T) {
			doc := readAdoptionDoc(t, p.doc)
			if _, err := os.Stat(filepath.FromSlash(p.src)); err != nil {
				t.Fatalf("%s: %v", p.src, err)
			}
			for _, want := range []string{"<!-- e2e: " + p.src + " -->", "## 10. 状态与后续"} {
				if !strings.Contains(doc, want) {
					t.Errorf("%s is missing %q", p.doc, want)
				}
			}
			for _, run := range p.runs {
				if !strings.Contains(doc, run) {
					t.Errorf("%s does not print the documented command %q", p.doc, run)
				}
				if !strings.Contains(exampleIndex, run) {
					t.Errorf("example/adoption/README.md does not print %q", run)
				}
			}
			for _, want := range []string{"[" + p.name + "]("} {
				if !strings.Contains(index, want) {
					t.Errorf("docs/adoption/README.md is missing the %s link", p.name)
				}
			}
			if !strings.Contains(exampleIndex, "`"+p.name+"/`") {
				t.Errorf("example/adoption/README.md is missing the %s row", p.name)
			}
		})
	}

	for _, want := range []string{
		"5 个舰队项目",
		"P50 升级跟踪",
		"v050-upgrade-plan.md",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("docs/adoption/README.md is missing %q", want)
		}
	}
}

// TestAdoptionDocsMatchDownstreamState pins the facts re-checked by the P49
// integrator walkthrough. These are claims about the five projects that a
// tracekit-only CI cannot re-derive, so they are asserted here: changing a
// downstream dependency or wiring event means updating the guide (and this
// list) in the same change.
func TestAdoptionDocsMatchDownstreamState(t *testing.T) {
	cases := []struct {
		file string
		want []string
		deny []string
	}{
		{
			file: "docs/adoption/tun-cake.md",
			want: []string{"**v0.3.0**", "third_party/tracekit", "已合入 main"},
			deny: []string{"实际是 **v0.1.0**"},
		},
		{
			file: "docs/adoption/agent-runtime.md",
			want: []string{
				"github.com/medivhc/tracekit",
				"`process.stop` 已接线",
				"require medivhc/tracekit v0.5.0",
				"没有 `AGENT_RUNTIME_TRACE*` 回退",
			},
			deny: []string{
				"同时接受 `AGENT_RUNTIME_TRACE*` 作为回退",
				"replace medivhc/tracekit => ../tracekit",
				"`process.stop` 尚未接线",
				"只写 `process.start`",
				"当前没有\n   `process.stop`",
			},
		},
		{
			file: "docs/adoption/platoon.md",
			want: []string{"<record-dir>/trace/", "已合入 main"},
		},
		{
			file: "docs/adoption/fwdstack.md",
			want: []string{"v0.1.0", "runDataplane", "trace: true", "已合入 main"},
			deny: []string{
				"没有接数据面 tracer",
				"只做配置校验，不调用",
				"仍是配置工具",
			},
		},
		{
			file: "docs/adoption/certwarden.md",
			want: []string{"v0.1.0", "已合入 main"},
		},
		{
			file: "docs/integration-guide-v2.md",
			want: []string{"均已合入各自 main", "github.com/medivhc/tracekit", "runDataplane"},
			deny: []string{
				"未合入 main",
				"依赖仍为 `replace ../tracekit`",
				"CLI 未初始化 tracer",
				"只做配置校验，没有初始化 tracer",
				"依赖 v0.2.0",
			},
		},
		{
			file: "docs/wt-adoption-kit-v2.md",
			want: []string{"tun-cake vendored 0.3.0", "P49 回访"},
			deny: []string{"合并构建事故（下游 P0）"},
		},
		{
			file: "docs/adoption/README.md",
			want: []string{
				"P50 升级跟踪",
				"v050-upgrade-plan.md",
				"`require v0.5.0` + `replace` 到 github",
				"上一轮的 `internal/api` 合并事故已不可复现",
				"T-45 回访",
			},
		},
	}

	for _, c := range cases {
		body := readAdoptionDoc(t, c.file)
		for _, want := range c.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s is missing %q", c.file, want)
			}
		}
		for _, denied := range c.deny {
			if strings.Contains(body, denied) {
				t.Errorf("%s still contains stale %q", c.file, denied)
			}
		}
	}

	// The example source must not advertise an env prefix the project does not
	// read; the guide snippet is byte-compared against this file elsewhere.
	src := readAdoptionDoc(t, "example/adoption/agent-runtime/main.go")
	if strings.Contains(src, "AGENT_RUNTIME_TRACE") {
		t.Error("example/adoption/agent-runtime/main.go advertises AGENT_RUNTIME_TRACE*")
	}
}

// TestUpgradePlanCoversAllProjects keeps the v0.5.0 upgrade plan actionable:
// every project has its own anchored section, the index links straight to it,
// and the commands that actually matter (module-path replace, vendored sync,
// the internal/tktext blind spot) stay in the document.
func TestUpgradePlanCoversAllProjects(t *testing.T) {
	const planPath = "docs/adoption/v050-upgrade-plan.md"
	plan := readAdoptionDoc(t, planPath)
	index := readAdoptionDoc(t, "docs/adoption/README.md")

	projects := []string{"platoon", "tun-cake", "agent-runtime", "fwdstack", "certwarden"}
	for _, name := range projects {
		anchor := `<a id="` + name + `"></a>`
		if !strings.Contains(plan, anchor) {
			t.Errorf("%s has no %s anchor", planPath, anchor)
		}
		link := "[v0.5.0 步骤](v050-upgrade-plan.md#" + name + ")"
		if !strings.Contains(index, link) {
			t.Errorf("docs/adoption/README.md has no upgrade link %q", link)
		}
	}

	for _, want := range []string{
		"2b84863",                          // tag commit the plan is written against
		"go mod download medivhc/tracekit", // go.sum after a require bump
		"replace medivhc/tracekit => github.com/medivhc/tracekit v0.5.0",
		"internal/tktext", // v0.5.0 import that the old vendor script misses
		"VENDORED.md",     // platoon vendored metadata
		"NDJSON schema 仍是 `v:1`",
	} {
		if !strings.Contains(plan, want) {
			t.Errorf("%s is missing %q", planPath, want)
		}
	}

	// The plan must not claim the downstream repos are already upgraded.
	for _, stale := range []string{"五仓已完成升级", "已升级到 v0.5.0"} {
		if strings.Contains(plan, stale) {
			t.Errorf("%s claims %q", planPath, stale)
		}
	}
}
