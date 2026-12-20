"""Event field-budget validation against the tracekit event catalog.

The catalog in ``testdata/event-catalog.json`` publishes a ``limits`` template:
event names are capped at 48 bytes, one event's encoded kv body at 256 bytes,
levels are enumerated, and SDK helpers clip diagnostic fields. This module
validates an event before it is emitted so CI can catch over-budget fields
without relying on runtime truncation counters.

    from tracekit_embed import Level, Str, load_event_catalog

    catalog = load_event_catalog("testdata/event-catalog.json")
    issues = catalog.validate("queue.enqueue", Level.INFO, Str("flow", "f1"))
    assert not [i for i in issues if not i.warning], issues

The catalog is an acceptance baseline, not a runtime vocabulary: events outside
it are reported as warnings so a project can extend its own vocabulary.
"""

from __future__ import annotations

import json
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional, Tuple, Union

from ._errors import error_value
from ._schema import (
    MAX_EVENT_NAME_BYTES,
    MAX_KV_BYTES,
    Field,
    Level,
    _jsonable,
    try_parse_level,
)

_DEFAULT_LEVELS: Tuple[str, ...] = ("trace", "debug", "info", "warn", "error", "fatal")
_DEFAULT_CLIP_BYTES: Dict[str, int] = {
    "error": 160,
    "http_path": 120,
    "http_remote": 80,
    "http_panic": 160,
}


@dataclass(frozen=True)
class FieldBudget:
    """The catalog's ``limits`` template."""

    event_name_bytes: int = MAX_EVENT_NAME_BYTES
    kv_bytes: int = MAX_KV_BYTES
    levels: Tuple[str, ...] = _DEFAULT_LEVELS
    clip_bytes: Dict[str, int] = field(default_factory=lambda: dict(_DEFAULT_CLIP_BYTES))

    def validate(
        self, event: str, level: "Level | str | int", *fields: Field
    ) -> List["BudgetIssue"]:
        """Validate one event against the field budget.

        Returns hard violations for an over-long event name, an unknown level,
        an encoded kv body over ``kv_bytes``, and any ``clip_bytes`` field over
        its helper limit.
        """
        issues: List[BudgetIssue] = []
        name_bytes = len(event.encode("utf-8"))
        if self.event_name_bytes > 0 and name_bytes > self.event_name_bytes:
            issues.append(
                BudgetIssue(
                    "event_name_bytes",
                    event,
                    "event name is %d bytes, budget is %d"
                    % (name_bytes, self.event_name_bytes),
                )
            )
        parsed = try_parse_level(level)
        wire = parsed.wire if parsed is not None else str(level)
        if self.levels and wire not in self.levels:
            issues.append(
                BudgetIssue(
                    "level",
                    wire,
                    "level %s is not in %s"
                    % (error_value(wire), "/".join(self.levels)),
                )
            )
        if self.kv_bytes > 0:
            size = encoded_kv_bytes(fields)
            if size > self.kv_bytes:
                issues.append(
                    BudgetIssue(
                        "kv_bytes",
                        "",
                        "encoded kv is %d bytes, budget is %d "
                        "(emit would set trunc_kv)" % (size, self.kv_bytes),
                    )
                )
        for item in fields:
            limit = self.clip_bytes.get(item.key)
            if not limit or not isinstance(item.value, str):
                continue
            size = len(item.value.encode("utf-8"))
            if size > limit:
                issues.append(
                    BudgetIssue(
                        "clip_bytes",
                        item.key,
                        "%s is %d bytes, clip budget is %d"
                        % (error_value(item.key), size, limit),
                    )
                )
        return issues


@dataclass(frozen=True)
class BudgetIssue:
    """One finding from a field-budget validation.

    ``warning`` issues describe catalog-baseline drift (an event outside the
    acceptance vocabulary) and should not fail CI by default.
    """

    rule: str
    field: str = ""
    detail: str = ""
    warning: bool = False

    def __str__(self) -> str:
        severity = "warning" if self.warning else "error"
        if self.field:
            return "%s: %s %s: %s" % (
                severity, self.rule, error_value(self.field), self.detail)
        return "%s: %s: %s" % (severity, self.rule, self.detail)


@dataclass(frozen=True)
class CatalogEvent:
    """One acceptance event and its documented levels/kv hints."""

    name: str
    levels: Tuple[str, ...] = ()
    kv: Tuple[str, ...] = ()
    source: str = ""


