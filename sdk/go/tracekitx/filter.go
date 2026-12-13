package tracekitx

import (
	"fmt"
	"os"

	"medivhc/tracekit"
)

// defaultFilter fills in the runtime's segment directory when the filter names
// neither a directory nor explicit files. It is the one place that implements
// the "empty filter means this runtime's segments" rule shared by Query,
// Aggregate, BuildIndex, Export and CheckIndex.
func (r *Runtime) defaultFilter(f tracekit.QueryFilter) tracekit.QueryFilter {
	if f.Dir == "" && len(f.Files) == 0 {
		f.Dir = r.Dir()
	}
	return f
}

// resolveFilter applies defaultFilter and rejects a Dir that names a single
// *.ndjson file. QueryFilter.Dir means a segment directory; passing a file used
// to glob "<file>/*.ndjson" and silently return zero events, so every read path
// shares the same hint.
//
// op names the calling operation ("query", "export", "check index") and keeps
// the stable per-operation error prefix documented on Query and CheckIndex. The
// returned filter is unchanged when the guard fires; callers discard it.
func (r *Runtime) resolveFilter(f tracekit.QueryFilter, op string) (tracekit.QueryFilter, error) {
	if f.Dir != "" {
		if info, err := os.Stat(f.Dir); err == nil && !info.IsDir() {
			return f, fmt.Errorf("tracekitx: %s: dir %q is a file; use Files for a single segment", op, f.Dir)
		}
	}
	return r.defaultFilter(f), nil
}
