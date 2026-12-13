package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"medivhc/tracekit"
	"medivhc/tracekit/internal/tkwire"
)

// aggResult is one summary row emitted by query --agg. Events counts every
// event selected by the filters; Samples counts the numeric values actually
// used; Skipped counts events whose field was missing or non-numeric. Count
// mode treats every selected event as a sample.
type aggResult struct {
	Agg     string  `json:"agg"`
	Field   string  `json:"field"`
	GroupBy string  `json:"group_by,omitempty"`
	Group   string  `json:"group,omitempty"`
	Events  int64   `json:"events"`
	Samples int64   `json:"samples"`
	Skipped int64   `json:"skipped"`
	Value   float64 `json:"value"`
}

func validateAgg(mode string) error {
	switch mode {
	case "count", "sum", "avg", "p95":
		return nil
	default:
		return fmt.Errorf(`--agg: unknown %s (want "count", "sum", "avg", or "p95")`, quoteDiag(mode))
	}
}

// normalizeGroupBy validates the aggregate grouping dimension and returns its
// canonical spelling. Arbitrary kv fields use the kv:KEY form.
func normalizeGroupBy(group string) (string, error) {
	group = strings.TrimSpace(group)
	if group == "" {
		return "", nil
	}
	switch group {
	case "level", "event", "trace", "span", "parent":
		return group, nil
	}
	if strings.HasPrefix(group, "kv:") {
		key := strings.TrimSpace(strings.TrimPrefix(group, "kv:"))
		if key == "" {
			return "", fmt.Errorf("--group-by %s: missing kv field name (want kv:KEY)", quoteDiag(group))
		}
		return "kv:" + key, nil
	}
	return "", fmt.Errorf("--group-by: unknown %s (want level|event|trace|span|parent|kv:KEY)", quoteDiag(group))
}

func groupKey(ev tracekit.Event, groupBy string) string {
	switch groupBy {
	case "level":
		return ev.Level.String()
	case "event":
		return ev.Name
	case "trace":
		return tkwire.FormatID(ev.TraceID)
	case "span":
		return tkwire.FormatID(ev.SpanID)
	case "parent":
		return tkwire.FormatID(ev.ParentID)
	}
	key := strings.TrimPrefix(groupBy, "kv:")
	raw, ok := ev.KV[key]
	if !ok {
		return "(missing)"
	}
	return formatKVValue(raw)
}

type aggAccumulator struct {
	res    aggResult
	sum    float64
	values []float64
}

func (a *aggAccumulator) add(mode, field string, ev tracekit.Event) {
	a.res.Events++
	if mode == "count" {
		a.res.Samples++
		a.sum++
		return
	}
	raw, ok := ev.KV[field]
	if !ok {
		a.res.Skipped++
		return
	}
	v, ok := numericValue(raw)
	if !ok {
		a.res.Skipped++
		return
	}
	a.res.Samples++
	a.sum += v
	if mode == "p95" {
		a.values = append(a.values, v)
	}
}

func (a *aggAccumulator) finish(mode string) {
	switch mode {
	case "count":
		a.res.Value = float64(a.res.Events)
	case "sum":
		a.res.Value = a.sum
	case "avg":
		if a.res.Samples > 0 {
			a.res.Value = a.sum / float64(a.res.Samples)
		}
	case "p95":
		a.res.Value = nearestRank(a.values, 0.95)
	}
}

// aggregateQuery streams matching events and reduces one numeric kv field, or
// counts events. With groupBy set it returns one row per group, sorted by
// value descending and then group key ascending; top > 0 truncates the rows.
func aggregateQuery(f tracekit.QueryFilter, stdin io.Reader, useStdin bool,
	mode, field, groupBy string, top int) ([]aggResult, error) {
	if mode == "count" {
		// Count is field-independent; omit the field label so output does not
		// imply that a numeric value was reduced.
		field = ""
	}
	if groupBy == "" {
		acc := &aggAccumulator{res: aggResult{Agg: mode, Field: field}}
		err := eachEvent(f, stdin, useStdin, func(ev tracekit.Event) error {
			acc.add(mode, field, ev)
			return nil
		})
		acc.finish(mode)
		return []aggResult{acc.res}, err
	}

	groups := make(map[string]*aggAccumulator)
	err := eachEvent(f, stdin, useStdin, func(ev tracekit.Event) error {
		key := groupKey(ev, groupBy)
		acc := groups[key]
		if acc == nil {
			acc = &aggAccumulator{res: aggResult{
				Agg:     mode,
				Field:   field,
				GroupBy: groupBy,
				Group:   key,
			}}
			groups[key] = acc
		}
		acc.add(mode, field, ev)
		return nil
	})
	results := make([]aggResult, 0, len(groups))
	for _, acc := range groups {
		acc.finish(mode)
		results = append(results, acc.res)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Value != results[j].Value {
			return results[i].Value > results[j].Value
		}
		return results[i].Group < results[j].Group
	})
	if top > 0 && len(results) > top {
		results = results[:top]
	}
	return results, err
}

