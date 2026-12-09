"""Public path for the shared contract base types, and RFC3339/digest helpers."""

from __future__ import annotations

from collections.abc import Mapping

from raes_contracts._base import (
    CalendarDateString,
    ClosedUnitIntervalFloat,
    ContractModel,
    FrozenContractModel,
    HexDigestString,
    InstancePath,
    JsonInstancePathString,
    JsonPointerString,
    NonEmptyString,
    NonNegativeInteger,
    PositiveInteger,
    PrefixedDigestString,
    ReferenceModelId,
    Rfc3339DateTimeString,
    SemanticAssumptionId,
    SemanticProfileId,
    Sha256DigestString,
    StrictSha256DigestString,
    UnitIntervalFloat,
    drop_absent_fields,
    is_empty,
    is_none,
    resolved_json_schema,
)
from raes_contracts.timestamps import parse_rfc3339_datetime

_CHECKSUM_VALUE_PATTERNS = {
    "sha256": r"^[A-Fa-f0-9]{64}$",
    "sha384": r"^[A-Fa-f0-9]{96}$",
    "sha512": r"^[A-Fa-f0-9]{128}$",
    "blake3": r"^[A-Fa-f0-9]{64}$",
}


_RAES_SEMANTIC_INVARIANT_PROFILE_URI = "https://openrae.github.io/rae/schemas/semantic-invariants/v1"


def casefold_digest(digest: str | None) -> str | None:
    """Return the case-insensitive comparison form of an optional digest string."""

    return digest.casefold() if digest is not None else None


def _payload_get(payload: object, field_name: str) -> object:
    if isinstance(payload, Mapping):
        return payload.get(field_name)
    return getattr(payload, field_name, None)


def _validate_rfc3339_payload_field(payload: object, field_name: str) -> None:
    value = _payload_get(payload, field_name)
    if value is not None:
        parse_rfc3339_datetime(field_name, value)


def _validate_artifact_collection_created_at(field_name: str, artifacts: object) -> None:
    for index, artifact in enumerate(artifacts or []):
        created_at = _payload_get(artifact, "created_at")
        if created_at is not None:
            parse_rfc3339_datetime(f"{field_name}/{index}/created_at", created_at)


__all__ = [
    "CalendarDateString",
    "ClosedUnitIntervalFloat",
    "ContractModel",
    "FrozenContractModel",
    "HexDigestString",
    "InstancePath",
    "JsonInstancePathString",
    "JsonPointerString",
    "NonEmptyString",
    "NonNegativeInteger",
    "PositiveInteger",
    "PrefixedDigestString",
    "ReferenceModelId",
    "Rfc3339DateTimeString",
    "SemanticAssumptionId",
    "SemanticProfileId",
    "Sha256DigestString",
    "StrictSha256DigestString",
    "UnitIntervalFloat",
    "casefold_digest",
    "drop_absent_fields",
    "is_empty",
    "is_none",
    "resolved_json_schema",
]
