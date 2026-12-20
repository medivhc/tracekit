package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"medivhc/tracekit/bridge"
)

// pruneCLIFixture builds a database with three events over two segments:
// seg-1 (ts 1000, 2000) and seg-2 (ts 3000).
func pruneCLIFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeSeg(t, dir, "seg-1.ndjson",
		testLine(1000, "info", "a.old", `"dur":1`, 1, 2),
		testLine(2000, "info", "a.mid", `"dur":1`, 1, 3),
	)
	writeSeg(t, dir, "seg-2.ndjson",
		testLine(3000, "info", "a.new", `"dur":1`, 1, 4),
	)
	db := filepath.Join(dir, "trace.db")
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"sync", "--db", db, "--dir", dir, "--quiet"}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync: %v (%s)", err, errOut.String())
	}
	return db
}

// bridgeEventNames returns the event names the CLI would print for the whole
// database, so prune assertions check observable output.
func bridgeEventNames(t *testing.T, db string) []string {
	t.Helper()
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"query", "--db", db}, &out, &errOut); err != nil {
		t.Fatalf("bridge query: %v (%s)", err, errOut.String())
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var payload struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			t.Fatalf("decode query line %q: %v", line, err)
		}
		names = append(names, payload.Event)
	}
	return names
}

// TestBridgePruneDeletesOldEvents drives the documented retention step through
// the CLI and then verifies the surviving rows and the re-sync behavior.
func TestBridgePruneDeletesOldEvents(t *testing.T) {
	db := pruneCLIFixture(t)

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"prune", "--db", db, "--before", "1970-01-01T00:00:00.000002Z"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "events\tdeleted 1 of 3 (remaining 2)") {
		t.Fatalf("prune output missing counters:\n%s", out.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 2 || got[0] != "a.mid" || got[1] != "a.new" {
		t.Fatalf("remaining events = %v, want [a.mid a.new]", got)
	}

	// Re-syncing the still-present segments must not bring the pruned row back:
	// ingest_state offsets survive a prune.
	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"sync", "--db", db, "--dir", filepath.Dir(db), "--quiet"}, &out, &errOut); err != nil {
		t.Fatalf("bridge sync after prune: %v (%s)", err, errOut.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 2 {
		t.Fatalf("re-sync resurrected pruned rows: %v", got)
	}
}

// TestBridgePruneDryRunAndJSON proves --dry-run is non-destructive and that
// --json reports the same counters a real run would.
func TestBridgePruneDryRunAndJSON(t *testing.T) {
	db := pruneCLIFixture(t)

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"prune", "--db", db, "--before", "1970-01-01T00:00:00.0000025Z", "--dry-run", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --dry-run: %v (%s)", err, errOut.String())
	}
	var dry struct {
		EventsDeleted int64 `json:"EventsDeleted"`
		EventsBefore  int64 `json:"EventsBefore"`
		EventsAfter   int64 `json:"EventsAfter"`
		DryRun        bool  `json:"DryRun"`
		BeforeNS      int64 `json:"before_ns"`
	}
	if err := json.Unmarshal(out.Bytes(), &dry); err != nil {
		t.Fatalf("decode prune JSON: %v\n%s", err, out.String())
	}
	if !dry.DryRun || dry.EventsDeleted != 2 || dry.EventsBefore != 3 || dry.EventsAfter != 1 {
		t.Fatalf("dry run JSON = %+v", dry)
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("--dry-run deleted rows: %v", got)
	}

	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"prune", "--db", db, "--before", "1970-01-01T00:00:00.0000025Z", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --json: %v (%s)", err, errOut.String())
	}
	var real struct {
		EventsDeleted int64 `json:"EventsDeleted"`
		EventsBefore  int64 `json:"EventsBefore"`
		EventsAfter   int64 `json:"EventsAfter"`
		DryRun        bool  `json:"DryRun"`
	}
	if err := json.Unmarshal(out.Bytes(), &real); err != nil {
		t.Fatalf("decode prune JSON: %v\n%s", err, out.String())
	}
	if real.DryRun || real.EventsDeleted != dry.EventsDeleted ||
		real.EventsBefore != dry.EventsBefore || real.EventsAfter != dry.EventsAfter {
		t.Fatalf("real run %+v != dry run %+v", real, dry)
	}
}

// TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied pins the T-65 fix
// at the CLI boundary: when --drop-empty-sources is combined with an event
// delete, the dry-run prediction must include the sources emptied by this
// pass, and the real run must report the same counters.
func TestBridgePruneDryRunDropEmptySourcesCountsNewlyEmptied(t *testing.T) {
	db := pruneCLIFixture(t)
	before := "1970-01-01T00:00:00.0000025Z"

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"prune", "--db", db, "--before", before,
		"--drop-empty-sources", "--dry-run", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --dry-run: %v (%s)", err, errOut.String())
	}
	type pruneJSON struct {
		EventsDeleted  int64 `json:"EventsDeleted"`
		SourcesDeleted int64 `json:"SourcesDeleted"`
		EventsBefore   int64 `json:"EventsBefore"`
		EventsAfter    int64 `json:"EventsAfter"`
		SourcesBefore  int64 `json:"SourcesBefore"`
		SourcesAfter   int64 `json:"SourcesAfter"`
		DryRun         bool  `json:"DryRun"`
	}
	var dry pruneJSON
	if err := json.Unmarshal(out.Bytes(), &dry); err != nil {
		t.Fatalf("decode dry-run JSON: %v\n%s", err, out.String())
	}
	if !dry.DryRun || dry.EventsDeleted != 2 || dry.EventsBefore != 3 ||
		dry.EventsAfter != 1 || dry.SourcesDeleted != 1 ||
		dry.SourcesBefore != 2 || dry.SourcesAfter != 1 {
		t.Fatalf("dry-run JSON = %+v, want 2 events and 1 source deleted", dry)
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("--dry-run removed events: %v", got)
	}
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	sources, err := store.Sources()
	store.Close()
	if err != nil || len(sources) != 2 {
		t.Fatalf("--dry-run changed ingest_state: sources=%v err=%v", sources, err)
	}

	// Text output uses the same predicted counters.
	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"prune", "--db", db, "--before", before,
		"--drop-empty-sources", "--dry-run"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --dry-run text: %v (%s)", err, errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "events\twould delete 2 of 3 (remaining 1)") ||
		!strings.Contains(text, "ingest_state\twould delete 1 of 2 (remaining 1)") ||
		!strings.Contains(text, "dry_run\ttrue") {
		t.Fatalf("dry-run text output:\n%s", text)
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("text --dry-run removed events: %v", got)
	}

	// The real run must report the same counters and actually drop seg-1.
	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"prune", "--db", db, "--before", before,
		"--drop-empty-sources", "--json"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune real: %v (%s)", err, errOut.String())
	}
	var real pruneJSON
	if err := json.Unmarshal(out.Bytes(), &real); err != nil {
		t.Fatalf("decode real JSON: %v\n%s", err, out.String())
	}
	if real.DryRun || real.EventsDeleted != dry.EventsDeleted ||
		real.EventsBefore != dry.EventsBefore || real.EventsAfter != dry.EventsAfter ||
		real.SourcesDeleted != dry.SourcesDeleted ||
		real.SourcesBefore != dry.SourcesBefore || real.SourcesAfter != dry.SourcesAfter {
		t.Fatalf("real run %+v != dry run %+v", real, dry)
	}
	if got, want := bridgeEventNames(t, db), []string{"a.new"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("remaining events = %v, want %v", got, want)
	}
	store, err = bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open after prune: %v", err)
	}
	defer store.Close()
	sources, err = store.Sources()
	if err != nil || len(sources) != 1 {
		t.Fatalf("sources after real prune = %v (err=%v), want 1", sources, err)
	}
}

// TestBridgePruneSourceDropEmptyAndVacuum covers the per-segment cleanup and
// the ingest_state cleanup documented in p5-bridge §7.
func TestBridgePruneSourceDropEmptyAndVacuum(t *testing.T) {
	db := pruneCLIFixture(t)

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"prune", "--db", db, "--before", "9999"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune: %v (%s)", err, errOut.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 0 {
		t.Fatalf("events remain: %v", got)
	}
	store, err := bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open: %v", err)
	}
	sources, err := store.Sources()
	store.Close()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("plain prune dropped ingest_state: %+v", sources)
	}

	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"prune", "--db", db, "--drop-empty-sources", "--vacuum"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --drop-empty-sources: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "ingest_state\tdeleted 2 of 2 (remaining 0)") {
		t.Fatalf("drop-empty output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "vacuum\tdone") {
		t.Fatalf("vacuum not reported:\n%s", out.String())
	}
	store, err = bridge.Open(db)
	if err != nil {
		t.Fatalf("bridge.Open after vacuum: %v", err)
	}
	defer store.Close()
	sources, err = store.Sources()
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 0 {
		t.Fatalf("ingest_state still has %d rows", len(sources))
	}
}

