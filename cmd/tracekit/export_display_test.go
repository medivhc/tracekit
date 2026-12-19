package main

import (
	"bytes"
	"strings"
	"testing"

	"medivhc/tracekit"
)

func TestExportDisplayFormatsMatchQuery(t *testing.T) {
	dir := t.TempDir()
	writeSeg(t, dir, "tracekit-00.ndjson",
		withParent(1700000000123456789, "info", "http.request",
			`"z":"last","a":"first","status":200,"note":"a b"`, 0x1, 0x2, 0),
		withParent(1700000001000000000, "warn", "queue.drop",
			`"len":8`, 0x3, 0x4, 0x2),
		`{"v":1,"ts":"2023-11-14T22:13:22.5Z","ts_ns":1700000002500000000,`+
			`"level":"error","trace":"0xab","span":"0xcd","parent":"0xef",`+
			`"event":"raw.num","kv":{"a":1e6,"flag":true,"nested":{"b":2,"a":1},`+
			`"odd key":"x=y","s":"a b"}}`,
	)
	formats := []string{
		tracekit.ExportJSONL, tracekit.ExportJSONArray, tracekit.ExportCSV,
		tracekit.ExportText, tracekit.ExportTable, tracekit.ExportLogfmt,
	}
	for _, format := range formats {
		for _, filter := range []struct {
			name  string
			flags []string
			qf    tracekit.QueryFilter
		}{
			{"all", nil, tracekit.QueryFilter{Dir: dir}},
			{"filtered", []string{"--event", "http.*", "--limit", "1"},
				tracekit.QueryFilter{Dir: dir, Event: "http.*", Limit: 1}},
		} {
			t.Run(format+"/"+filter.name, func(t *testing.T) {
				args := append([]string{"--dir", dir, "--format", format}, filter.flags...)
				cli, errOut, err := runQueryString(t, args, "")
				if err != nil {
					t.Fatalf("runQuery: %v (%s)", err, errOut)
				}
				var buf bytes.Buffer
				stats, err := tracekit.Export(&buf, filter.qf, tracekit.ExportOptions{Format: format})
				if err != nil {
					t.Fatalf("Export: %v", err)
				}
				if buf.String() != cli {
					t.Fatalf("export/CLI bytes differ for %s:\ncli:\n%s\nexport:\n%s",
						format, cli, buf.String())
				}
				if stats.Matched != stats.Written || stats.Errors != 0 {
					t.Fatalf("stats = %+v", stats)
				}
				if stats.Bytes != int64(buf.Len()) {
					t.Fatalf("bytes = %d, wrote %d", stats.Bytes, buf.Len())
				}
			})
		}
	}
}

func TestExportDisplayFormatsEmptyMatchQuery(t *testing.T) {
	dir := t.TempDir()
	for _, format := range []string{
		tracekit.ExportJSONL, tracekit.ExportJSONArray, tracekit.ExportCSV,
		tracekit.ExportText, tracekit.ExportTable, tracekit.ExportLogfmt,
	} {
		t.Run(format, func(t *testing.T) {
			cli, _, err := runQueryString(t, []string{"--dir", dir, "--format", format}, "")
			if err != nil {
				t.Fatalf("runQuery: %v", err)
			}
			var buf bytes.Buffer
			stats, err := tracekit.Export(&buf, tracekit.QueryFilter{Dir: dir},
				tracekit.ExportOptions{Format: format})
			if err != nil {
				t.Fatalf("Export: %v", err)
			}
			if buf.String() != cli {
				t.Fatalf("empty export/CLI differ for %s:\ncli=%q\nexport=%q",
					format, cli, buf.String())
			}
			if stats.Written != 0 || stats.Matched != 0 {
				t.Fatalf("stats = %+v", stats)
			}
			if format == tracekit.ExportTable && !strings.Contains(cli, "TIME") {
				t.Fatalf("empty table missing header: %q", cli)
			}
		})
	}
}
