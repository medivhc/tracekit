"""Field-budget validation against the event catalog.

Mirrors sdk/go/tracekitx/budget_test.go so the Go and Python SDKs agree on the
budget template and the over-limit rules.
"""

from __future__ import annotations

import pathlib
import unittest

from tracekit_embed import (
    BudgetIssue,
    Level,
    Str,
    default_budget,
    encoded_kv_bytes,
    load_event_catalog,
    parse_event_catalog,
)

CATALOG_PATH = (
    pathlib.Path(__file__).resolve().parents[3] / "testdata" / "event-catalog.json"
)


def _rules(issues):
    return [(issue.rule, issue.warning) for issue in issues]


class BudgetTest(unittest.TestCase):
    def setUp(self) -> None:
        self.catalog = load_event_catalog(CATALOG_PATH)
        self.budget = self.catalog.limits

    def test_default_budget_matches_catalog(self) -> None:
        default = default_budget()
        self.assertEqual(default.event_name_bytes, self.budget.event_name_bytes)
        self.assertEqual(default.kv_bytes, self.budget.kv_bytes)
        self.assertEqual(set(default.levels), set(self.budget.levels))
        self.assertEqual(default.clip_bytes, self.budget.clip_bytes)

    def test_catalog_events_normal_path(self) -> None:
        for project in self.catalog.projects:
            for event in project.events:
                level = event.levels[0] if event.levels else Level.INFO
                fields = tuple(Str(key, "ok") for key in event.kv)
                issues = self.catalog.validate(
                    event.name, level, *fields, project=project.name
                )
                hard = [issue for issue in issues if not issue.warning]
                self.assertEqual(
                    hard, [], "%s/%s: %s" % (project.name, event.name, hard)
                )

    def test_over_limit_event_name(self) -> None:
        name = "a" * (self.budget.event_name_bytes + 1)
        self.assertIn(
            ("event_name_bytes", False),
            _rules(self.budget.validate(name, Level.INFO)),
        )

    def test_over_limit_kv(self) -> None:
        fields = (Str("blob", "x" * self.budget.kv_bytes),)
        self.assertIn(
            ("kv_bytes", False),
            _rules(self.budget.validate("queue.enqueue", Level.INFO, *fields)),
        )

    def test_over_limit_clip(self) -> None:
        fields = (Str("error", "x" * (self.budget.clip_bytes["error"] + 1)),)
        self.assertIn(
            ("clip_bytes", False),
            _rules(self.budget.validate("queue.enqueue", Level.INFO, *fields)),
        )

    def test_unknown_level(self) -> None:
        self.assertIn(
            ("level", False),
            _rules(self.budget.validate("queue.enqueue", "bogus")),
        )

    def test_unknown_event_warning(self) -> None:
        issues = self.catalog.validate("custom.event", Level.INFO)
        self.assertEqual(_rules(issues), [("event_unknown", True)])
        self.assertIsInstance(issues[0], BudgetIssue)

        issues = self.catalog.validate("custom.event", Level.INFO, project="platoon")
        self.assertEqual(_rules(issues), [("event_unknown", True)])

        issues = self.catalog.validate(
            "lifecycle.start", Level.INFO, project="no-such-project"
        )
        self.assertEqual(_rules(issues), [("project_unknown", True)])

    def test_known_event_under_project_is_clean(self) -> None:
        issues = self.catalog.validate(
            "lifecycle.start", Level.INFO, Str("service", "demo"), project="platoon"
        )
        self.assertEqual(issues, [])

    def test_encoded_kv_bytes_matches_expected(self) -> None:
        self.assertEqual(encoded_kv_bytes((Str("k", "v"),)), len('"k":"v"'))
        self.assertEqual(encoded_kv_bytes(()), 0)

    def test_parse_rejects_missing_budget(self) -> None:
        for raw in ("{}", '{"schema":1}', '{"schema":1,"limits":{"event_name_bytes":48}}'):
            with self.assertRaises(ValueError):
                parse_event_catalog(raw)


if __name__ == "__main__":
    unittest.main()
