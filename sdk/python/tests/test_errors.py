"""Exception hierarchy contract for the Python SDK (T18).

Every error the SDK raises on purpose must be catchable as ``TracekitError``
while keeping the historical builtin bases (``ValueError``/``RuntimeError``)
working for older callers. These tests pin both halves of that promise.
"""

from __future__ import annotations

import os
import tempfile
import unittest

from tracekit_embed import (
    Config,
    ErrClosed,
    ErrInvalidConfig,
    QueryError,
    TracekitError,
    Tracer,
    decode_line,
)


class HierarchyTest(unittest.TestCase):
    def test_every_sdk_error_is_a_tracekit_error(self) -> None:
        for error in (ErrClosed, ErrInvalidConfig, QueryError):
            with self.subTest(error=error.__name__):
                self.assertTrue(issubclass(error, TracekitError))

    def test_builtin_bases_are_preserved(self) -> None:
        self.assertTrue(issubclass(ErrInvalidConfig, ValueError))
        self.assertTrue(issubclass(QueryError, ValueError))
        self.assertTrue(issubclass(ErrClosed, RuntimeError))

    def test_reexports_are_the_same_objects(self) -> None:
        from tracekit_embed._read import QueryError as read_query_error
        from tracekit_embed._tracer import ErrClosed as tracer_err_closed
        from tracekit_embed._tracer import ErrInvalidConfig as tracer_invalid

        self.assertIs(tracer_err_closed, ErrClosed)
        self.assertIs(tracer_invalid, ErrInvalidConfig)
        self.assertIs(read_query_error, QueryError)


class CatchAllTest(unittest.TestCase):
    def test_invalid_config_is_caught_as_tracekit_error(self) -> None:
        with self.assertRaises(TracekitError):
            Tracer(Config(capacity=-1))

    def test_env_config_error_is_caught_as_tracekit_error(self) -> None:
        old = os.environ.get("T18_TRACE_LEVEL")
        os.environ["T18_TRACE_LEVEL"] = "loud"
        try:
            with self.assertRaises(TracekitError):
                Config.from_env("T18")
        finally:
            if old is None:
                os.environ.pop("T18_TRACE_LEVEL", None)
            else:
                os.environ["T18_TRACE_LEVEL"] = old

    def test_closed_flush_is_caught_as_tracekit_error(self) -> None:
        tracer = Tracer(Config(service="errors", dir=""))
        tracer.close()
        with self.assertRaises(TracekitError):
            tracer.flush()

    def test_query_error_is_caught_as_tracekit_error(self) -> None:
        with self.assertRaises(TracekitError):
            decode_line("{not json")

    def test_catch_all_still_allows_specific_handling(self) -> None:
        """A bare ``except TracekitError`` sees the concrete subclass."""
        with tempfile.TemporaryDirectory() as tmp:
            tracer = Tracer(Config(dir=tmp))
            tracer.close()
            try:
                tracer.flush()
            except ErrClosed:
                pass
            except TracekitError:  # pragma: no cover - registered only
                self.fail("ErrClosed was caught by the generic handler first")


if __name__ == "__main__":
    unittest.main()
