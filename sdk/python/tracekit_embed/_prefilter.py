"""Conservative header prefilter for the Python read SDK (T-57).

This mirrors the Go core prefilter added by T-56: when a :class:`QueryFilter`
constrains fields outside ``kv``, canonical NDJSON lines can be rejected before
:func:`tracekit_embed.decode_line` runs ``json.loads``. It is a pure
optimization: ``reject`` returning ``False`` means "decode normally", never
"matches".

Only the exact canonical wire shape written by the Go and Python encoders is
eligible. Any whitespace, key reordering, unknown/duplicate key, escaped or
non-ASCII header value, non-flat ``kv`` object, malformed syntax or
undecidable field takes the full decoder path. That keeps ``path:line``
diagnostics, ``skip_bad`` accounting, ``ScanStats``, unusual input handling and
all output bytes identical to an unfiltered scan.
"""

from __future__ import annotations

import re
from typing import TYPE_CHECKING, Dict, Optional, Pattern, Tuple

from ._schema import Level

if TYPE_CHECKING:  # pragma: no cover - typing only
    from ._read import QueryFilter

# A header string is plain ASCII with no JSON escapes/control characters. The
# read side falls back to json.loads for anything else so escape handling,
# Unicode and case folding stay in one place.
_SIMPLE = rb'[^"\\\x00-\x1f\x80-\xff]*'

# kv may contain escaped ASCII strings/keys, numbers, booleans or null, but
# only as a flat object. Nested values or raw non-ASCII bytes fall back.
_JSON_STR = (
    rb'"(?:[^"\\\x00-\x1f\x80-\xff]|\\["\\/bfnrt]|\\u[0-9a-fA-F]{4})*"'
)
# Bound integer digits well below CPython's int-string safety limit so a
# rejected line is guaranteed to decode under json.loads() on modern Pythons;
# longer numbers fall back to the full decoder.
_NUM = rb'-?(?:0|[1-9][0-9]{0,63})(?:\.[0-9]{1,64})?(?:[eE][+-]?[0-9]{1,4})?'
_INT = rb'-?(?:0|[1-9][0-9]{0,63})'
_VAL = rb'(?:' + _JSON_STR + rb'|true|false|null|' + _NUM + rb')'
_KV_ENTRY = rb'(?:' + _JSON_STR + rb':' + _VAL + rb')'
_KV = rb'\{(?:' + _KV_ENTRY + rb'(?:,' + _KV_ENTRY + rb')*)?\}'

_CANONICAL_HEADER = re.compile(
    rb'\{"v":1,"ts":"(?P<ts>' + _SIMPLE + rb')"'
    rb',"ts_ns":(?P<ts_ns>' + _INT + rb')'
    rb',"level":"(?P<level>[a-z]+)"'
    rb',"trace":"(?P<trace>0x[0-9a-fA-F]+|[0-9]+)"'
    rb',"span":"(?P<span>0x[0-9a-fA-F]+|[0-9]+)"'
    rb',"parent":"(?P<parent>0x[0-9a-fA-F]+|[0-9]+)"'
    rb',"event":"(?P<event>' + _SIMPLE + rb')"'
    rb',"kv":'
)
_CANONICAL_TAIL = re.compile(
    _KV + rb'(?:,"trunc_(?:kv|name)":(?:true|false))*\}'
)

# Mirrors try_parse_level() after its strip().lower() for the lowercase ASCII
# subset matched by the regex. Unknown spellings fall back to decode_line(),
# which supplies the default INFO level.
_LEVEL_BYTES: Dict[bytes, Level] = {
    b"trace": Level.TRACE,
    b"debug": Level.DEBUG,
    b"info": Level.INFO,
    b"warn": Level.WARN,
    b"warning": Level.WARN,
    b"error": Level.ERROR,
    b"err": Level.ERROR,
    b"fatal": Level.FATAL,
    b"critical": Level.FATAL,
    b"crit": Level.FATAL,
}

_EVENT_EXACT = 1
_EVENT_STAR_GLOB = 2
_EVENT_FALLBACK = 3
_EVENT_UNDECIDABLE = 4


def has_header_filter(f: "QueryFilter") -> bool:
    """Return true when f constrains a field outside ``kv``."""
    return (
        f.since_ns is not None
        or f.until_ns is not None
        or f.min_level_value is not None
        or bool(f.levels_value)
        or f.trace_id is not None
        or f.span_id is not None
        or f.parent_id is not None
        or bool(f.event)
    )


