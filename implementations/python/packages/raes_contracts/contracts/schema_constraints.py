"""Contract JSON-schema constraint helpers and the OpenRAE semantic-invariant profile models.

The SDL schema transforms are in ``raes.schema_contributions``, and the schema
composition with its annotation checks is in ``raes_schemas`` (ADR-121).
"""

from __future__ import annotations

from copy import deepcopy
from typing import Any, Literal

from pydantic import Field

from ..addressing import COMPILED_ADDRESS_JSON_SCHEMA
from ..concept_binding_scopes import (
    BACKEND_CONCEPT_BINDING_SCOPES,
    PARTICIPANT_IMPLEMENTATION_CONCEPT_BINDING_SCOPES,
    PROCESSOR_CONCEPT_BINDING_SCOPES,
)
from ..identifiers import portable_property_names_schema
from ..planning import PLAN_ADDRESS_ROOT_BY_DOMAIN, PLAN_RESOURCE_TYPES_BY_DOMAIN, RuntimeDomain
from .base import (
    _RAES_SEMANTIC_INVARIANT_PROFILE_URI,
    ContractModel,
    JsonInstancePathString,
    NonEmptyString,
)
from .guest_wall_clock import GuestWallClockRequestModel
from .schema_invariants import _DEFS_KEY


def attach_instantiation_request_identifier_constraints(contract_id: str, schema: dict[str, Any]) -> None:
    """Constrain instantiation-request parameter names to portable identifiers."""

    if contract_id != "scenario-instantiation-request-v1":
        return
    parameters = schema.get("properties", {}).get("parameters")
    if isinstance(parameters, dict):
        parameters["propertyNames"] = portable_property_names_schema()


def _schema_id_for_contract_id(contract_id: str) -> str:
    if contract_id == "raes-semantic-invariants-v1":
        return _RAES_SEMANTIC_INVARIANT_PROFILE_URI
    return f"https://openrae.github.io/rae/schemas/{contract_id}.json"


def attach_json_schema_metadata(contract_id: str, json_schema: dict[str, Any]) -> None:
    json_schema.setdefault("$schema", _JSON_SCHEMA_DRAFT_2020_12)
    json_schema.setdefault("$id", _schema_id_for_contract_id(contract_id))


def attach_compiled_address_map_constraints(contract_id: str, json_schema: dict[str, Any]) -> None:
    if contract_id != "runtime-snapshot-v1":
        return
    entries = json_schema.get("properties", {}).get("entries")
    if not isinstance(entries, dict):
        return
    entries["propertyNames"] = deepcopy(COMPILED_ADDRESS_JSON_SCHEMA)
    entries["additionalProperties"] = False


_PLAN_CONTRACT_DOMAIN = {
    "backend-realization-preparation-v1": RuntimeDomain.PROVISIONING,
    "provisioning-plan-v1": RuntimeDomain.PROVISIONING,
    "orchestration-plan-v1": RuntimeDomain.ORCHESTRATION,
    "evaluation-plan-v1": RuntimeDomain.EVALUATION,
}


def attach_plan_identity_constraints(contract_id: str, json_schema: dict[str, Any]) -> None:
    domain = _PLAN_CONTRACT_DOMAIN.get(contract_id)
    if domain is None:
        return
    model_name = (
        "PreparationOperationModel" if contract_id == "backend-realization-preparation-v1" else "PlanOperationModel"
    )
    operation = json_schema.get(_DEFS_KEY, {}).get(model_name)
    if not isinstance(operation, dict):
        return
    properties = operation.get("properties", {})
    if domain is not RuntimeDomain.PROVISIONING and "profile_bindings" in properties:
        properties["profile_bindings"]["maxItems"] = 0
    address = properties.get("address")
    resource_type = properties.get("resource_type")
    if isinstance(address, dict):
        address.setdefault("allOf", []).append({"pattern": rf"^{PLAN_ADDRESS_ROOT_BY_DOMAIN[domain]}\."})
    if isinstance(resource_type, dict):
        resource_type["enum"] = sorted(PLAN_RESOURCE_TYPES_BY_DOMAIN[domain])
    if contract_id == "provisioning-plan-v1":
        _attach_guest_wall_clock_request(json_schema[_DEFS_KEY], operation)