@dataclass(frozen=True)
class CatalogProject:
    """One downstream project in the event catalog."""

    name: str
    language: str = ""
    pin: str = ""
    doc: str = ""
    events: Tuple[CatalogEvent, ...] = ()


@dataclass(frozen=True)
class EventCatalog:
    """The machine-readable acceptance vocabulary from the event catalog."""

    schema: int
    limits: FieldBudget
    projects: Tuple[CatalogProject, ...] = ()
    event_schema: int = 0
    generated_at: str = ""
    doc: str = ""
    acceptance_snapshot: str = ""
    baseline: str = ""

    def validate(
        self,
        event: str,
        level: "Level | str | int",
        *fields: Field,
        project: Optional[str] = None,
    ) -> List[BudgetIssue]:
        """Validate the budget and warn when the event is outside the baseline.

        With ``project`` set, the warning is scoped to that project's events.
        An unknown project produces a ``project_unknown`` warning and still
        validates the field budget.
        """
        issues = list(self.limits.validate(event, level, *fields))
        if project is not None and not self._has_project(project):
            issues.append(
                BudgetIssue(
                    "project_unknown",
                    project,
                    "project is not in the event catalog",
                    True,
                )
            )
            return issues
        if not self._has_event(project, event):
            scope = "the catalog" if project is None else project
            issues.append(
                BudgetIssue(
                    "event_unknown",
                    event,
                    "event is outside the %s acceptance baseline; "
                    "treat as a project-local extension" % scope,
                    True,
                )
            )
        return issues

    def _has_project(self, name: str) -> bool:
        return any(item.name == name for item in self.projects)

    def _has_event(self, project: Optional[str], event: str) -> bool:
        for item in self.projects:
            if project is not None and item.name != project:
                continue
            if any(candidate.name == event for candidate in item.events):
                return True
        return False


def encoded_kv_bytes(fields: Iterable[Field]) -> int:
    """Return the UTF-8 byte length of the encoded kv object body.

    The body excludes the surrounding braces and uses the same compact JSON
    separators as :func:`tracekit_embed.encode_event`.
    """
    kv: Dict[str, Any] = {}
    for item in fields:
        kv[item.key] = _jsonable(item.value)
    body = json.dumps(kv, ensure_ascii=False, separators=(",", ":"))
    return len(body.encode("utf-8")) - 2


def default_budget() -> FieldBudget:
    """Return the v0.4 field-budget template."""
    return FieldBudget()


def parse_event_catalog(data: "Union[str, bytes]") -> EventCatalog:
    """Decode a catalog document.

    Raises ``ValueError`` when the schema or budget template is missing so a
    malformed file cannot silently disable validation.
    """
    raw = json.loads(data)
    schema = int(raw.get("schema", 0))
    if schema <= 0:
        raise ValueError("event catalog has no schema")
    limits_raw = raw.get("limits") or {}
    limits = FieldBudget(
        event_name_bytes=int(limits_raw.get("event_name_bytes", 0)),
        kv_bytes=int(limits_raw.get("kv_bytes", 0)),
        levels=tuple(limits_raw.get("levels", ())),
        clip_bytes={
            str(key): int(value)
            for key, value in (limits_raw.get("clip_bytes") or {}).items()
        },
    )
    if limits.event_name_bytes <= 0 or limits.kv_bytes <= 0:
        raise ValueError("event catalog has no field budget")
    projects = tuple(
        CatalogProject(
            name=project["name"],
            language=project.get("language", ""),
            pin=project.get("pin", ""),
            doc=project.get("doc", ""),
            events=tuple(
                CatalogEvent(
                    name=event["name"],
                    levels=tuple(event.get("levels", ())),
                    kv=tuple(event.get("kv", ())),
                    source=event.get("source", ""),
                )
                for event in project.get("events", ())
            ),
        )
        for project in raw.get("projects", ())
    )
    return EventCatalog(
        schema=schema,
        event_schema=int(raw.get("event_schema", 0)),
        generated_at=raw.get("generated_at", ""),
        doc=raw.get("doc", ""),
        acceptance_snapshot=raw.get("acceptance_snapshot", ""),
        baseline=raw.get("baseline", ""),
        limits=limits,
        projects=projects,
    )


def load_event_catalog(path: "Union[str, Path]") -> EventCatalog:
    """Read and parse an event catalog file."""
    return parse_event_catalog(Path(path).read_text(encoding="utf-8"))
