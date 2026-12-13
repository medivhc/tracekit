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
