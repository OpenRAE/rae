"""Shared shape, digest, and JSON-pointer primitives for coverage validation."""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from pathlib import Path
from urllib.parse import parse_qsl, urlsplit

from raes_contracts.digests import sha256_hasher, sha256_hex
from raes_contracts.errors import InvalidInputError
from raes_contracts.json_pointer import array_index, unescape_token
from raes_contracts.json_serialization import sorted_json_text_unicode

from tools.policy.common import PolicyFailure
from tools.policy.record_shape import valid_id
from tools.specification_coverage._keys import MAX_CATALOG_ITEMS, SENSITIVE_QUERY_KEYS


def bounded_list(
    value: object,
    failures: list[PolicyFailure],
    *,
    rule_id: str,
    label: str,
    path: str,
    maximum: int = MAX_CATALOG_ITEMS,
) -> list[object]:
    if not isinstance(value, list):
        failures.append(PolicyFailure(rule_id, f"{label} must be a list", path))
        return []
    if len(value) > maximum:
        failures.append(PolicyFailure(rule_id, f"{label} exceeds {maximum} entries", path))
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
    result: set[str] = set()
    for index, record in enumerate(records):
        if not isinstance(record, dict):
            continue
        value = record.get(field)
        if not valid_id(value):
            failures.append(PolicyFailure(rule_id, f"{label}[{index}].{field} is invalid", path))
        elif value in result:
            failures.append(PolicyFailure(rule_id, f"duplicate {label} id {value!r}", path))
        else:
            result.add(value)
    return result


def _sha256_python_tree(path: Path) -> str:
    digest = sha256_hasher()
    files = sorted(candidate for candidate in path.rglob("*.py") if candidate.is_file())
    if not files:
        raise InvalidInputError(f"implementation surface {path} contains no Python files")
    for candidate in files:
        if candidate.is_symlink():
            raise InvalidInputError(f"implementation surface contains symlink {candidate}")
        relative = candidate.relative_to(path).as_posix().encode("utf-8")
        digest.update(relative)
        digest.update(b"\0")
        with candidate.open("rb") as handle:
            for block in iter(lambda: handle.read(64 * 1024), b""):
                digest.update(block)
        digest.update(b"\0")
    return digest.hexdigest()


def json_sha256(value: object) -> str | None:
    """Return the digest of the canonical JSON text, or None when the text has no UTF-8 form."""
    text = sorted_json_text_unicode(value)
    try:
        encoded = text.encode("utf-8")
    except UnicodeEncodeError:
        # An unpaired surrogate from a JSON escape has no UTF-8 form, so no digest can bind the value.
        return None
    return sha256_hex(encoded)


def validate_https_locator(locator: object) -> bool:
    if not isinstance(locator, str) or len(locator) > 2048:
        return False
    try:
        parsed = urlsplit(locator)
    except ValueError:
        # urlsplit() refuses a malformed authority, such as an unclosed IPv6 bracket.
        return False
    return (
        parsed.scheme == "https"
        and bool(parsed.hostname)
        and not parsed.username
        and not parsed.password
        and not any(key.lower() in SENSITIVE_QUERY_KEYS for key, _ in parse_qsl(parsed.query))
    )


_POINTER_MISS = object()


def _pointer_step(current: object, segment: str) -> object:
    if isinstance(current, Mapping):
        return current.get(segment, _POINTER_MISS)
    if isinstance(current, Sequence) and not isinstance(current, (str, bytes, bytearray)):
        index = array_index(segment, len(current))
        return current[index] if index is not None else _POINTER_MISS
    return _POINTER_MISS


def json_pointer_get(payload: object, pointer: object) -> tuple[bool, object | None]:
    if not isinstance(pointer, str) or not pointer.startswith("/"):
        return False, None
    current: object = payload
    for raw_segment in pointer[1:].split("/"):
        segment = unescape_token(raw_segment)
        current = _pointer_step(current, segment)
        if current is _POINTER_MISS:
            return False, None
    return True, current
