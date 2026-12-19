"""Contract test: the tracekit CLI consumes Python SDK segments.

Set ``TRACEKIT_BIN`` to a built tracekit binary to run this module; CI builds
the CLI before invoking the Python suite. The tests are skipped otherwise so a
plain SDK checkout still passes.
"""

from __future__ import annotations

import io
import json
import os
import subprocess
import tempfile
import unittest

from tracekit_embed import (
    AGG_CSV_HEADER,
    Config,
    Dur,
    Int,
    Reader,
    Str,
    Tracer,
    VERSION,
    agg_results_to_csv,
    aggregate_groups,
    export as export_events,
)


TRACEKIT_BIN = os.environ.get("TRACEKIT_BIN", "")


def run_cli(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [TRACEKIT_BIN, *args],
        check=False,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


def run_cli_bytes(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(
        [TRACEKIT_BIN, *args],
        check=False,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )


def _identity(event: dict) -> tuple:
    return (
        event["ts_ns"],
        event["level"],
        event["event"],
        event["trace"],
        event["span"],
        event["parent"],
    )


@unittest.skipUnless(TRACEKIT_BIN, "TRACEKIT_BIN not set")
class CLIContractTest(unittest.TestCase):
    def test_version_matches_python_sdk(self) -> None:
        proc = run_cli("version")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout.strip(), "tracekit " + VERSION)

    def test_query_filter_and_aggregate(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-contract", capacity=64))
            for dur_ns in (1_000_000, 3_000_000):
                tracer.info(
                    "cli.job",
                    Str("queue", "inbound"),
                    Int("status", 500),
                    Dur("dur", dur_ns / 1_000_000_000),
                )
            tracer.info(
                "cli.job.error",
                Str("queue", "inbound"),
                Int("status", 503),
                Str("error", "boom"),
            )
            tracer.close()

            proc = run_cli("query", "--dir", tmp, "--event", "cli.job", "--format", "logfmt")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            lines = [line for line in proc.stdout.splitlines() if line.strip()]
            self.assertEqual(len(lines), 2, proc.stdout)
            self.assertIn("queue=inbound", lines[0])
            self.assertIn("dur=1000000", lines[0])

            proc = run_cli(
                "query", "--dir", tmp, "--event", "cli.job", "--kv", "dur>=2ms",
                "--format", "logfmt",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(len(proc.stdout.splitlines()), 1, proc.stdout)
            self.assertIn("dur=3000000", proc.stdout)

            proc = run_cli(
                "query", "--dir", tmp, "--event", "cli.job",
                "--agg", "avg", "--agg-field", "dur", "--format", "jsonl",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            agg = json.loads(proc.stdout)
            self.assertEqual(agg["agg"], "avg")
            self.assertEqual(agg["events"], 2)
            self.assertEqual(agg["samples"], 2)
            self.assertEqual(agg["value"], 2_000_000)

            proc = run_cli("query", "--dir", tmp, "--agg", "median")
            self.assertNotEqual(proc.returncode, 0)
            self.assertIn("--agg", proc.stderr)
            self.assertIn("median", proc.stderr)

    def test_python_reader_matches_cli_query(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-reader", capacity=64))
            for index, dur_ns in enumerate((1_000_000, 3_000_000)):
                tracer.info(
                    "cli.job",
                    Str("queue", "inbound"),
                    Int("status", 500 + index),
                    Dur("dur", dur_ns / 1_000_000_000),
                )
            tracer.warn("cli.job.retry", Str("queue", "outbound"), Int("status", 429))
            tracer.error("cli.job.error", Str("queue", "inbound"), Str("error", "boom"))
            tracer.close()

            reader = Reader(tmp)
            first = reader.query(event="cli.job")[0]
            newest = reader.query()[-1]
            cases = [
                ([], {}),
                (["--event", "cli.job*"], {"event": "cli.job*"}),
                (["--event", "cli.*", "--kv", "dur>=2ms"],
                 {"event": "cli.*", "kv": "dur>=2ms"}),
                (["--level", "warn"], {"min_level": "warn"}),
                (["--levels", "warn,error"], {"levels": "warn,error"}),
                (["--level", "warn", "--levels", "warn,error"],
                 {"min_level": "warn", "levels": "warn,error"}),
                (["--trace", first.trace], {"trace": first.trace}),
                (["--span", first.span], {"span": first.span}),
                (["--limit", "2"], {"limit": 2}),
                (["--since", first.ts], {"since": first.ts}),
                (["--until", newest.ts], {"until": newest.ts}),
            ]
            for cli_flags, python_filters in cases:
                with self.subTest(flags=cli_flags):
                    proc = run_cli("query", "--dir", tmp, "--format", "jsonl", *cli_flags)
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    from_cli = [json.loads(line) for line in proc.stdout.splitlines()
                                if line.strip()]
                    from_python = reader.query(**python_filters)
                    self.assertEqual(
                        [_identity(event) for event in from_cli],
                        [_identity(event.to_dict()) for event in from_python],
                    )

    def test_python_export_matches_cli_bytes(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-export", capacity=64))
            tracer.info(
                "cli.job", Str("queue", "inbound"), Str("z", "last"),
                Int("status", 500), Dur("dur", 0.001))
            tracer.warn("cli.job.retry", Str("queue", "outbound"))
            tracer.close()
            # Numbers are opaque tokens in Go's json.Number; keep a raw line
            # so export parity covers non-canonical spellings too.
            with open(os.path.join(tmp, "tracekit-000-numbers.ndjson"), "w",
                      encoding="utf-8") as fh:
                fh.write(
                    '{"v":1,"ts":"2026-12-12T00:00:02Z",'
                    '"ts_ns":1797033602000000000,"level":"info",'
                    '"trace":"0x5","span":"0x6","parent":"0",'
                    '"event":"cli.numbers","kv":{"a":1e6,"b":1e-7,'
                    '"c":0.000001}}\n')

            reader = Reader(tmp)
            for fmt in ("jsonl", "json-array", "csv"):
                with self.subTest(format=fmt):
                    proc = run_cli_bytes(
                        "query", "--dir", tmp, "--format", fmt)
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    target = os.path.join(tmp, "export-" + fmt.replace("-", "_"))
                    stats = reader.export(target, format=fmt, overwrite=True)
                    self.assertGreaterEqual(stats.written, 2)
                    with open(target, "rb") as fh:
                        self.assertEqual(fh.read(), proc.stdout)

            # Filters and limit use the same query semantics as the CLI.
            proc = run_cli_bytes(
                "query", "--dir", tmp, "--event", "cli.job",
                "--format", "json-array")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            target = os.path.join(tmp, "export-filtered")
            stats = reader.export(
                target, format="json-array", event="cli.job", overwrite=True)
            self.assertEqual(stats.written, 1)
            with open(target, "rb") as fh:
                self.assertEqual(fh.read(), proc.stdout)

    def test_python_export_display_formats_match_cli_bytes(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-display", capacity=64))
            tracer.info(
                "http.request", Str("z", "last"), Str("a", "first"),
                Int("status", 200), Str("note", "two words"))
            # Parent, special kv, raw number tokens and nested values keep the
            # display renderers on the same paths as CLI output.
            tracer.close()
            with open(os.path.join(tmp, "tracekit-999.ndjson"), "w",
                      encoding="utf-8") as fh:
                fh.write(
                    '{"v":1,"ts":"2026-12-12T00:00:02.5Z",'
                    '"ts_ns":1797033602500000000,"level":"error",'
                    '"trace":"0xab","span":"0xcd","parent":"0xef",'
                    '"event":"raw.num","kv":{"a":1e6,"flag":true,'
                    '"nested":{"b":2,"a":1},"odd key":"x=y","s":"a b"}}\n')
            reader = Reader(tmp)
            for fmt in ("text", "table", "logfmt"):
                with self.subTest(format=fmt):
                    proc = run_cli_bytes(
                        "query", "--dir", tmp, "--format", fmt)
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    target = os.path.join(tmp, "display-" + fmt)
                    reader.export(target, format=fmt, overwrite=True)
                    with open(target, "rb") as fh:
                        self.assertEqual(fh.read(), proc.stdout)
                    modern = io.StringIO()
                    export_events(modern, tmp, format=fmt)
                    self.assertEqual(
                        modern.getvalue().encode("utf-8"), proc.stdout)

            empty = tempfile.mkdtemp(prefix="tracekit-cli-empty-")
            try:
                for fmt in ("text", "table", "logfmt"):
                    with self.subTest(empty=fmt):
                        proc = run_cli_bytes(
                            "query", "--dir", empty, "--format", fmt)
                        self.assertEqual(proc.returncode, 0, proc.stderr)
                        modern = io.StringIO()
                        export_events(modern, empty, format=fmt)
                        self.assertEqual(
                            modern.getvalue().encode("utf-8"), proc.stdout)
            finally:
                os.rmdir(empty)

    def test_python_reader_matches_cli_aggregate(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-agg", capacity=64))
            for dur_ns in (1_000_000, 3_000_000, 8_000_000):
                tracer.info("cli.job", Dur("dur", dur_ns / 1_000_000_000))
            tracer.close()

            reader = Reader(tmp)
            for mode in ("sum", "avg", "p50", "p90", "p95", "p99"):
                with self.subTest(mode=mode):
                    proc = run_cli(
                        "query", "--dir", tmp, "--event", "cli.job",
                        "--agg", mode, "--agg-field", "dur", "--format", "jsonl",
                    )
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    from_cli = json.loads(proc.stdout)
                    from_python = reader.aggregate(
                        mode=mode, field="dur", event="cli.job").to_dict()
                    self.assertEqual(from_cli, from_python)

    def test_count_groups_and_csv_parity(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-groups", capacity=64))
            tracer.info("cli.job", Dur("dur", 0.001), Str("queue", "inbound"))
            tracer.info("cli.job", Dur("dur", 0.001), Str("queue", "inbound"))
            tracer.warn("cli.job", Dur("dur", 0.001), Str("queue", "inbound"))
            tracer.error("cli.job", Dur("dur", 0.001), Str("queue", "outbound"))
            tracer.close()

            reader = Reader(tmp)
            for mode in ("count", "sum"):
                with self.subTest(mode=mode):
                    proc = run_cli(
                        "query", "--dir", tmp,
                        "--agg", mode, "--agg-field", "dur", "--format", "jsonl",
                    )
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    self.assertEqual(
                        json.loads(proc.stdout),
                        reader.aggregate(mode=mode, field="dur").to_dict())

            proc = run_cli(
                "query", "--dir", tmp, "--agg", "count",
                "--group-by", "level", "--format", "json-array",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            from_cli = json.loads(proc.stdout)
            from_python = [
                result.to_dict() for result in aggregate_groups(
                    tmp, mode="count", group_by="level")]
            self.assertEqual(from_cli, from_python)

            proc = run_cli(
                "query", "--dir", tmp, "--agg", "count",
                "--group-by", "kv:queue", "--top", "1", "--format", "csv",
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(proc.stdout.splitlines()[0], ",".join(AGG_CSV_HEADER))
            python_csv = agg_results_to_csv(aggregate_groups(
                tmp, mode="count", group_by="kv:queue", top=1))
            self.assertEqual(proc.stdout, python_csv)

            # Time-window bounds apply before aggregation.
            events = reader.query()
            since, until = events[1].ts, events[-2].ts
            for flags, filters in (
                (["--since", since], {"since": since}),
                (["--until", until], {"until": until}),
                (["--since", since, "--until", until],
                 {"since": since, "until": until}),
            ):
                with self.subTest(flags=flags):
                    proc = run_cli(
                        "query", "--dir", tmp, "--agg", "count",
                        "--format", "jsonl", *flags,
                    )
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    self.assertEqual(
                        json.loads(proc.stdout),
                        reader.aggregate(mode="count", **filters).to_dict())

    def test_skip_bad_parity(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-bad", capacity=8))
            tracer.info("cli.good", Str("kind", "ok"))
            tracer.close()
            with open(os.path.join(tmp, "tracekit-zzz.ndjson"), "w",
                      encoding="utf-8") as fh:
                fh.write("not json\n")

            proc = run_cli("query", "--dir", tmp)
            self.assertNotEqual(proc.returncode, 0)
            proc = run_cli("query", "--dir", tmp, "--skip-bad", "--event", "cli.good")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            from_python = Reader(tmp).query(skip_bad=True, event="cli.good")
            self.assertEqual([event.name for event in from_python], ["cli.good"])

    def test_stats_reads_python_segments(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp, service="cli-stats", capacity=64))
            tracer.info("stats.one")
            tracer.warn("stats.two")
            tracer.close()

            proc = run_cli("stats", "--dir", tmp, "--by", "event", "--json")
            self.assertEqual(proc.returncode, 0, proc.stderr)
            stats = json.loads(proc.stdout)
            self.assertEqual(stats["events_by_name"].get("stats.one"), 1)
            self.assertEqual(stats["events_by_name"].get("stats.two"), 1)
            self.assertEqual(stats["levels"].get("warn"), 1)


if __name__ == "__main__":
    unittest.main()
