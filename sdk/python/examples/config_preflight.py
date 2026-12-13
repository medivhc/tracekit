#!/usr/bin/env python3
"""Configuration preflight for a service that embeds tracekit.

This example exercises the startup path a service should copy:

1. build ``Config`` from ``<PREFIX>_TRACE*`` environment variables,
2. write a couple of events through the normal ``min_level`` filter,
3. read them back with ``Reader``,
4. show the disabled, memory-only and invalid-config paths.

    PYTHONPATH=sdk/python python3 sdk/python/examples/config_preflight.py
    PYTHONPATH=sdk/python python3 sdk/python/examples/config_preflight.py --dir ./out

Without ``--dir`` the script uses a temporary directory and removes it on exit.
The environment is restored before the process exits, so the example can be
run repeatedly in the same shell.
"""

from __future__ import annotations

import argparse
import os
import sys
import tempfile
from contextlib import contextmanager

from tracekit_embed import (
    Config,
    ErrInvalidConfig,
    Int,
    Reader,
    Str,
    Tracer,
)

PREFIX = "PREFLIGHT"
ENV_KEYS = tuple(
    PREFIX + suffix
    for suffix in (
        "_TRACE",
        "_TRACE_DIR",
        "_TRACE_PATH",
        "_TRACE_LEVEL",
        "_TRACE_CAPACITY",
        "_TRACE_SEGMENT_BYTES",
        "_TRACE_FLUSH",
        "_TRACE_SERVICE",
    )
)


@contextmanager
def isolated_env(values):
    """Apply a small env overlay and restore every key on exit."""
    saved = {key: os.environ.get(key) for key in ENV_KEYS}
    try:
        for key in ENV_KEYS:
            os.environ.pop(key, None)
        os.environ.update(values)
        yield
    finally:
        for key, value in saved.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dir", default=None,
                        help="keep segments here instead of a temporary directory")
    args = parser.parse_args(argv)

    with tempfile.TemporaryDirectory() as tmp:
        directory = args.dir or os.path.join(tmp, "segments")

        # 1. Environment-driven configuration, the same variables the Go SDK
        #    reads through InitFromEnv.
        with isolated_env({
            PREFIX + "_TRACE_DIR": directory,
            PREFIX + "_TRACE_LEVEL": "warn",
            PREFIX + "_TRACE_CAPACITY": "128",
            PREFIX + "_TRACE_FLUSH": "50ms",
        }):
            cfg = Config.from_env(PREFIX, service="config-preflight")
        print("config: dir=%s level=%s capacity=%d flush=%.3fs service=%s" % (
            cfg.dir,
            cfg.min_level.wire,
            cfg.capacity,
            cfg.flush_interval,
            cfg.service,
        ))

        # 2. INFO is below the configured WARN threshold and stays in memory;
        #    WARN/ERROR are persisted.
        tracer = Tracer(cfg)
        try:
            tracer.info("preflight.info", Int("attempt", 0))
            tracer.warn("preflight.warn", Int("attempt", 1))
            tracer.error("preflight.error", Str("reason", "config"))
        finally:
            tracer.close()

        # 3. The reader sees the same directory after close().
        kept = Reader(directory).query(levels=["warn", "error"])
        print("persisted: events=%d names=%s" % (
            len(kept), ",".join(event.name for event in kept)))

        # 4a. TRACE=off must not create a writer or a segment.
        disabled_dir = os.path.join(tmp, "disabled")
        with isolated_env({
            PREFIX + "_TRACE": "off",
            PREFIX + "_TRACE_DIR": disabled_dir,
        }):
            disabled_cfg = Config.from_env(PREFIX, service="config-preflight")
        disabled = Tracer(disabled_cfg)
        disabled.warn("preflight.disabled")
        disabled.close()
        print("disabled: enabled=%s dir=%r files=%d" % (
            disabled.enabled, disabled.dir, len(Reader(disabled_dir).files())))

        # 4b. dir="-" is the memory-only spelling: events are accepted but no
        #     NDJSON segment exists to read back.
        memory = Tracer(Config(dir="-", service="config-preflight"))
        memory.warn("preflight.memory")
        memory.close()
        print("memory: dir=%r persisted=%d" % (
            memory.dir, len(memory.query())))

        # 4c. Bad environment values fail at startup with the variable name,
        #     instead of silently downgrading to info.
        with isolated_env({PREFIX + "_TRACE_LEVEL": "loud"}):
            try:
                Config.from_env(PREFIX, service="config-preflight")
            except ErrInvalidConfig as exc:
                print("invalid level: %s" % exc)
            else:
                print("invalid level: <not rejected>")
                return 1

        # 4d. A file is not a segment directory; point single-file readers at
        #     Reader(files=[...]) instead.
        bad_path = os.path.join(tmp, "segment.ndjson")
        with open(bad_path, "w", encoding="utf-8"):
            pass
        try:
            Tracer(Config(dir=bad_path))
        except ErrInvalidConfig as exc:
            print("invalid dir: %s" % exc)
        else:
            print("invalid dir: <not rejected>")
            return 1

    return 0


if __name__ == "__main__":
    sys.exit(main())
