package tracekitx

import (
	"fmt"
	"os"

	"medivhc/tracekit"
)

// checkFilterDir rejects a QueryFilter.Dir that names a single segment file.
// QueryFilter.Dir means a segment directory; passing one *.ndjson file used to
// glob "<file>/*.ndjson" and return zero events with no explanation, so every
// read-side entry point points the caller at Files instead. op names the
// operation in the error prefix ("query", "export", "check index").
func checkFilterDir(op string, f tracekit.QueryFilter) error {
	if f.Dir == "" {
		return nil
	}
	if info, err := os.Stat(f.Dir); err == nil && !info.IsDir() {
		return fmt.Errorf("tracekitx: %s: dir %q is a file; use Files for a single segment", op, f.Dir)
	}
	return nil
}

// withDefaultDir applies the runtime's segment directory when the filter names
// no files or directory, mirroring Runtime.Query. A nil runtime yields "".
func (r *Runtime) withDefaultDir(f tracekit.QueryFilter) tracekit.QueryFilter {
	if f.Dir == "" && len(f.Files) == 0 {
		f.Dir = r.Dir()
	}
	return f
}
