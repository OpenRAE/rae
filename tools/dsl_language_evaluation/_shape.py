"""Shape, id, and locator primitives for the DSL evaluation checker."""

from __future__ import annotations

from collections.abc import Mapping
from pathlib import Path
from urllib.parse import parse_qsl, urlsplit

from tools.dsl_language_evaluation._keys import HISTORICAL_PACKAGE_MOVES, SENSITIVE_QUERY_KEYS
from tools.policy.common import PolicyFailure, safe_repo_path


def resolve_repository_artifact(repo_root: Path, artifact_path: str) -> Path | None:
    """Resolve an immutable evidence locator through the Python package moves."""

    resolved_path = artifact_path
    for historical_prefix, current_prefix in HISTORICAL_PACKAGE_MOVES:
        if artifact_path == historical_prefix or artifact_path.startswith(f"{historical_prefix}/"):
            resolved_path = f"{current_prefix}{artifact_path[len(historical_prefix) :]}"
            break
    return safe_repo_path(repo_root, resolved_path)


def string_list(value: object, *, non_empty: bool = False) -> list[str] | None:
    if not isinstance(value, list) or (non_empty and not value):
        return None
    if not all(isinstance(item, str) for item in value):
        return None
    return value


def validate_https_locator(locator: object, failures: list[PolicyFailure], source_id: object) -> None:
    if not isinstance(locator, str):
        failures.append(PolicyFailure("dsl-evaluation-source-locator", f"{source_id}: locator must be text"))
        return
    try:
        parsed = urlsplit(locator)
    except ValueError:
        # urlsplit refuses a malformed authority, such as an unclosed IPv6 bracket.
        failures.append(PolicyFailure("dsl-evaluation-source-locator", f"{source_id}: locator must be absolute HTTPS"))
        return
    if parsed.scheme != "https" or not parsed.netloc:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-source-locator",
                f"{source_id}: locator must be absolute HTTPS",
            )
        )
    if parsed.username is not None or parsed.password is not None:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-source-secret",
                f"{source_id}: locator contains URI userinfo",
            )
        )
    query_keys = {key.casefold() for key, _ in parse_qsl(parsed.query, keep_blank_values=True)}
    sensitive = sorted(query_keys & SENSITIVE_QUERY_KEYS)
    if sensitive:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-source-secret",
                f"{source_id}: locator contains secret-bearing query keys {sensitive}",
            )
        )


def protocol_records_by_id(
    protocol: Mapping[str, object],
    field: str,
    id_field: str,
) -> dict[str, Mapping[str, object]]:
    records = protocol.get(field, [])
    if not isinstance(records, list):
        return {}
    return {
        record[id_field]: record
        for record in records
        if isinstance(record, Mapping) and isinstance(record.get(id_field), str)
    }
