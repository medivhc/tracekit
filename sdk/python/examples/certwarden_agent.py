#!/usr/bin/env python3
"""Simulated certwarden agent written with the Python embed SDK.

Run from the repository root:

    PYTHONPATH=sdk/python python3 sdk/python/examples/certwarden_agent.py \
        --dir ./out --domains edge.example,api.example

Then query with the Go CLI:

    go run ./cmd/tracekit stats --dir ./out --by event
    go run ./cmd/tracekit query --dir ./out --event 'acme.*' --kv 'dur>=1ms'
"""

from __future__ import annotations

import argparse
import sys
import time

from tracekit_embed import Config, Dur, Level, Str, Tracer, VERSION


def renew(tracer: Tracer, domain: str, fail: bool) -> None:
    with tracer.span("acme.issue") as span:
        tracer.emit_span(span, Level.INFO, "acme.issue.start", Str("domain", domain))
        started = time.time()
        time.sleep(0.001)
        if fail:
            tracer.emit_span(span, Level.ERROR, "acme.issue.error",
                             Str("domain", domain), Str("reason", "acme timeout"))
            return
        tracer.emit_span(span, Level.INFO, "acme.issue.done",
                         Str("domain", domain),
                         Dur("dur", time.time() - started))
    tracer.emit(Level.INFO, "cert.save.done", Str("domain", domain))


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="segment directory (default: CERTWARDEN_TRACE_DIR or ./out)")
    parser.add_argument("--domains", default="edge.example,api.example",
                        help="comma-separated domains to renew")
    parser.add_argument("--fail", action="store_true", help="simulate an ACME failure")
    args = parser.parse_args(argv)

    cfg = Config.from_env("CERTWARDEN", service="certwarden-agent")
    if args.dir is not None:
        cfg.dir = args.dir
    tracer = Tracer(cfg)
    domains = [d.strip() for d in args.domains.split(",") if d.strip()]
    try:
        tracer.emit(Level.INFO, "agent.start",
                    Str("domains", ",".join(domains)),
                    Str("version", VERSION))
        for index, domain in enumerate(domains):
            renew(tracer, domain, args.fail and index == len(domains) - 1)
    finally:
        tracer.close()

    stats = tracer.stats()
    print("events=%d written=%d dropped=%d dir=%s" % (
        stats.emitted, stats.written, stats.dropped, cfg.dir or "<memory>"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
