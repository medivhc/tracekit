"""Typing and packaging contract for the Python SDK (T18).

The package ships inline annotations, so it must also ship the PEP 561
``py.typed`` marker and keep every function annotated. A missing annotation or
a dropped marker would silently regress IDE/type-checker users even though the
runtime tests still pass.
"""

from __future__ import annotations

import ast
import inspect
import pathlib
import pkgutil
import unittest
from typing import get_args, get_type_hints

import tracekit_embed
from tracekit_embed import AggMode, Reader, Tracer

PACKAGE = pathlib.Path(tracekit_embed.__file__).resolve().parent
PROJECT = PACKAGE.parent
NOT_SELF = {"self", "cls"}


def _functions(tree: ast.AST):
    for node in ast.walk(tree):
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            yield node


class PyTypedTest(unittest.TestCase):
    def test_marker_ships_with_the_package(self) -> None:
        self.assertTrue((PACKAGE / "py.typed").is_file())
        self.assertIsNotNone(pkgutil.get_data("tracekit_embed", "py.typed"))

    def test_pyproject_includes_the_marker(self) -> None:
        body = (PROJECT / "pyproject.toml").read_text(encoding="utf-8")
        self.assertIn("package-data", body)
        self.assertIn("py.typed", body)


class AnnotationTest(unittest.TestCase):
    def test_every_function_is_fully_annotated(self) -> None:
        failures = []
        for path in sorted(PACKAGE.glob("*.py")):
            tree = ast.parse(path.read_text(encoding="utf-8"), str(path))
            for node in _functions(tree):
                args = (
                    list(node.args.posonlyargs)
                    + list(node.args.args)
                    + list(node.args.kwonlyargs)
                )
                if node.args.vararg is not None:
                    args.append(node.args.vararg)
                if node.args.kwarg is not None:
                    args.append(node.args.kwarg)
                missing = [
                    arg.arg
                    for arg in args
                    if arg.arg not in NOT_SELF and arg.annotation is None
                ]
                if missing or node.returns is None:
                    failures.append(
                        "%s:%d %s missing args=%r return=%s"
                        % (
                            path.name,
                            node.lineno,
                            node.name,
                            missing,
                            node.returns is None,
                        )
                    )
        self.assertFalse(failures, "\n".join(failures))

    def test_public_exports_resolve_and_are_unique(self) -> None:
        names = tracekit_embed.__all__
        self.assertEqual(len(names), len(set(names)), "duplicate __all__ entry")
        for name in names:
            with self.subTest(name=name):
                self.assertTrue(hasattr(tracekit_embed, name))

    def test_read_side_helpers_return_concrete_types(self) -> None:
        # ``reader()`` used to be typed as ``Any``; keep the useful annotations.
        def return_annotation(fn: object) -> str:
            return str(inspect.signature(fn).return_annotation)

        self.assertIn("Reader", return_annotation(Tracer.reader))
        self.assertIn("Event", return_annotation(Tracer.query))
        self.assertIn("Event", return_annotation(Tracer.scan))
        self.assertIn("AggResult", return_annotation(Tracer.aggregate))
        for fn in (Tracer.reader, Tracer.query, Tracer.scan, Tracer.aggregate):
            self.assertNotIn("Any", return_annotation(fn))
        self.assertTrue(callable(Reader.__call__))
        self.assertNotEqual(
            inspect.signature(Reader.__call__).return_annotation,
            inspect.Signature.empty,
        )

    def test_aggregate_modes_use_the_typed_alias(self) -> None:
        self.assertEqual(get_args(AggMode), (
            "count", "sum", "avg", "p50", "p90", "p95", "p99"))
        for fn in (Reader.aggregate, Reader.aggregate_groups,
                   Tracer.aggregate, Tracer.aggregate_groups):
            with self.subTest(fn=fn.__qualname__):
                self.assertEqual(
                    get_args(get_type_hints(fn)["mode"]),
                    ("count", "sum", "avg", "p50", "p90", "p95", "p99"),
                )


if __name__ == "__main__":
    unittest.main()
