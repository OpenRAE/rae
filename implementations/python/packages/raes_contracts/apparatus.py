"""Shared apparatus declaration dataclasses."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import TYPE_CHECKING

from ._validation import require_distinct, require_non_blank
from .vocabulary import (
    ObservationStrength,
    ProcessResourceLimitKind,
    ProcessResourceLimitScope,
    RealizationSupportMode,
    RealizationVerificationScope,
)

if TYPE_CHECKING:
    from .artifact_requirements import ArtifactMechanismCapability

DECLARED_CAPABILITY_MATCH_REQUIREMENT_KIND = "declared-capability-match"
RUNTIME_REALIZATION_DOMAIN = "runtime-realization"


def _require_non_empty_strings(values: frozenset[str], *, field_name: str) -> None:
    if any(not value.strip() for value in values):
        raise ValueError(f"{field_name} must not contain empty strings")


@dataclass(frozen=True)
class ApparatusIdentity:
    """Stable identity for an apparatus surface."""

    name: str
    version: str

    def __post_init__(self) -> None:
        require_non_blank(self.name, "ApparatusIdentity.name must be non-empty")
        require_non_blank(self.version, "ApparatusIdentity.version must be non-empty")


@dataclass(frozen=True)
class ConceptBinding:
    """Binds a vocabulary surface path to a canonical concept family."""

    scope: str
    family: str

    def __post_init__(self) -> None:
        require_non_blank(self.scope, "ConceptBinding.scope must be non-empty")
        require_non_blank(self.family, "ConceptBinding.family must be non-empty")


@dataclass(frozen=True)
class RealizationObservationCapability:
    """Declared concern-specific corroboration available from a backend."""

    verification_scope: RealizationVerificationScope
    observation_strength: ObservationStrength

    def __post_init__(self) -> None:
        if not isinstance(self.verification_scope, RealizationVerificationScope):
            raise TypeError("verification_scope must be RealizationVerificationScope")
        if not isinstance(self.observation_strength, ObservationStrength):
            raise TypeError("observation_strength must be ObservationStrength")
        if self.observation_strength is ObservationStrength.NONE:
            raise ValueError("realization observation capability must provide non-none evidence")


@dataclass(frozen=True)
class ProcessResourceLimitCapability:
    """Typed apparatus domain for one portable process-resource term."""

    resource: ProcessResourceLimitKind
    scopes: frozenset[ProcessResourceLimitScope]
    minimum: int = 0
    maximum: int | None = None
    supports_unlimited: bool = False

    def __post_init__(self) -> None:
        object.__setattr__(self, "resource", ProcessResourceLimitKind(self.resource))
        object.__setattr__(
            self,
            "scopes",
            frozenset(ProcessResourceLimitScope(scope) for scope in self.scopes),
        )
        if not self.scopes:
            raise ValueError("process resource limit capability requires at least one scope")
        if isinstance(self.minimum, bool) or self.minimum < 0:
            raise ValueError("process resource limit capability minimum must be a non-negative integer")
        if self.maximum is not None and (isinstance(self.maximum, bool) or self.maximum < self.minimum):
            raise ValueError("process resource limit capability maximum must not be less than minimum")

    def admits(self, value: int | str) -> bool:
        """Return whether one finite/unlimited value belongs to the domain."""

        if value == "unlimited":
            return self.supports_unlimited
        return (
            isinstance(value, int)
            and not isinstance(value, bool)
            and value >= self.minimum
            and (self.maximum is None or value <= self.maximum)
        )


def _validate_observation_and_limit_capabilities(declaration: RealizationSupportDeclaration) -> None:
    if any(not kind.strip() for kind in declaration.observation_capabilities):
        raise ValueError("observation_capabilities must not contain empty concern kinds")
    if any(
        not isinstance(capability, RealizationObservationCapability)
        for capability in declaration.observation_capabilities.values()
    ):
        raise TypeError("observation_capabilities values must be RealizationObservationCapability")
    if any(
        not isinstance(capability, ProcessResourceLimitCapability) for capability in declaration.process_resource_limits
    ):
        raise TypeError("process_resource_limits values must be ProcessResourceLimitCapability")
    resource_keys = [capability.resource for capability in declaration.process_resource_limits]
    require_distinct(resource_keys, "process_resource_limits must not contain duplicate resource terms")


def _validate_artifact_mechanism_identities(declaration: RealizationSupportDeclaration) -> None:
    identities = [
        (
            capability.mechanism.mechanism,
            capability.mechanism.profile,
            capability.mechanism.version,
            capability.mechanism.digest,
        )
        for capability in declaration.artifact_mechanisms
    ]
    require_distinct(identities, "artifact_mechanisms must not contain duplicate mechanism profiles")


@dataclass(frozen=True)
class RealizationSupportDeclaration:
    """Declared realization-support and disclosure surface for one concern domain."""

    domain: str
    support_mode: RealizationSupportMode
    supported_constraint_kinds: frozenset[str] = frozenset()
    supported_exact_requirement_kinds: frozenset[str] = frozenset()
    disclosure_kinds: frozenset[str] = frozenset()
    observation_capabilities: dict[str, RealizationObservationCapability] = field(default_factory=dict)
    process_resource_limits: tuple[ProcessResourceLimitCapability, ...] = ()
    artifact_mechanisms: tuple[ArtifactMechanismCapability, ...] = ()
    constraints: dict[str, str] = field(default_factory=dict)

    def __post_init__(self) -> None:
        require_non_blank(self.domain, "RealizationSupportDeclaration.domain must be non-empty")
        _require_non_empty_strings(self.supported_constraint_kinds, field_name="supported_constraint_kinds")
        _require_non_empty_strings(
            self.supported_exact_requirement_kinds,
            field_name="supported_exact_requirement_kinds",
        )
        _require_non_empty_strings(self.disclosure_kinds, field_name="disclosure_kinds")
        _validate_observation_and_limit_capabilities(self)
        if not self.disclosure_kinds:
            raise ValueError("RealizationSupportDeclaration.disclosure_kinds must not be empty")
        if not (self.supported_constraint_kinds or self.supported_exact_requirement_kinds):
            raise ValueError(
                "RealizationSupportDeclaration must declare supported_constraint_kinds "
                "or supported_exact_requirement_kinds"
            )
        if self.support_mode == RealizationSupportMode.EXACT_ONLY and self.supported_constraint_kinds:
            raise ValueError("exact-only realization support must not declare supported_constraint_kinds")
        _validate_artifact_mechanism_identities(self)
