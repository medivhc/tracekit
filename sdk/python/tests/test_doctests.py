"""Run the SDK's module-level doctests (P27).

The read/write helpers document their filters, sizes and durations with real
examples. ``doctest`` keeps those examples honest: a changed return type or a
reworded error turns the docs into a failing test instead of stale prose.
"""

from __future__ import annotations

import doctest
import unittest

import tracekit_embed
from tracekit_embed import _errors, _read, _tracer

# Modules that intentionally carry executable examples.
DOCUMENTED = (_errors, _read, _tracer)


class DoctestTest(unittest.TestCase):
    def test_documented_modules_have_examples(self) -> None:
        for module in DOCUMENTED:
            with self.subTest(module=module.__name__):
                finder = doctest.DocTestFinder()
                examples = [
                    example
                    for test in finder.find(module)
                    for example in test.examples
                ]
                self.assertTrue(examples, "%s has no doctests" % module.__name__)

    def test_module_examples_pass(self) -> None:
        for module in DOCUMENTED + (tracekit_embed,):
            with self.subTest(module=module.__name__):
                result = doctest.testmod(module, verbose=False)
                self.assertEqual(
                    result.failed, 0, "%s doctest failed" % module.__name__
                )


if __name__ == "__main__":
    unittest.main()
