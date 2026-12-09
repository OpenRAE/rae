"""Portable guest clock requests on provisioning node operations."""

from collections.abc import Mapping, Sequence
from typing import Any, Protocol

from pydantic import Field, model_validator

from ..addressing import render_compiled_address
from ..canonical import canonical_json_bytes
from .base import ContractModel
from .time_model import (
    ClockDeclarationModel,
    TimeDomainDeclarationModel,
    TimeDomainMappingDeclarationModel,
    TimeModelDeclarationModel,
    TimeProgressionPolicyDeclarationModel,
)

_FIELD = "guest_wall_clock"


class GuestWallClockRequestModel(ContractModel):
    """The declarations a provisioner needs to establish a guest clock."""

    clock: ClockDeclarationModel
    domain: TimeDomainDeclarationModel
    progression_policy: TimeProgressionPolicyDeclarationModel | None = Field(
        default=None, exclude_if=lambda value: value is None
    )
    mapping: TimeDomainMappingDeclarationModel | None = Field(default=None, exclude_if=lambda value: value is None)
    source_domain: TimeDomainDeclarationModel | None = Field(default=None, exclude_if=lambda value: value is None)

    @model_validator(mode="after")
    def _validate_boot_authority(self) -> GuestWallClockRequestModel:
        if self.domain.epoch != "unix" or self.clock.time_domain_address != self.domain.address:
            raise ValueError("guest wall clock must reference its Unix time domain")
        if self.clock.authority_kind == "runtime":
            raise ValueError("runtime clock authority is unavailable at guest boot")
        domains = {self.domain.address: self.domain}
        mappings = {}
        mapping, source = self.mapping, self.source_domain
        if (mapping is None) != (source is None):
            raise ValueError("guest wall clock mapping and source domain must be supplied together")
        if mapping is not None and source is not None:
            self._validate_boot_mapping(mapping, source)
            domains[source.address] = source
            mappings[mapping.address] = mapping
        policy = self.progression_policy
        policies = {policy.address: policy} if policy is not None else {}
        for kind, declarations in (
            ("clock", {self.clock.address: self.clock}),
            ("domain", domains),
            ("mapping", mappings),
            ("policy", policies),
        ):
            if any(not address.startswith(f"time.{kind}.") for address in declarations):
                raise ValueError(f"guest wall clock requires canonical time {kind} addresses")
        TimeModelDeclarationModel(
            domains=domains,
            clocks={self.clock.address: self.clock},
            mappings=mappings,
            progression_policies=policies,
        )
        canonical_json_bytes(self.model_dump(mode="json", exclude_none=True))
        return self

    def _validate_boot_mapping(
        self, mapping: TimeDomainMappingDeclarationModel, source: TimeDomainDeclarationModel
    ) -> None:
        if self.clock.authority_kind != "backend":
            raise ValueError("mapped guest wall clock requires backend authority")
        if source.kind != "wall_clock" or source.epoch != "unix":
            raise ValueError("guest wall clock mapping requires a Unix wall clock source domain")
        if mapping.source_domain_address != source.address or mapping.target_domain_address != self.domain.address:
            raise ValueError("guest wall clock mapping endpoints must match its source and target domains")


def guest_wall_clock_fields(payload: Mapping[str, object]) -> dict[str, object]:
    """Return the supplied authored and resolved members, including explicit nulls."""
    fields = {}
    spec = payload.get("spec")
    node = spec.get("node") if isinstance(spec, Mapping) else None
    if isinstance(node, Mapping) and _FIELD in node:
        fields["authored"] = node[_FIELD]
    if _FIELD in payload:
        fields["resolved"] = payload[_FIELD]
    return fields


class _ProvisioningOperation(Protocol):
    action: str
    resource_type: str
    payload: dict[str, Any]


def validate_guest_wall_clock_operations(operations: Sequence[_ProvisioningOperation]) -> None:
    """Require live operations to preserve consistent, authored clock requests."""
    clocks: dict[str, GuestWallClockRequestModel] = {}
    declarations: dict[str, ContractModel] = {}
    for operation in operations:
        if operation.action == "delete":
            continue
        fields = guest_wall_clock_fields(operation.payload)
        if not fields:
            continue
        if operation.resource_type != "node":
            raise ValueError("guest wall clock binding is only valid on provisioning node operations")
        binding = GuestWallClockRequestModel.model_validate(fields.get("resolved"))
        _require_authored_refs(fields.get("authored"), binding)
        if clocks.setdefault(binding.clock.address, binding) != binding:
            raise ValueError("provisioning node operations disagree about the same guest wall clock")
        for declaration in (
            binding.clock,
            binding.domain,
            binding.mapping,
            binding.source_domain,
            binding.progression_policy,
        ):
            if declaration is not None and declarations.setdefault(declaration.address, declaration) != declaration:
                raise ValueError(
                    f"provisioning node operations disagree about time declaration '{declaration.address}'"
                )


def _require_authored_refs(authored: object, binding: GuestWallClockRequestModel) -> None:
    if not isinstance(authored, Mapping) or not isinstance(authored.get("clock_ref"), str):
        raise ValueError("guest wall clock request requires an authored clock reference")
    if render_compiled_address("time", "clock", authored["clock_ref"]) != binding.clock.address:
        raise ValueError("authored guest wall clock reference differs from the resolved clock")
    mapping_ref = authored.get("mapping_ref")
    mapping_address = render_compiled_address("time", "mapping", mapping_ref) if isinstance(mapping_ref, str) else None
    if (mapping_ref is not None and mapping_address is None) or mapping_address != (
        binding.mapping.address if binding.mapping is not None else None
    ):
        raise ValueError("authored guest wall clock mapping reference differs from the resolved mapping")
