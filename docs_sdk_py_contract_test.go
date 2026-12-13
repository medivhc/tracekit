package tracekit_test

import (
	"regexp"
	"strings"
	"testing"
)

// TestDocsPythonContract keeps docs/sdk-py-contract.md honest: every case in
// the matrix must exist in the Python contract test module, and the page must
// stay reachable from the docs index and the Python entry points.
func TestDocsPythonContract(t *testing.T) {
	const docPath = "docs/sdk-py-contract.md"
	doc := readRepoFile(t, docPath)
	py := readRepoFile(t, "sdk/python/tests/test_py_contract.py")

	cases := regexp.MustCompile("`([A-Za-z]+ContractTest\\.test_[a-z0-9_]+)`").
		FindAllStringSubmatch(doc, -1)
	if len(cases) < 8 {
		t.Fatalf("%s documents %d contract cases, want at least 8", docPath, len(cases))
	}
	seen := make(map[string]bool, len(cases))
	for _, match := range cases {
		name := match[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		parts := strings.SplitN(name, ".", 2)
		class, method := parts[0], parts[1]
		if !strings.Contains(py, "class "+class+"(") {
			t.Errorf("%s: class %s is missing from test_py_contract.py", docPath, class)
		}
		if !strings.Contains(py, "def "+method+"(self)") {
			t.Errorf("%s: %s is missing from test_py_contract.py", docPath, name)
		}
	}

	links := map[string]string{
		"docs/index.md":                "](sdk-py-contract.md)",
		"sdk/python/README.md":         "docs/sdk-py-contract.md",
		"docs/api-reference/python.md": "](../sdk-py-contract.md)",
	}
	for name, want := range links {
		if body := readRepoFile(t, name); !strings.Contains(body, want) {
			t.Errorf("%s does not link %s (want %q)", name, docPath, want)
		}
	}
}
