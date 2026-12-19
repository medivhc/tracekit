package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/agg"
	"medivhc/tracekit/internal/tktext"
	"medivhc/tracekit/internal/tkwire"
)

const (
	textTimeLayout = "2006-01-02T15:04:05.000Z"
	textKVIndent   = "    "
	textKVWidth    = 100

	// table columns reuse the text timestamp; ids are 0x + up to 16 hex
	// digits. Event names are not truncated: a long name simply pushes the
	// trailing columns right, exactly like --format text.
	tableTimeWidth  = len(textTimeLayout)
	tableLevelWidth = 5
	tableEventWidth = 30
	tableIDWidth    = 18
)

// normalizeQueryFormat validates and canonicalizes the event output formats
// shared by "tracekit query" and "tracekit bridge query". tail supports a
// streaming subset with a raw default, so it keeps its own normalizer.
func normalizeQueryFormat(raw string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(raw))
	switch format {
	case "jsonl", "ndjson", "json":
		return "jsonl", nil
	case "json-array", "array", "json-arr":
		return "json-array", nil
	case "csv", "text", "table", "logfmt":
		return format, nil
	default:
		return "", fmt.Errorf(`--format: unknown %s (want "jsonl", "json-array", "csv", "text", "table", or "logfmt")`, quoteDiag(raw))
	}
}

// writeEventText renders one event for humans: a fixed-width header followed
// by an indented, sorted key=value block. Values are quoted only when the raw
// form would be ambiguous.
func writeEventText(w io.Writer, ev *tracekit.Event) error {
	ts := time.Unix(0, ev.TimeNS).UTC().Format(textTimeLayout)
	level := strings.ToUpper(ev.Level.String())
	if _, err := fmt.Fprintf(w, "%s  %-5s  %-30s  trace=%s span=%s",
		ts, level, ev.Name, tkwire.FormatID(ev.TraceID), tkwire.FormatID(ev.SpanID)); err != nil {
		return err
	}
	if ev.ParentID != 0 {
		if _, err := fmt.Fprintf(w, " parent=%s", tkwire.FormatID(ev.ParentID)); err != nil {
			return err
		}
	}
	if ev.Truncated {
		if _, err := io.WriteString(w, " truncated=true"); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, "\n"); err != nil {
		return err
	}
	tokens := sortedKVTokens(ev.KV)
	if len(tokens) == 0 {
		return nil
	}
	cur := textKVIndent
	for i, tok := range tokens {
		sep := ""
		if i > 0 && len(cur) > len(textKVIndent) {
			sep = " "
		}
		if i > 0 && len(cur)+len(sep)+len(tok) > textKVWidth {
			if _, err := io.WriteString(w, cur+"\n"); err != nil {
				return err
			}
			cur, sep = textKVIndent, ""
		}
		cur += sep + tok
	}
	_, err := io.WriteString(w, cur+"\n")
	return err
}

// writeEventTableHeader prints the fixed table schema. Table output is
// streaming: rows are aligned with constant-width columns, so memory stays
// constant even for large result sets.
func writeEventTableHeader(w io.Writer) error {
	line := fmt.Sprintf("%-*s  %-*s  %-*s  %-*s  %-*s  %-*s  %s",
		tableTimeWidth, "TIME",
		tableLevelWidth, "LEVEL",
		tableEventWidth, "EVENT",
		tableIDWidth, "TRACE",
		tableIDWidth, "SPAN",
		tableIDWidth, "PARENT",
		"KV")
	_, err := io.WriteString(w, strings.TrimRight(line, " ")+"\n")
	return err
}

// writeEventTable renders one event as a row. The KV column is a compact,
// sorted key=value list so arbitrary fields stay visible without buffering
// the whole result to discover a column set.
func writeEventTable(w io.Writer, ev *tracekit.Event) error {
	parent := ""
	if ev.ParentID != 0 {
		parent = tkwire.FormatID(ev.ParentID)
	}
	line := fmt.Sprintf("%s  %-*s  %-*s  %-*s  %-*s  %-*s  %s",
		time.Unix(0, ev.TimeNS).UTC().Format(textTimeLayout),
		tableLevelWidth, strings.ToUpper(ev.Level.String()),
		tableEventWidth, ev.Name,
		tableIDWidth, tkwire.FormatID(ev.TraceID),
		tableIDWidth, tkwire.FormatID(ev.SpanID),
		tableIDWidth, parent,
		strings.Join(sortedKVTokens(ev.KV), " "))
	_, err := io.WriteString(w, strings.TrimRight(line, " ")+"\n")
	return err
}

// sortedKVTokens renders kv as sorted k=v tokens shared by text and table
// output.
func sortedKVTokens(kv map[string]any) []string {
	if len(kv) == 0 {
		return nil
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tokens := make([]string, len(keys))
	for i, k := range keys {
		tokens[i] = k + "=" + formatKVValue(kv[k])
	}
	return tokens
}

func writeEventLogfmt(w io.Writer, ev *tracekit.Event) error {
	var b strings.Builder
	b.Grow(160)
	b.WriteString("ts=")
	b.WriteString(time.Unix(0, ev.TimeNS).UTC().Format(time.RFC3339Nano))
	b.WriteString(" level=")
	b.WriteString(ev.Level.String())
	b.WriteString(" event=")
	b.WriteString(quoteIfAmbiguous(ev.Name))
	b.WriteString(" trace=")
	b.WriteString(tkwire.FormatID(ev.TraceID))
	b.WriteString(" span=")
	b.WriteString(tkwire.FormatID(ev.SpanID))
	if ev.ParentID != 0 {
		b.WriteString(" parent=")
		b.WriteString(tkwire.FormatID(ev.ParentID))
	}
	if ev.Truncated {
		b.WriteString(" truncated=true")
	}
	if len(ev.KV) > 0 {
		keys := make([]string, 0, len(ev.KV))
		for k := range ev.KV {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteByte(' ')
			b.WriteString(quoteIfAmbiguous(k))
			b.WriteByte('=')
			b.WriteString(formatKVValue(ev.KV[k]))
		}
	}
	b.WriteByte('\n')
	_, err := io.WriteString(w, b.String())
	return err
}

// eventCSVHeader aliases the shared SDK schema. CLI and SDK exports must stay
// byte-identical, so the canonical list lives in the core package.
var eventCSVHeader = tracekit.EventCSVHeader

// formatKVValue renders a kv value for text/logfmt output. The rule is shared
// with the SDK's group-key renderer so both print the same bytes.
func formatKVValue(v any) string {
	return agg.FormatValue(v)
}

// quoteIfAmbiguous keeps simple values bare (path=/a, queue=inbound) and quotes
// anything containing separators or whitespace so the line stays parseable by
// eye and by shell tools. The rule is shared with the SDK's group-key renderer.
func quoteIfAmbiguous(s string) string {
	return tktext.BareOrQuoted(s)
}
