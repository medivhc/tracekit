package main

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"medivhc/tracekit"
)

// filterOptions holds the selection flags shared by stats and tail. query has
// its own (slightly older) flag wiring; both produce a tracekit.QueryFilter.
type filterOptions struct {
	dir    string
	files  stringList
	trace  string
	span   string
	parent string
	event  string
	kvs    stringList
	since  string
	until  string
	level  string
}

func addSourceFlags(fs *flag.FlagSet, o *filterOptions) {
	fs.StringVar(&o.dir, "dir", "", "segment directory")
	fs.Var(&o.files, "file", "segment file or directory (repeatable/comma-separated)")
}

func addFilterFlags(fs *flag.FlagSet, o *filterOptions) {
	fs.StringVar(&o.trace, "trace", "", "trace id (decimal or 0x hex)")
	fs.StringVar(&o.span, "span", "", "span id")
	fs.StringVar(&o.parent, "parent", "", "parent span id")
	fs.StringVar(&o.event, "event", "", "event name or glob")
	fs.Var(&o.kvs, "kv", "kv filter key=value (repeatable)")
	fs.StringVar(&o.since, "since", "", "lower time bound (RFC3339/date/unix)")
	fs.StringVar(&o.until, "until", "", "upper time bound")
	fs.StringVar(&o.level, "level", "", "minimum level")
}

func (o *filterOptions) queryFilter() (tracekit.QueryFilter, error) {
	f := tracekit.QueryFilter{
		Dir:   o.dir,
		Files: o.files,
		Event: o.event,
	}
	var err error
	if f.Trace, err = optionalID(o.trace); err != nil {
		return f, fmt.Errorf("--trace: %w", err)
	}
	if f.Span, err = optionalID(o.span); err != nil {
		return f, fmt.Errorf("--span: %w", err)
	}
	if f.Parent, err = optionalID(o.parent); err != nil {
		return f, fmt.Errorf("--parent: %w", err)
	}
	if f.Since, err = tracekit.ParseTime(o.since); err != nil {
		return f, fmt.Errorf("--since: %w", err)
	}
	if f.Until, err = tracekit.ParseTime(o.until); err != nil {
		return f, fmt.Errorf("--until: %w", err)
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && f.Since.After(f.Until) {
		return f, errors.New("--since is after --until")
	}
	if o.level != "" {
		lvl, ok := tracekit.ParseLevel(strings.ToLower(o.level))
		if !ok {
			return f, fmt.Errorf("unknown level %q", o.level)
		}
		f.MinLevel = &lvl
	}
	for _, kv := range o.kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return f, fmt.Errorf("invalid --kv %q (want key=value)", kv)
		}
		f.KV = append(f.KV, tracekit.KVFilter{Key: k, Value: v})
	}
	if f.Dir == "" && len(f.Files) == 0 {
		return f, errors.New("provide --dir or at least one --file")
	}
	return f, nil
}
