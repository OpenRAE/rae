"""Shape checks of authored JSON records that report ``PolicyFailure`` (ADR-123).

The related-work, DSL language-evaluation, specification-coverage and formal
semantic-validation checkers read authored JSON. These functions check one
shape rule each and append a failure with the caller's rule, label and path.
A caller that reports a rule with other words keeps its own function.
"""

from __future__ import annotations

import re
from collections.abc import Container, Hashable, Iterable, Mapping, Sequence

from tools.policy.common import PolicyFailure

#: Lowercase identifier made of hyphen-separated alphanumeric words.
ID_RE = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")


def valid_id(value: object) -> bool:
    return isinstance(value, str) and bool(ID_RE.fullmatch(value))


def bounded_text(value: object, *, maximum: int = 6000) -> bool:
    """Return whether ``value`` is non-blank text of at most ``maximum`` characters."""

    return isinstance(value, str) and bool(value.strip()) and len(value) <= maximum


# Authored JSON can put a list or an object where an identifier is expected. Such a value
# has no hash, so these helpers treat it as an unknown value instead of a crash.
def hashable(value: object) -> bool:
    """Return whether an authored value can be a set member or a mapping key."""
    return isinstance(value, Hashable)


def member(value: object, collection: Container[object]) -> bool:
    """Return whether an authored value is in a set or a mapping; an unhashable value never is."""
    return isinstance(value, Hashable) and value in collection


def members(value: object) -> Iterable[object]:
    """Return the members of an authored container; a scalar has no members."""
    return value if isinstance(value, Iterable) else ()


def exact_keys(
    value: object,
    expected: set[str],
    failures: list[PolicyFailure],
    *,
    rule_id: str,
    label: str,
    path: str,
) -> bool:
    """Require an object whose field names are exactly ``expected``."""

    if not isinstance(value, dict):
        failures.append(PolicyFailure(rule_id, f"{label} must be an object", path))
        return False
    actual = set(value)
    if actual != expected:
        failures.append(
            PolicyFailure(
                rule_id,
                f"{label} fields must exactly match {sorted(expected)}; got {sorted(actual)}",
                path,
            )
        )
        return False
    return True


def bounded_list(
    value: object,
    limit: int,
    failures: list[PolicyFailure],
    *,
    rule_id: str,
    label: str,
    path: str,
) -> list[object]:
    """Return ``value`` when it is a list of at most ``limit`` entries; otherwise report it and return []."""

    if not isinstance(value, list):
        failures.append(PolicyFailure(rule_id, f"{label} must be a list", path))
        return []
    if len(value) > limit:
        failures.append(PolicyFailure(rule_id, f"{label} exceeds the {limit}-entry limit", path))
        return []
    return value


def record_ids(
    records: Sequence[object],
    field: str,
    failures: list[PolicyFailure],
    *,
    rule_id: str,
    label: str,
    path: str,
) -> set[str]:
    """Return the valid ``field`` identifiers of the object records; report invalid and duplicate ones."""

    result: set[str] = set()
    duplicates: set[str] = set()
    for record in records:
        if not isinstance(record, Mapping):
            continue
        value = record.get(field)
        if not valid_id(value):
            failures.append(PolicyFailure(rule_id, f"{label} has invalid {field} {value!r}", path))
            continue
        if value in result:
            duplicates.add(value)
        result.add(value)
    if duplicates:
        failures.append(PolicyFailure(rule_id, f"duplicate {label} ids: {sorted(duplicates)}", path))
    return result


def string_list(value: object) -> list[str] | None:
    """Return a copy of ``value`` when it is a list of strings; otherwise None.

    A list with a non-string element is refused, so a gate never coerces ``[ASR-517, 17]``
    into strings and keeps passing. An empty list passes this shape check.
    """

    if not isinstance(value, list):
        return None
    if not all(isinstance(item, str) for item in value):
        return None
    return list(value)


def non_empty_string_list(value: object) -> list[str] | None:
    """Return a copy of ``value`` when it is a list of non-empty strings; otherwise None."""

    if not isinstance(value, list):
        return None
    if not all(isinstance(item, str) and item for item in value):
        return None
    return list(value)
