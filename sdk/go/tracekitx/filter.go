package tracekitx

import (
	"fmt"
	"os"

	"medivhc/tracekit"
)

// withDefaultDir fills an empty filter with the runtime's segment directory,
// matching tracekit.Tracer.Query.
func (r *Runtime) withDefaultDir(f tracekit.QueryFilter) tracekit.QueryFilter {
	if f.Dir == "" && len(f.Files) == 0 {
		f.Dir = r.Dir()
	}
	return f
}

// resolveFilter applies the SDK's read-side conventions: when Dir names a
// single *.ndjson file it fails with a hint to use Files (the core glob would
// return zero events with no explanation), then an empty filter falls back to
// the runtime's segment directory. op names the calling operation so query,
// export and index-check errors keep their stable prefixes.
func (r *Runtime) resolveFilter(f tracekit.QueryFilter, op string) (tracekit.QueryFilter, error) {
	if f.Dir != "" {
		if info, err := os.Stat(f.Dir); err == nil && !info.IsDir() {
			return f, fmt.Errorf("tracekitx: %s: dir %q is a file; use Files for a single segment", op, f.Dir)
		}
	}
	return r.withDefaultDir(f), nil
}