def _parse_canonical_id(raw: bytes) -> Optional[int]:
    """Parse the canonical id subset or return None to fall back."""
    if not raw:
        return None
    if raw[:2] == b"0x":
        digits = raw[2:]
        if not digits or any(c not in b"0123456789abcdefABCDEF" for c in digits):
            return None
        value = int(digits, 16)
    else:
        if any(c < 0x30 or c > 0x39 for c in raw):
            return None
        value = int(raw, 10)
    if value > 0xFFFFFFFFFFFFFFFF:
        return None
    return value


class HeaderPrefilter:
    """Prepared header-filter state shared by every line in one scan."""

    __slots__ = (
        "since",
        "until",
        "min_level",
        "levels",
        "trace",
        "span",
        "parent",
        "event_mode",
        "event_expected",
        "event_regex",
        "event_pattern",
        "_match_event_fallback",
    )

    def __init__(self, f: "QueryFilter") -> None:
        self.since = f.since_ns
        self.until = f.until_ns
        self.min_level = f.min_level_value
        self.levels: Tuple[Level, ...] = tuple(f.levels_value)
        self.trace = f.trace_id
        self.span = f.span_id
        self.parent = f.parent_id
        self.event_mode = 0
        self.event_expected: Optional[bytes] = None
        self.event_regex: Optional[Pattern[bytes]] = None
        self.event_pattern = ""
        self._match_event_fallback = None

        pattern = f.event
        if not pattern:
            return
        if not isinstance(pattern, str):
            self.event_mode = _EVENT_UNDECIDABLE
            return
        self.event_pattern = pattern
        try:
            encoded = pattern.encode("utf-8")
        except UnicodeEncodeError:
            self.event_mode = _EVENT_UNDECIDABLE
            return
        if not any(ch in pattern for ch in "*?["):
            # match_event_name() with no glob character is plain equality.
            self.event_mode = _EVENT_EXACT
            self.event_expected = encoded
            return
        if "*" in pattern and not any(ch in pattern for ch in "?[\\"):
            # Simple *-only globs (the common ``http.*``/``queue.*`` shape):
            # Go path.Match semantics allow * to match any run not containing
            # '/', which is exactly [^/]* here.
            self.event_mode = _EVENT_STAR_GLOB
            parts = encoded.split(b"*")
            self.event_regex = re.compile(
                b"\\A" + b"[^/]*".join(re.escape(part) for part in parts) + b"\\Z"
            )
            return
        # '?'/'['/backslash patterns use the same recursive matcher as
        # match_event_name so their edge-case semantics cannot drift.
        from ._read import match_event_name

        self.event_mode = _EVENT_FALLBACK
        self._match_event_fallback = match_event_name

    def reject(self, raw: bytes) -> bool:
        """Return true only when raw is canonical NDJSON proven not to match."""
        match = _CANONICAL_HEADER.match(raw)
        if match is None:
            return False
        tail_pos = match.end()

        if self.min_level is not None or self.levels:
            level = _LEVEL_BYTES.get(match.group("level"))
            if level is None:
                return False
            if ((self.min_level is not None and level < self.min_level)
                    or (self.levels and level not in self.levels)):
                return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None

        mode = self.event_mode
        if mode:
            name = match.group("event")
            if mode == _EVENT_EXACT:
                if name != self.event_expected:
                    return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None
            elif mode == _EVENT_STAR_GLOB:
                if self.event_regex.fullmatch(name) is None:  # type: ignore[union-attr]
                    return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None
            elif mode == _EVENT_FALLBACK:
                if not self._match_event_fallback(  # type: ignore[misc]
                    self.event_pattern, name.decode("ascii")
                ):
                    return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None
            else:
                # A non-string/undecodable event filter is not worth proving
                # anything about; let decode_line + match apply it.
                return False

        if self.since is not None or self.until is not None:
            try:
                ts_ns = int(match.group("ts_ns"))
            except ValueError:
                return False
            # decode_line() falls back to parsing ts when ts_ns == 0 and ts is
            # non-empty; leave those lines to the full decoder.
            if ts_ns == 0 and match.group("ts"):
                return False
            if ((self.since is not None and ts_ns < self.since)
                    or (self.until is not None and ts_ns > self.until)):
                return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None

        for key, wanted in (
            ("trace", self.trace),
            ("span", self.span),
            ("parent", self.parent),
        ):
            if wanted is None:
                continue
            value = _parse_canonical_id(match.group(key))
            if value is None:
                return False
            if value != wanted:
                return _CANONICAL_TAIL.fullmatch(raw, tail_pos) is not None
        return False


def make_header_prefilter(f: "QueryFilter") -> Optional[HeaderPrefilter]:
    """Build a prefilter when f has any header constraint, else None."""
    if not has_header_filter(f):
        return None
    return HeaderPrefilter(f)
