"""Typed fields must survive ``**kv`` keyword arguments.

Regression for the adoption-guide bug where ``emit(**kv)`` re-wrapped an
already-typed ``Dur(...)`` as a string, so ``--agg`` reported samples=0.
"""

from __future__ import annotations

import tempfile
import unittest

from tracekit_embed import Config, Dur, Field, Int, Level, Str, Tracer


class EmitKwargsFieldTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.tracer = Tracer(Config(dir=self._tmp.name, service="kwargs-test"))

    def tearDown(self) -> None:
        self.tracer.close()

    def _event(self, name: str) -> dict:
        matches = [ev for ev in self.tracer.snapshot() if ev["event"] == name]
        self.assertEqual(len(matches), 1, matches)
        return matches[0]

    def test_duration_keyword_stays_typed(self) -> None:
        self.tracer.emit(Level.INFO, "typed.duration", dur=Dur("dur", 0.012))
        kv = self._event("typed.duration")["kv"]
        self.assertEqual(kv["dur"], 12_000_000)
        self.assertIsInstance(kv["dur"], int)

    def test_field_keyword_keeps_kwarg_name(self) -> None:
        self.tracer.emit(Level.INFO, "rekeyed.duration", dur=Dur("ignored", 0.5))
        kv = self._event("rekeyed.duration")["kv"]
        self.assertEqual(kv["dur"], 500_000_000)
        self.assertNotIn("ignored", kv)

    def test_kwargs_expansion_with_typed_and_scalar_fields(self) -> None:
        kv = {"dur": Dur("dur", 0.001), "n": Int("n", 3), "note": "ok"}
        self.tracer.emit(Level.INFO, "expanded.fields", **kv)
        got = self._event("expanded.fields")["kv"]
        self.assertEqual(got["dur"], 1_000_000)
        self.assertEqual(got["n"], 3)
        self.assertEqual(got["note"], "ok")

    def test_positional_field_still_works(self) -> None:
        self.tracer.emit(Level.INFO, "positional.field", Dur("dur", 0.002), Str("queue", "inbound"))
        got = self._event("positional.field")["kv"]
        self.assertEqual(got["dur"], 2_000_000)
        self.assertEqual(got["queue"], "inbound")

    def test_plain_field_is_not_rewrapped(self) -> None:
        self.tracer.emit(Level.INFO, "plain.field", **{"k": Field("k", "v")})
        got = self._event("plain.field")["kv"]
        self.assertEqual(got["k"], "v")


if __name__ == "__main__":
    unittest.main()
