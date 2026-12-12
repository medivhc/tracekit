package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"medivhc/tracekit"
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

// eventCSVHeader is the stable export schema. Arbitrary kv fields cannot be
// mapped to fixed columns, so the whole kv map is exported as compact JSON in
// the last column. The header keeps the schema self-describing for spreadsheets
// and downstream pipelines.
var eventCSVHeader = []string{
	"ts", "ts_ns", "level", "event", "trace", "span", "parent", "kv",
}

func writeEventCSVHeader(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(eventCSVHeader); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

func writeEventCSVRow(w io.Writer, ev *tracekit.Event) error {
	parent := ""
	if ev.ParentID != 0 {
		parent = tkwire.FormatID(ev.ParentID)
	}
	kv := "{}"
	if len(ev.KV) > 0 {
		if payload, err := json.Marshal(ev.KV); err == nil {
			kv = string(payload)
		}
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		time.Unix(0, ev.TimeNS).UTC().Format(time.RFC3339Nano),
		strconv.FormatInt(ev.TimeNS, 10),
		ev.Level.String(),
		ev.Name,
		tkwire.FormatID(ev.TraceID),
		tkwire.FormatID(ev.SpanID),
		parent,
		kv,
	}); err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

func formatKVValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return quoteIfAmbiguous(x)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	default:
		if b, err := json.Marshal(x); err == nil {
			return string(b)
		}
		return fmt.Sprint(x)
	}
}

// quoteIfAmbiguous keeps simple values bare (path=/a, queue=inbound) and quotes
// anything containing separators or whitespace so the line stays parseable by
// eye and by shell tools.
func quoteIfAmbiguous(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"'=\\") {
		return strconv.Quote(s)
	}
	return s
}