// TestBridgePruneValidationFailsBeforeOpening proves every flag error is
// reported without creating a database at a typo'd path.
func TestBridgePruneValidationFailsBeforeOpening(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist.db")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing db", []string{"prune", "--before", "1"}, "--db is required"},
		{"no criteria", []string{"prune", "--db", missing}, "provide --before TIME"},
		{"before and keep", []string{"prune", "--db", missing, "--before", "1970-01-01T00:00:00Z", "--keep", "1h"},
			"--before cannot be combined with --keep"},
		{"bad before", []string{"prune", "--db", missing, "--before", "not-a-time"}, "--before"},
		{"bad keep", []string{"prune", "--db", missing, "--keep", "nope"}, "--keep"},
		{"unknown source", []string{"prune", "--db", missing, "--source", "x.ndjson"}, "does not exist"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := runBridge(tc.args, &out, &errOut)
			if err == nil {
				t.Fatalf("runBridge(%v) succeeded, want an error", tc.args)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want empty on a validation error", out.String())
			}
		})
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("validation created %s", missing)
	}
}

// TestTopLevelUsageListsPrune keeps the top-level usage line in sync with the
// subcommands runBridge actually dispatches. It drifted once already: prune
// worked but `tracekit help` still advertised only sync|query|stats|info.
func TestTopLevelUsageListsPrune(t *testing.T) {
	var buf bytes.Buffer
	usage(&buf)
	text := buf.String()
	if !strings.Contains(text, "tracekit bridge sync|query|stats|prune|info") {
		t.Fatalf("top-level usage does not list prune:\n%s", text)
	}

	// The missing-subcommand error must name the same set.
	var out, errOut bytes.Buffer
	err := runBridge(nil, &out, &errOut)
	if err == nil {
		t.Fatal("runBridge(nil) succeeded, want a missing-subcommand error")
	}
	if !strings.Contains(err.Error(), "sync|query|stats|prune|info") {
		t.Fatalf("missing-subcommand error does not list prune: %v", err)
	}
}

// TestBridgePruneUnknownSourceChangesNothing proves a typo'd --source fails on
// an existing database too (not just on a missing one) and leaves every row in
// place, so an operator cannot mistake "deleted 0" for success.
func TestBridgePruneUnknownSourceChangesNothing(t *testing.T) {
	db := pruneCLIFixture(t)

	var out, errOut bytes.Buffer
	err := runBridge([]string{"prune", "--db", db, "--source", "/typo.ndjson"}, &out, &errOut)
	if err == nil {
		t.Fatal("prune with an unknown --source succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "unknown source") {
		t.Fatalf("error = %q, want it to name the unknown source", err)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want empty on a validation error", out.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("unknown-source prune changed rows: %v", got)
	}
}

// TestBridgePruneHelpListsSubcommand keeps the usage text honest.
func TestBridgePruneHelpListsSubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runBridge([]string{"help"}, &out, &errOut); err != nil {
		t.Fatalf("bridge help: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "bridge prune --db FILE --before TIME") {
		t.Fatalf("bridge help does not document prune:\n%s", text)
	}
	if !strings.Contains(text, "prune applies the documented retention policy") {
		t.Fatalf("bridge help does not explain prune:\n%s", text)
	}
}

// TestBridgePruneEpochBeforeIsARealBound pins the CLI half of the zero-value
// trap: `--before 1970-01-01T00:00:00Z` must delete nothing, not silently turn
// into "no time bound" and empty the named source.
func TestBridgePruneEpochBeforeIsARealBound(t *testing.T) {
	db := pruneCLIFixture(t)

	var out, errOut bytes.Buffer
	if err := runBridge([]string{"prune", "--db", db, "--before", "1970-01-01T00:00:00Z"}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "events\tdeleted 0 of 3 (remaining 3)") {
		t.Fatalf("epoch bound output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "before\t1970-01-01T00:00:00Z") {
		t.Fatalf("epoch bound not echoed:\n%s", out.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("epoch bound deleted rows: %v", got)
	}

	// Combined with --source it must still delete nothing; before the fix this
	// dropped every row of the named segment.
	out.Reset()
	errOut.Reset()
	if err := runBridge([]string{"prune", "--db", db, "--before", "1970-01-01T00:00:00Z",
		"--source", filepath.Join(filepath.Dir(db), "seg-1.ndjson")}, &out, &errOut); err != nil {
		t.Fatalf("bridge prune --source: %v (%s)", err, errOut.String())
	}
	if got := bridgeEventNames(t, db); len(got) != 3 {
		t.Fatalf("epoch bound + source deleted rows: %v", got)
	}
}
