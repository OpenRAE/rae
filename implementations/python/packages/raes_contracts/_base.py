"""Dependency-neutral Pydantic mechanics shared by closed OpenRAE contract models."""

from collections.abc import Callable
from typing import Annotated

from pydantic import BaseModel, ConfigDict, Field, GetJsonSchemaHandler
from pydantic.json_schema import JsonSchemaValue
from pydantic_core import CoreSchema

from .digests import SHA256_DIGEST_PATTERN


class ContractModel(BaseModel):
    """Base model for closed-world external contracts."""

    model_config = ConfigDict(extra="forbid")


class FrozenContractModel(ContractModel):
    """Closed contract model whose instances are immutable."""

    model_config = ConfigDict(frozen=True)


NonEmptyString = Annotated[str, Field(min_length=1)]
PrefixedDigestString = Annotated[
    str,
    Field(
        min_length=1,
        pattern=(
            r"^(?:sha256:[A-Fa-f0-9]{64}|sha384:[A-Fa-f0-9]{96}|"
            r"sha512:[A-Fa-f0-9]{128}|blake3:[A-Fa-f0-9]{64})$"
        ),
    ),
]
Sha256DigestString = Annotated[str, Field(pattern=SHA256_DIGEST_PATTERN)]
StrictSha256DigestString = Annotated[str, Field(strict=True, pattern=SHA256_DIGEST_PATTERN)]
Rfc3339DateTimeString = Annotated[
    str,
    Field(
        min_length=1,
        pattern=(
            r"^\d{4}-\d{2}-\d{2}[Tt](?:[01]\d|2[0-3]):[0-5]\d:(?:[0-5]\d|60)"
            r"(?:\.\d+)?(?:[Zz]|[+-](?:[01]\d|2[0-3]):[0-5]\d)$"
        ),
        json_schema_extra={"format": "date-time"},
    ),
]
CalendarDateString = Annotated[str, Field(pattern=r"^\d{4}-\d{2}-\d{2}$")]
HexDigestString = Annotated[str, Field(min_length=1, pattern=r"^[A-Fa-f0-9]+$")]
NonNegativeInteger = Annotated[int, Field(ge=0)]
PositiveInteger = Annotated[int, Field(ge=1)]
UnitIntervalFloat = Annotated[float, Field(gt=0, le=1)]
ClosedUnitIntervalFloat = Annotated[float, Field(ge=0, le=1)]
SemanticProfileId = Annotated[str, Field(pattern=r"^[a-z0-9]+(?:-[a-z0-9]+)*-v[0-9]+$")]
SemanticAssumptionId = Annotated[str, Field(pattern=r"^[a-z0-9]+(?:-[a-z0-9]+)*$")]
ReferenceModelId = Annotated[str, Field(pattern=r"^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$")]
JsonPointerString = Annotated[str, Field(pattern=r"^#(?:/[A-Za-z0-9_.$~-]+)+$")]
JsonInstancePathString = Annotated[str, Field(pattern=r"^#(?:/[A-Za-z0-9_.$~-]+)*$")]
InstancePath = Annotated[str, Field(pattern=r"^[a-z_][a-z0-9_]*(?:\.(?:[a-z_][a-z0-9_]*|\*))*$")]


def resolved_json_schema(core_schema: CoreSchema, handler: GetJsonSchemaHandler) -> JsonSchemaValue:
    """Return the editable definition schema that a model schema hook extends."""

    return handler.resolve_ref_schema(handler(core_schema))


def is_none(value: object) -> bool:
    """Return whether a serialized field is absent because its value is ``None``."""

    return value is None


def is_empty(value: object) -> bool:
    """Return whether a serialized field is absent because its value is falsy."""

    return not value


def drop_absent_fields(
    payload: dict[str, object],
    model: BaseModel,
    *field_names: str,
    absent: Callable[[object], bool] = is_none,
) -> dict[str, object]:
    """Remove each named key from a serialized payload when the model value is absent."""

    for field_name in field_names:
        if absent(getattr(model, field_name)):
            payload.pop(field_name, None)
    return payload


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
    "drop_absent_fields",
    "is_empty",
    "is_none",
    "resolved_json_schema",
]
