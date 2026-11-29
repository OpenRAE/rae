"""Shape, digest, and id primitives for formal validation."""

from __future__ import annotations

import json
from collections.abc import Hashable, Mapping, Sequence
from pathlib import Path
from typing import TypeGuard

from raes_contracts.digests import sha256_hex
from raes_contracts.json_serialization import sorted_json_text_unicode

from tools.policy.common import PolicyFailure
from tools.policy.record_shape import ID_RE


def is_sequence(value: object) -> TypeGuard[Sequence[object]]:
    return isinstance(value, Sequence) and not isinstance(value, (str, bytes, bytearray))


def lookup(mapping: Mapping[object, object], key: object) -> object:
    """Return the mapping entry for an authored key, or None when the key is absent or unhashable."""
    return mapping.get(key) if isinstance(key, Hashable) else None


def closed_object(
    value: object,
    expected_keys: set[str],
    *,
    rule_id: str,
    label: str,
    failures: list[PolicyFailure],
    path: str,
) -> bool:
    if not isinstance(value, Mapping):
        failures.append(PolicyFailure(rule_id, f"{label} must be an object", path))
        return False
    keys = set(value)
    if keys != expected_keys:
        failures.append(
            PolicyFailure(
                rule_id,
                f"{label} must use the closed key set; missing={sorted(expected_keys - keys)!r}, "
                f"unknown={sorted(keys - expected_keys)!r}",
                path,
            )
        )
        return False
    return True


def nonempty_string(value: object) -> bool:
    return isinstance(value, str) and bool(value.strip())


def string_list(value: object, *, nonempty: bool = True) -> bool:
    if not isinstance(value, Sequence) or isinstance(value, (str, bytes, bytearray)):
        return False
    return (not nonempty or bool(value)) and all(nonempty_string(item) for item in value)


def stable_ids(items: object, key: str) -> tuple[set[str], bool]:
    if not isinstance(items, Sequence) or isinstance(items, (str, bytes, bytearray)):
        return set(), False
    values: list[str] = []
    for item in items:
        valid = isinstance(item, Mapping) and nonempty_string(item.get(key))
        value = str(item[key]) if valid else ""
        if not valid or not ID_RE.fullmatch(value):
            return set(), False
        values.append(value)
    return set(values), len(values) == len(set(values))


def digest(value: object) -> str:
    payload = sorted_json_text_unicode(value, default=str).encode("utf-8")
    return sha256_hex(payload)


def diagnostic_payload(exc: Exception, repo_root: Path) -> object:
    errors = getattr(exc, "errors", None)
    payload: object = errors if errors is not None else str(exc)
    rendered = json.dumps(payload, ensure_ascii=False, sort_keys=True, default=str)
    return rendered.replace(str(repo_root.resolve()), "<repo>")
