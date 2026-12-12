#!/usr/bin/env python3
"""10-minute adoption snippet for platoon (Python).

It mirrors ``src/platoon/tracing.py``: tracing stays off unless a directory or
``PLATOON_TRACE*`` environment variable enables it, stages are timed with
``pipeline.stage.start/end``, and dispatch/acceptance events share one trace.

    PYTHONPATH=sdk/python \
      python3 example/adoption/platoon/main.py --dir ./out
"""
from __future__ import annotations

import argparse
import os
import sys
import time
from typing import Any

from tracekit_embed import Bool, Config, Dur, Field, Float, Int, Level, Str, Tracer

_SERVICE = "platoon"
_tracer: Tracer | None = None


def configure(directory: str | None = None, service: str | None = None) -> None:
    global _tracer
    raw = os.environ.get("PLATOON_TRACE", "").strip().lower()
    env_dir = os.environ.get("PLATOON_TRACE_DIR") or os.environ.get("PLATOON_TRACE_PATH")
    if raw in {"off", "0", "false", "no", "disabled"}:
        return
    if not directory and not env_dir and raw not in {"on", "1", "true", "yes"}:
        return  # platoon's default: no file, no background thread.
    cfg = Config.from_env("PLATOON", service=service or _SERVICE)
    if directory:
        cfg.dir = str(directory)
    elif not cfg.dir:
        cfg.dir = str(env_dir or "")
    cfg.disabled = False
    _tracer = Tracer(cfg)
    emit(Level.INFO, "lifecycle.start",
         service=_tracer.service, pid=os.getpid())


def emit(level: Level, event: str, **kv: Any) -> None:
    if _tracer is None:
        return
    fields = []
    for key, value in kv.items():
        if value is None:
            continue
        if isinstance(value, Field):
            # Already typed (for example Dur(...) -> integer nanoseconds);
            # wrapping it again would stringify the Field object.
            fields.append(value)
        elif isinstance(value, bool):
            fields.append(Bool(key, value))
        elif isinstance(value, int):
            fields.append(Int(key, value))
        elif isinstance(value, float):
            fields.append(Float(key, value))
        else:
            fields.append(Str(key, str(value)))
    _tracer.emit(level, event, *fields)


def stage_start(stage: str, **kv: Any) -> float:
    emit(Level.INFO, "pipeline.stage.start", stage=stage, **kv)
    return time.perf_counter()


def stage_end(stage: str, started: float, **kv: Any) -> None:
    emit(Level.INFO, "pipeline.stage.end", stage=stage,
         dur=Dur("dur", max(0.0, time.perf_counter() - started)), **kv)


def shutdown() -> None:
    global _tracer
    tracer, _tracer = _tracer, None
    if tracer is None:
        return
    try:
        tracer.emit(Level.INFO, "lifecycle.stop", Str("service", tracer.service))
    finally:
        tracer.close()


def run(directory: str | None, service: str) -> None:
    configure(directory, service)
    try:
        started = stage_start("submit", task="login")
        emit(Level.INFO, "task.dispatch",
             task="login", source="pm", target="coder", goal_len=5)
        stage_end("submit", started, task="login")

        started = stage_start("acceptance", task="login")
        emit(Level.INFO, "acceptance.result",
             task="login", result="accepted", by="pm", rejections=0)
        emit(Level.WARN, "acceptance.result",
             task="login", result="rejected", by="pm",
             rejections=1, reason="missing_tests")
        stage_end("acceptance", started, task="login")
    finally:
        shutdown()


def main() -> int:
    parser = argparse.ArgumentParser(description="platoon tracekit adoption snippet")
    parser.add_argument("--dir", default=None,
                        help="NDJSON segment directory (default: PLATOON_TRACE_DIR or off)")
    parser.add_argument("--service", default=_SERVICE, help="trace service name")
    args = parser.parse_args()
    run(args.dir, args.service)
    print("platoon: wrote NDJSON to %s" % (args.dir or os.environ.get("PLATOON_TRACE_DIR", "<disabled>")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
