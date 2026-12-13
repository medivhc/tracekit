package tracekit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// apiReferencePages pins the split of the API reference and the key symbols
// each page promises. The index reachability test already keeps the files
// linked; this test catches a page that silently loses a whole surface.
var apiReferencePages = []struct {
	file     string
	title    string
	symbols  []string
	headings []string
}{
	{
		file:     "docs/api-reference.md",
		title:    "# tracekit API 参考",
		symbols:  []string{"api-reference/core.md", "api-reference/go-sdk.md", "api-reference/python.md", "api-reference/cli.md", "query-examples.md"},
		headings: []string{"## 按任务选页", "## 版本与兼容", "## 验证"},
	},
	{
		file:     "docs/api-reference/core.md",
		title:    "# 核心 Go 包 API 参考",
		symbols:  []string{"func Init(Config)", "func Query(QueryFilter)", "`QueryFilter`", "`Sink`", "ErrClosed", "BuildSegmentIndex", "ExportFile", "NewEventEncoder", "ScanWithStats", "EncodedKVBytes"},
		headings: []string{"## 1. 生命周期与包级入口", "## 4. 查询 API", "### 4.1 段级索引", "### 4.2 流式批量导出", "## 5. 存储后端"},
	},
	{
		file:     "docs/api-reference/go-sdk.md",
		title:    "# Go embed SDK `tracekitx` API 参考",
		symbols:  []string{"func InitFromEnv", "func New", "Runtime", "Middleware", "CERTWARDEN_TRACE_DIR", "BuildIndex", "LoadIndex", "CheckIndex", "ExportFile"},
		headings: []string{"## 2. `Config`", "## 3. `Runtime` 方法", "### 3.5 段索引与批量导出", "## 4. 环境变量"},
	},
	{
		file:     "docs/api-reference/python.md",
		title:    "# Python SDK `tracekit_embed` API 参考",
		symbols:  []string{"`Tracer`", "`Reader`", "QueryFilter", "AggResult", "TracekitError", "IndexCheck", "Reader.check_index"},
		headings: []string{"## 2. 写入端", "## 3. 读取端", "### 3.4 段级索引与流式导出", "## 5. 异常"},
	},
	{
		file:     "docs/api-reference/cli.md",
		title:    "# tracekit CLI API 参考",
		symbols:  []string{"tracekit query", "tracekit bridge", "--group-by", "--format", "退出码"},
		headings: []string{"## 1. 选择参数", "## 2. `query`", "## 5. `bridge`"},
	},
}

// TestDocsAPIReferenceSurfaces keeps the four reference pages and their hub
// from drifting apart: the hub must link every page, and each page keeps its
// top-level sections and the symbols readers look up.
func TestDocsAPIReferenceSurfaces(t *testing.T) {
	root := repoRoot(t)
	for _, page := range apiReferencePages {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(page.file)))
		if err != nil {
			t.Fatalf("read %s: %v", page.file, err)
		}
		text := string(body)
		if !strings.HasPrefix(text, page.title) {
			t.Errorf("%s does not start with %q", page.file, page.title)
		}
		for _, sym := range page.symbols {
			if !strings.Contains(text, sym) {
				t.Errorf("%s does not mention %q", page.file, sym)
			}
		}
		for _, heading := range page.headings {
			if !strings.Contains(text, heading) {
				t.Errorf("%s is missing heading %q", page.file, heading)
			}
		}
	}
}

// TestDocsQueryExamplesIndex pins the task-oriented query index and the
// authoritative pages it points at, so the examples do not become an
// unreachable side document.
func TestDocsQueryExamplesIndex(t *testing.T) {
	root := repoRoot(t)
	const rel = "docs/query-examples.md"
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	text := string(body)
	for _, want := range []string{
		"# 查询示例索引",
		"go run ./example/demo/seed",
		"](query-cli-guide.md)",
		"](aggregation-export-tutorial.md)",
		"](../example/demo/README.md)",
		"](../example/query-agg/README.md)",
		"](api-reference/cli.md)",
		"](index.md)",
		"## 2. 过滤",
		"## 4. 聚合",
		"## 8. 可运行示例与教程",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%s is missing %q", rel, want)
		}
	}

	index, err := os.ReadFile(filepath.Join(root, "docs", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"](api-reference.md)", "](query-examples.md)"} {
		if !strings.Contains(string(index), want) {
			t.Errorf("docs/index.md is missing %q", want)
		}
	}
}
