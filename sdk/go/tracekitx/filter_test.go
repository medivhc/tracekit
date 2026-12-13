package tracekitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestDefaultFilterDir(t *testing.T) {
	rt := &Runtime{dir: "/segments"}
	tests := []struct {
		name string
		in   tracekit.QueryFilter
		want string
	}{
		{name: "empty uses runtime dir", in: tracekit.QueryFilter{}, want: "/segments"},
		{name: "explicit dir wins", in: tracekit.QueryFilter{Dir: "/explicit"}, want: "/explicit"},
		{name: "files only leave dir empty", in: tracekit.QueryFilter{Files: []string{"a.ndjson"}}, want: ""},
		{name: "dir and files keep dir", in: tracekit.QueryFilter{Dir: "/explicit", Files: []string{"a.ndjson"}}, want: "/explicit"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := rt.defaultFilterDir(tc.in)
			if got.Dir != tc.want {
				t.Fatalf("defaultFilterDir(%+v).Dir = %q, want %q", tc.in, got.Dir, tc.want)
			}
			if len(got.Files) != len(tc.in.Files) {
				t.Fatalf("defaultFilterDir(%+v).Files = %v, want %v", tc.in, got.Files, tc.in.Files)
			}
		})
	}
}

func TestDefaultFilterDirNilRuntime(t *testing.T) {
	var rt *Runtime
	got := rt.defaultFilterDir(tracekit.QueryFilter{Dir: "/explicit"})
	if got.Dir != "/explicit" {
		t.Fatalf("nil runtime changed explicit Dir to %q", got.Dir)
	}
	if got = rt.defaultFilterDir(tracekit.QueryFilter{}); got.Dir != "" {
		t.Fatalf("nil runtime defaulted Dir to %q, want empty", got.Dir)
	}
}

func TestCheckFilterDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "one.ndjson")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")

	tests := []struct {
		name    string
		filter  tracekit.QueryFilter
		op      string
		wantErr string
	}{
		{name: "empty dir allowed", filter: tracekit.QueryFilter{}, op: "query"},
		{name: "directory allowed", filter: tracekit.QueryFilter{Dir: dir}, op: "query"},
		{name: "missing directory allowed", filter: tracekit.QueryFilter{Dir: missing}, op: "query"},
		{
			name:    "file rejected",
			filter:  tracekit.QueryFilter{Dir: file},
			op:      "export",
			wantErr: "tracekitx: export: dir " + `"` + file + `"` + " is a file; use Files for a single segment",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkFilterDir(tc.filter, tc.op)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("checkFilterDir(%+v, %q) = %v, want nil", tc.filter, tc.op, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("checkFilterDir(%+v, %q) = nil, want error", tc.filter, tc.op)
			}
			if err.Error() != tc.wantErr {
				t.Fatalf("error = %q, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestFilterHelpersKeepEntryPointPrefixes(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "one.ndjson")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := Init(Config{Dir: dir, Service: "filters"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer rt.Close()

	if _, err := rt.Query(tracekit.QueryFilter{Dir: file}); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: query:") {
		t.Fatalf("Query file-as-dir error = %v, want tracekitx: query: prefix", err)
	}
	if _, err := rt.Export(&strings.Builder{}, tracekit.QueryFilter{Dir: file}, ExportOptions{}); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: export:") {
		t.Fatalf("Export file-as-dir error = %v, want tracekitx: export: prefix", err)
	}
	if _, err := rt.CheckIndex(nil, tracekit.QueryFilter{Dir: file}); err == nil ||
		!strings.HasPrefix(err.Error(), "tracekitx: check index:") {
		t.Fatalf("CheckIndex file-as-dir error = %v, want tracekitx: check index: prefix", err)
	}
}
