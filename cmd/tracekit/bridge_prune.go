package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"medivhc/tracekit/bridge"
)

// runBridgePrune implements `tracekit bridge prune`: the retention step that
// docs/p5-bridge.md §7 previously documented as hand-written SQL. It shares the
// Store.Prune implementation with the Go and Python SDKs, so a CLI prune and an
// SDK prune delete exactly the same rows.
func runBridgePrune(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bridge prune", flag.ContinueOnError)
	fs.SetOutput(stderr)
	db := fs.String("db", "", "SQLite database path (required)")
	before := fs.String("before", "", "delete events older than TIME (RFC3339/date/unix/relative like 720h)")
	keep := fs.String("keep", "", "shorthand for --before now-D (retain the last D)")
	var sources stringList
	fs.Var(&sources, "source", "restrict pruning to this ingested segment (repeatable/comma-separated)")
	dropEmpty := fs.Bool("drop-empty-sources", false, "also delete ingest_state rows whose source has no events left")
	vacuum := fs.Bool("vacuum", false, "VACUUM the database after deleting (returns freed pages to disk)")
	dryRun := fs.Bool("dry-run", false, "report what would be deleted and change nothing")
	asJSON := fs.Bool("json", false, "emit one JSON object")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sources = append(sources, fs.Args()...)
	if *db == "" {
		return errors.New("bridge prune: --db is required")
	}
	if strings.TrimSpace(*before) != "" && strings.TrimSpace(*keep) != "" {
		return errors.New("bridge prune: --before cannot be combined with --keep")
	}

	opts := bridge.PruneOptions{
		Sources:          sources,
		DropEmptySources: *dropEmpty,
		Vacuum:           *vacuum,
		DryRun:           *dryRun,
	}
	var err error
	switch {
	case strings.TrimSpace(*keep) != "":
		// --keep mirrors `tail --last`/`query --last`: it reads the clock once
		// and turns the duration into an absolute bound.
		back, backErr := parseAgo(*keep)
		if backErr != nil {
			return fmt.Errorf("bridge prune: --keep: %w", backErr)
		}
		opts.BeforeNS = time.Now().Add(-back).UnixNano()
		opts.HasBefore = true
	case strings.TrimSpace(*before) != "":
		cut, cutErr := parseCLITime(*before)
		if cutErr != nil {
			return fmt.Errorf("bridge prune: --before: %w", cutErr)
		}
		if cut.IsZero() {
			return errors.New("bridge prune: --before: time must not be empty")
		}
		// An explicit epoch bound is a real bound: it deletes nothing rather
		// than being read as "no time bound".
		opts.BeforeNS = cut.UnixNano()
		opts.HasBefore = true
	}
	if !opts.HasBefore && len(opts.Sources) == 0 && !opts.DropEmptySources {
		return errors.New("bridge prune: provide --before TIME, --keep D, --source SEG, or --drop-empty-sources")
	}
	// Everything above is validated before the database is opened, matching
	// the other bridge subcommands.
	if err := requireBridgeDB("prune", *db); err != nil {
		return err
	}

	store, err := bridge.Open(*db)
	if err != nil {
		return err
	}
	defer store.Close()
	res, err := store.Prune(opts)
	if err != nil {
		return fmt.Errorf("bridge prune: %w", err)
	}

	if *asJSON {
		payload := struct {
			bridge.PruneResult
			BeforeNS int64 `json:"before_ns"`
		}{PruneResult: res, BeforeNS: opts.BeforeNS}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}
	verb := "deleted"
	if res.DryRun {
		verb = "would delete"
	}
	fmt.Fprintf(stdout, "db\t%s\n", *db)
	if opts.HasBefore {
		// nsTime renders 0 as "-" because stats/info use it for "unknown"; a
		// prune bound of 0 is the Unix epoch and must print as such.
		fmt.Fprintf(stdout, "before\t%s\n",
			time.Unix(0, opts.BeforeNS).UTC().Format(time.RFC3339Nano))
	}
	if len(sources) > 0 {
		fmt.Fprintf(stdout, "sources\t%s\n", strings.Join(sources, ","))
	}
	fmt.Fprintf(stdout, "events\t%s %d of %d (remaining %d)\n",
		verb, res.EventsDeleted, res.EventsBefore, res.EventsAfter)
	if *dropEmpty {
		fmt.Fprintf(stdout, "ingest_state\t%s %d of %d (remaining %d)\n",
			verb, res.SourcesDeleted, res.SourcesBefore, res.SourcesAfter)
	}
	if res.DryRun {
		fmt.Fprintln(stdout, "dry_run\ttrue")
		return nil
	}
	if *vacuum {
		fmt.Fprintln(stdout, "vacuum\tdone")
	}
	return nil
}