// numericValue accepts the JSON number types produced by DecodeLine plus a
// string that is either a number or a Go duration ("5ms"). Durations are
// written as integer nanoseconds by tracekit, so both spellings aggregate.
func numericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f, true
		}
		if d, err := time.ParseDuration(x); err == nil {
			return float64(d), true
		}
	}
	return 0, false
}

func nearestRank(values []float64, percentile float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	rank := int(math.Ceil(percentile * float64(len(values))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(values) {
		rank = len(values)
	}
	return values[rank-1]
}

var aggCSVHeader = []string{
	"agg", "field", "group_by", "group", "value", "events", "samples", "skipped",
}

func writeAggResults(w io.Writer, results []aggResult, format string, grouped bool) error {
	switch format {
	case "jsonl":
		enc := json.NewEncoder(w)
		for i := range results {
			if err := enc.Encode(&results[i]); err != nil {
				return err
			}
		}
		return nil
	case "json-array":
		payload, err := json.Marshal(results)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", payload)
		return err
	case "csv":
		cw := csv.NewWriter(w)
		if err := cw.Write(aggCSVHeader); err != nil {
			return err
		}
		for _, res := range results {
			if err := cw.Write(aggCSVRow(res)); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	case "logfmt":
		for _, res := range results {
			if _, err := fmt.Fprintln(w, aggLogfmt(res)); err != nil {
				return err
			}
		}
		return nil
	case "table":
		return writeAggTable(w, results, grouped)
	default: // text
		for _, res := range results {
			if _, err := fmt.Fprintln(w, aggText(res)); err != nil {
				return err
			}
		}
		return nil
	}
}

func aggCSVRow(res aggResult) []string {
	return []string{
		res.Agg,
		res.Field,
		res.GroupBy,
		res.Group,
		strconv.FormatFloat(res.Value, 'f', -1, 64),
		strconv.FormatInt(res.Events, 10),
		strconv.FormatInt(res.Samples, 10),
		strconv.FormatInt(res.Skipped, 10),
	}
}

func aggFieldLabel(res aggResult) string {
	if res.Field == "" {
		return "-"
	}
	return quoteIfAmbiguous(res.Field)
}

func aggGroupSuffix(res aggResult) string {
	if res.GroupBy == "" {
		return ""
	}
	return " group=" + quoteIfAmbiguous(res.GroupBy) + ":" + quoteIfAmbiguous(res.Group)
}

func aggText(res aggResult) string {
	value := strconv.FormatFloat(res.Value, 'f', -1, 64)
	field := aggFieldLabel(res)
	if res.Field == "" {
		return fmt.Sprintf("%s%s = %s  events=%d samples=%d skipped=%d",
			res.Agg, aggGroupSuffix(res), value, res.Events, res.Samples, res.Skipped)
	}
	return fmt.Sprintf("%s %s%s = %s  events=%d samples=%d skipped=%d",
		res.Agg, field, aggGroupSuffix(res), value, res.Events, res.Samples, res.Skipped)
}

func aggLogfmt(res aggResult) string {
	value := strconv.FormatFloat(res.Value, 'f', -1, 64)
	parts := []string{"agg=" + res.Agg}
	if res.Field != "" {
		parts = append(parts, "field="+quoteIfAmbiguous(res.Field))
	}
	if res.GroupBy != "" {
		parts = append(parts,
			"group_by="+quoteIfAmbiguous(res.GroupBy),
			"group="+quoteIfAmbiguous(res.Group))
	}
	parts = append(parts,
		"value="+value,
		fmt.Sprintf("events=%d", res.Events),
		fmt.Sprintf("samples=%d", res.Samples),
		fmt.Sprintf("skipped=%d", res.Skipped),
	)
	return strings.Join(parts, " ")
}

func writeAggTable(w io.Writer, results []aggResult, grouped bool) error {
	tw := tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
	if grouped {
		fmt.Fprintln(tw, "AGG\tFIELD\tGROUP_BY\tGROUP\tVALUE\tEVENTS\tSAMPLES\tSKIPPED")
		for _, res := range results {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%d\t%d\n",
				res.Agg, res.Field, res.GroupBy, res.Group,
				strconv.FormatFloat(res.Value, 'f', -1, 64),
				res.Events, res.Samples, res.Skipped)
		}
	} else {
		fmt.Fprintln(tw, "AGG\tFIELD\tVALUE\tEVENTS\tSAMPLES\tSKIPPED")
		for _, res := range results {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\n",
				res.Agg, res.Field, strconv.FormatFloat(res.Value, 'f', -1, 64),
				res.Events, res.Samples, res.Skipped)
		}
	}
	return tw.Flush()
}
