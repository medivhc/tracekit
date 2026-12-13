package tracekit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

// TestInitErrorsNameFieldValueAndDefault pins the DX contract: invalid sizes
// are rejected before any filesystem work, and the message names the field,
// the actual value and the default selected by zero.
func TestInitErrorsNameFieldValueAndDefault(t *testing.T) {
	cases := []struct {
		name string
		cfg  tracekit.Config
		want []string
	}{
		{
			name: "capacity",
			cfg:  tracekit.Config{Capacity: -1},
			want: []string{"tracekit: init:", "capacity must be >= 0, got -1", "65536-event default"},
		},
		{
			name: "segment bytes",
			cfg:  tracekit.Config{SegmentBytes: -2},
			want: []string{"tracekit: init:", "segment bytes must be >= 0, got -2", "8388608-byte default"},
		},
		{
			name: "flush interval",
			cfg:  tracekit.Config{FlushInterval: -3},
			want: []string{"tracekit: init:", "flush interval must be >= 0", "100ms default"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tracekit.Init(tc.cfg); err == nil {
				t.Fatal("Init accepted an invalid negative size")
			} else {
				for _, want := range tc.want {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("Init error = %q, want substring %q", err, want)
					}
				}
			}
		})
	}
}

// TestInitDirFileErrorNamesPath keeps the documented suggestion from the
// adoption audit: pointing Dir at a single segment must name that path instead
// of surfacing a bare "not a directory".
func TestInitDirFileErrorNamesPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.ndjson")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := tracekit.Init(tracekit.Config{Dir: path})
	if err == nil {
		t.Fatal("Init accepted a file as Config.Dir")
	}
	for _, want := range []string{"tracekit: create segment dir", path} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Init error = %q, want substring %q", err, want)
		}
	}
}

// TestParseErrorsNameInputAndFormat pins the actionable parse errors used by
// the CLI and by config readers.
func TestParseErrorsNameInputAndFormat(t *testing.T) {
	if _, err := tracekit.ParseID("zz"); err == nil {
		t.Fatal("ParseID accepted a non-numeric id")
	} else {
		for _, want := range []string{"tracekit: parse id", `"zz"`, "0x-prefixed hex"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("ParseID error = %q, want substring %q", err, want)
			}
		}
	}
	if _, err := tracekit.ParseTime("tomorrow"); err == nil {
		t.Fatal("ParseTime accepted a non-time string")
	} else {
		for _, want := range []string{"tracekit: parse time", `"tomorrow"`, "RFC3339"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("ParseTime error = %q, want substring %q", err, want)
			}
		}
	}
}
