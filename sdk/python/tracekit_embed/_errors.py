"""Exception hierarchy for the Python tracekit embed SDK.

Every error the SDK raises on purpose is a :class:`TracekitError`, so a service
can catch the whole family with one ``except`` while still handling individual
failures. The concrete classes keep their historical builtin bases so existing
``except ValueError`` / ``except RuntimeError`` code keeps working:

``TracekitError``
    ``Exception`` base for all SDK errors.
``ErrInvalidConfig`` (``TracekitError``, ``ValueError``)
    Invalid tracer configuration or ``<PREFIX>_TRACE*`` environment variable.
``ErrClosed`` (``TracekitError``, ``RuntimeError``)
    ``flush()`` called after ``close()``.
``QueryError`` (``TracekitError``, ``ValueError``)
    A segment cannot be read or a read-side filter is invalid.

Catch a specific class when the fix depends on the failure, or
``TracekitError`` when the service only needs "tracekit failed":

    from tracekit_embed import QueryError, TracekitError

    try:
        events = reader.query()
    except QueryError:
        ...  # bad segment/filter: repair the data or the query
    except TracekitError:
        ...  # any other SDK error
"""

from __future__ import annotations

from typing import Any

# MAX_ERROR_VALUE_BYTES matches the Go core's diagnostic budget. Values that a
# caller supplied and that are echoed because they were invalid are clipped to
# this many UTF-8 bytes; filesystem paths and segment contents are not clipped,
# because an error that cannot name the file is harder to act on.
MAX_ERROR_VALUE_BYTES = 120


def _clip_utf8(text: str, limit: int) -> str:
    raw = text.encode("utf-8")
    if len(raw) <= limit:
        return text
    return raw[:limit].decode("utf-8", "ignore")


def error_value(value: Any) -> str:
    """Render a user-supplied value for an error message, bounded in size.

    Short values render exactly like ``repr(value)``, so existing messages and
    doctests keep their wording. Longer values are clipped to
    :data:`MAX_ERROR_VALUE_BYTES` and marked with ``...`` so one malformed
    megabyte-sized argument cannot turn an error into a megabyte of logs.

    >>> error_value("loud")
    "'loud'"
    >>> error_value("x" * 200).endswith("...'")
    True
    >>> "..." in error_value(10 ** 5000)
    True
    """
    try:
        text = value if isinstance(value, str) else repr(value)
    except ValueError:
        # Python 3.11+ refuses int<->str conversions above
        # sys.int_max_str_digits. Render a bounded placeholder instead of
        # letting that builtin error escape before we can clip the value.
        if isinstance(value, int):
            text = "<int with %d bits...>" % value.bit_length()
        else:
            text = "<%s...>" % type(value).__name__
        return repr(text)
    if len(text.encode("utf-8")) <= MAX_ERROR_VALUE_BYTES:
        return repr(value)
    clipped = _clip_utf8(text, MAX_ERROR_VALUE_BYTES - 3) + "..."
    return repr(clipped)


class TracekitError(Exception):
    """Base class for every exception raised by :mod:`tracekit_embed`."""


class ErrClosed(TracekitError, RuntimeError):
    """Raised by ``flush()`` after ``close()``.

    Mirrors Go ``tracekit.ErrClosed``. Subclasses ``RuntimeError`` so older
    Python callers that caught the builtin keep working.
    """


class ErrInvalidConfig(TracekitError, ValueError):
    """Raised for invalid tracer configuration.

    Mirrors ``tracekitx.ErrInvalidConfig`` so Go and Python callers can handle
    startup failures the same way. It subclasses ``ValueError`` to stay
    backward compatible with earlier Python SDK releases.
    """


class QueryError(TracekitError, ValueError):
    """Raised when a segment cannot be read or a filter is invalid.

    Subclasses ``ValueError`` because the historical read SDK raised it for
    invalid filters as well as malformed segments.
    """


class ExportError(TracekitError, RuntimeError):
    """Raised when a streaming export cannot be written.

    Covers unknown formats/CSV columns, a nil stream, an existing target
    without ``overwrite=True`` and cancellation between events. Mirrors the
    errors returned by Go ``tracekit.Export``/``ExportFile`` while keeping
    malformed-segment failures as :class:`QueryError`.
    """


class BridgeError(TracekitError, RuntimeError):
    """Raised when the SQLite bridge cannot open, sync or query its database.

    Mirrors the errors returned by the Go ``bridge`` package. Invalid query
    filters still raise :class:`QueryError`, and malformed NDJSON lines are
    skipped during ``sync`` exactly like the Go ingester.
    """
