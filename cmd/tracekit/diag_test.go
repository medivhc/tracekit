package main

import (
	"strings"
	"testing"
)

func TestQuoteDiagKeepsShortValuesExact(t *testing.T) {
	if got, want := quoteDiag("warn"), `"warn"`; got != want {
		t.Fatalf("quoteDiag(warn) = %s, want %s", got, want)
	}
}

func TestQuoteDiagClipsLongValues(t *testing.T) {
	long := strings.Repeat("g", 4096)
	got := quoteDiag(long)
	if len(got) > maxDiagValueBytes+2 {
		t.Fatalf("quoteDiag is %d bytes, want <= %d", len(got), maxDiagValueBytes+2)
	}
	if !strings.HasSuffix(got, `..."`) {
		t.Fatalf("quoteDiag %q does not mark the cut with ...", got)
	}
}

func TestFilterErrorsBoundLongFlagValues(t *testing.T) {
	long := strings.Repeat("e", 4096)
	cases := []struct {
		name string
		opts filterOptions
	}{
		{name: "event glob", opts: filterOptions{event: long + "["}},
		{name: "level", opts: filterOptions{level: long}},
		{name: "levels", opts: filterOptions{levels: stringList{long}}},
		{name: "last", opts: filterOptions{last: long}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.opts.filter()
			if err == nil {
				t.Fatal("filter accepted an invalid flag value")
			}
			msg := err.Error()
			if len(msg) > 400 {
				t.Fatalf("error is %d bytes, want a bounded message: %q", len(msg), msg)
			}
			if !strings.Contains(msg, "...") {
				t.Fatalf("error %q does not mark the clipped value", msg)
			}
		})
	}
}

func TestAggErrorsBoundLongFlagValues(t *testing.T) {
	long := strings.Repeat("a", 4096)
	if err := validateAgg(long); err == nil {
		t.Fatal("validateAgg accepted an unknown mode")
	} else if msg := err.Error(); len(msg) > 400 || !strings.Contains(msg, "...") {
		t.Fatalf("agg error = %q, want a bounded message with ...", msg)
	}
	if _, err := normalizeGroupBy(long); err == nil {
		t.Fatal("normalizeGroupBy accepted an unknown group")
	} else if msg := err.Error(); len(msg) > 400 || !strings.Contains(msg, "...") {
		t.Fatalf("group-by error = %q, want a bounded message with ...", msg)
	}
}