def _attach_guest_wall_clock_request(definitions: dict[str, Any], operation: dict[str, Any]) -> None:
    request = GuestWallClockRequestModel.model_json_schema()
    definitions.update(request.pop(_DEFS_KEY))
    request["allOf"] = [
        {
            "if": {"required": [field], "properties": {field: {"type": "object"}}},
            "then": {"required": [companion], "properties": {companion: {"type": "object"}}},
        }
        for field, companion in (("mapping", "source_domain"), ("source_domain", "mapping"))
    ]
    definitions["GuestWallClockRequestModel"] = request
    authored = {
        "required": ["spec"],
        "properties": {
            "spec": {
                "type": "object",
                "required": ["node"],
                "properties": {"node": {"type": "object", "required": ["guest_wall_clock"]}},
            }
        },
    }
    resolved = {"required": ["guest_wall_clock"]}
    authored_member = {
        "type": "object",
        "required": ["clock_ref"],
        "properties": {
            "clock_ref": {"type": "string", "minLength": 1},
            "mapping_ref": {"type": ["string", "null"], "minLength": 1},
        },
    }
    operation.setdefault("allOf", []).append(
        {
            "if": {"properties": {"action": {"not": {"const": "delete"}}}},
            "then": {
                "properties": {
                    "payload": {
                        "properties": {
                            "guest_wall_clock": {"$ref": "#/$defs/GuestWallClockRequestModel"},
                            "spec": {"properties": {"node": {"properties": {"guest_wall_clock": authored_member}}}},
                        },
                        "allOf": [{"if": authored, "then": resolved}, {"if": resolved, "then": authored}],
                    }
                },
                "if": {"properties": {"resource_type": {"not": {"const": "node"}}}},
                "then": {"properties": {"payload": {"not": {"required": ["guest_wall_clock"]}}}},
            },
        }
    )


_SEMANTIC_PROFILE_PHASE_ALLOWED_BINDING_SCOPES = {
    "authoring": frozenset(),
    "exchange": frozenset(),
    "processing": PROCESSOR_CONCEPT_BINDING_SCOPES,
    "execution": BACKEND_CONCEPT_BINDING_SCOPES | PARTICIPANT_IMPLEMENTATION_CONCEPT_BINDING_SCOPES,
}


_JSON_SCHEMA_KEY = "$schema"


_JSON_SCHEMA_DRAFT_2020_12 = "https://json-schema.org/draft/2020-12/schema"


_RAES_SEMANTIC_INVARIANTS_SCHEMA_VERSION = "raes-semantic-invariants/v1"


class RaesSemanticInvariantInputModel(ContractModel):
    """Input contract and instance path required by one OpenRAE semantic invariant."""

    contract_id: NonEmptyString
    instance_path: JsonInstancePathString


class RaesSemanticInvariantEntryModel(ContractModel):
    """Machine-readable semantic invariant annotation entry.

    The contract id of the host schema and the entry id identify the invariant.
    """

    id: NonEmptyString
    description: NonEmptyString
    level: Literal["error"]
    inputs: list[RaesSemanticInvariantInputModel] = Field(min_length=1)


class RaesSemanticInvariantProfileModel(ContractModel):
    """Published shape for OpenRAE semantic-invariant annotations."""

    schema_version: Literal[_RAES_SEMANTIC_INVARIANTS_SCHEMA_VERSION]
    profile_id: Literal["raes-semantic-invariants-v1"]
    uri: Literal["https://openrae.github.io/rae/schemas/semantic-invariants/v1"]
    keyword: Literal["x-raes-invariants"]
    invariant_entry_schema: Literal["#/$defs/RaesSemanticInvariantEntryModel"]
    profile_reference_schema: Literal["#/$defs/RaesSemanticInvariantProfileReferenceModel"]
    invariants: list[RaesSemanticInvariantEntryModel]


class RaesSemanticInvariantProfileReferenceModel(ContractModel):
    """Host-schema reference to the OpenRAE semantic-invariant profile."""

    id: Literal["raes-semantic-invariants-v1"]
    uri: Literal["https://openrae.github.io/rae/schemas/semantic-invariants/v1"]
    contract_id: NonEmptyString
    keyword: Literal["x-raes-invariants"]
    required: Literal[True]
    entry_schema_contract_id: Literal["raes-semantic-invariants-v1"]
    entry_schema_pointer: Literal["#/$defs/RaesSemanticInvariantEntryModel"]


def raes_semantic_invariant_profile_schema() -> dict[str, Any]:
    json_schema = RaesSemanticInvariantProfileModel.model_json_schema()
    json_schema.setdefault(_DEFS_KEY, {})["RaesSemanticInvariantProfileReferenceModel"] = (
        RaesSemanticInvariantProfileReferenceModel.model_json_schema()
    )
    return json_schema
