package tracekitx

import (
	"fmt"
	"os"

	"medivhc/tracekit"
)

// checkFilterDir rejects f.Dir when it names a file instead of a segment
// directory. op names the SDK entry point so the message keeps its stable
// "tracekitx: <op>:" prefix. A missing directory is not an error: Query treats
// it as "no segments yet" unless the caller sets QueryFilter.RequireDir.
func checkFilterDir(f tracekit.QueryFilter, op string) error {
	if f.Dir == "" {
		return nil
	}
	if info, err := os.Stat(f.Dir); err == nil && !info.IsDir() {
		return fmt.Errorf("tracekitx: %s: dir %q is a file; use Files for a single segment", op, f.Dir)
	}
	return nil
}

// defaultFilterDir fills an empty Dir/Files selection with the runtime's
// segment directory, matching Query's default. A Files-only filter is left
// untouched, so an explicit file list always wins over the runtime directory.
func (r *Runtime) defaultFilterDir(f tracekit.QueryFilter) tracekit.QueryFilter {
	if f.Dir == "" && len(f.Files) == 0 {
		f.Dir = r.Dir()
	}
	return f
}
