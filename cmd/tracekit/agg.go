package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"text/tabwriter"
	"time"

	"medivhc/tracekit"
)

// aggResult is the single summary emitted by query --agg. Events counts every
// event selected by the filters; Samples counts the numeric values actually
// used; Skipped counts events whose field was missing or non-numeric.
type aggResult struct {
	Agg     string  `json:"agg"`
	Field   string  `json:"field"`
	Events  int64   `json:"events"`
	Samples int64   `json:"samples"`
	Skipped int64   `json:"skipped"`
	Value   float64 `json:"value"`
}

func validateAgg(mode string) error {
	switch mode {
	case "sum", "avg", "p95":
		return nil
	default:
		return fmt.Errorf(`--agg: unknown %q (want "sum", "avg", or "p95")`, mode)
	}
}

// aggregateQuery streams matching events and reduces one numeric kv field.
// p95 uses the nearest-rank definition: sort the samples and take
// ceil(0.95*n); it therefore collects samples, while sum/avg stay O(1).
func aggregateQuery(f tracekit.QueryFilter, stdin io.Reader, useStdin bool, mode, field string) (aggResult, error) {
	res := aggResult{Agg: mode, Field: field}
	var sum float64
	var values []float64
	err := eachEvent(f, stdin, useStdin, func(ev tracekit.Event) error {
		res.Events++
		raw, ok := ev.KV[field]
		if !ok {
			res.Skipped++
			return nil
		}
		v, ok := numericValue(raw)
		if !ok {
			res.Skipped++
			return nil
		}
		res.Samples++
		sum += v
		if mode == "p95" {
			values = append(values, v)
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	switch mode {
	case "sum":
		res.Value = sum
	case "avg":
		if res.Samples > 0 {
			res.Value = sum / float64(res.Samples)
		}
	case "p95":
		res.Value = nearestRank(values, 0.95)
	}
	return res, nil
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

func writeAggResult(w io.Writer, res aggResult, format string) error {
	value := strconv.FormatFloat(res.Value, 'f', -1, 64)
	switch format {
	case "jsonl":
		return json.NewEncoder(w).Encode(&res)
	case "logfmt":
		_, err := fmt.Fprintf(w,
			"agg=%s field=%s value=%s events=%d samples=%d skipped=%d\n",
			res.Agg, quoteIfAmbiguous(res.Field), value, res.Events, res.Samples, res.Skipped)
		return err
	case "table":
		tw := tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
		fmt.Fprintln(tw, "AGG\tFIELD\tVALUE\tEVENTS\tSAMPLES\tSKIPPED")
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%d\n",
			res.Agg, res.Field, value, res.Events, res.Samples, res.Skipped)
		return tw.Flush()
	default: // text
		_, err := fmt.Fprintf(w, "%s %s = %s  events=%d samples=%d skipped=%d\n",
			res.Agg, quoteIfAmbiguous(res.Field), value, res.Events, res.Samples, res.Skipped)
		return err
	}
}
