"""State-cut-bound SEM-226 exposure decisions for decision-surface v2."""

from __future__ import annotations

from pydantic import Field, StrictInt, model_validator

from .._validation import require_no_duplicates
from .base import ContractModel, NonEmptyString, Sha256DigestString
from .participant_decision_state_cut import ParticipantDecisionSurfaceStateCutOrderModel
from .participant_decision_surface_exposure import ParticipantExposureOperation

_EXPOSURE_REF_COLLECTIONS = (
    "source_marking_definition_refs",
    "result_marking_definition_refs",
    "source_provenance_refs",
    "result_provenance_refs",
    "evidence_refs",
    "provenance_refs",
    "loss_and_limitations",
)


def _validate_operation_requirements(binding: ParticipantDecisionSurfaceExposureBindingV2Model) -> None:
    if binding.source_ref != binding.item_ref and binding.transformation_rule_ref is None:
        raise ValueError("derived exposure items require transformation_rule_ref")
    if binding.operation in {"masking", "redaction", "transformation"} and binding.transformation_rule_ref is None:
        raise ValueError(f"{binding.operation} exposure operations require transformation_rule_ref")
    if binding.operation == "redaction" and binding.redaction_policy_ref is None:
        raise ValueError("redaction exposure operations require redaction_policy_ref")
    if binding.operation == "declassification" and binding.declassification_basis_ref is None:
        raise ValueError("declassification exposure operations require declassification_basis_ref")


def _validate_inherited_information(binding: ParticipantDecisionSurfaceExposureBindingV2Model) -> None:
    if binding.declassification_basis_ref is not None:
        return
    if not set(binding.source_marking_definition_refs).issubset(binding.result_marking_definition_refs):
        raise ValueError("derived exposure results must inherit source markings unless declassification is explicit")
    if not set(binding.source_provenance_refs).issubset(binding.result_provenance_refs):
        raise ValueError("derived exposure results must inherit source provenance unless declassification is explicit")


def _validate_provenance_carriage(binding: ParticipantDecisionSurfaceExposureBindingV2Model) -> None:
    exposed_provenance = {*binding.source_provenance_refs, *binding.result_provenance_refs}
    if not exposed_provenance.issubset(binding.provenance_refs):
        raise ValueError("source and result provenance refs must be carried by provenance_refs")


class ParticipantDecisionSurfaceExposureBindingV2Model(ContractModel):
    """One exact-cut authorization for an item admitted to a projected view.

    ``decision_epoch`` orders participant choices. ``decision_cut_ref`` and
    ``projection_policy_decision_ref`` identify the state and policy decision
    that authorized this item. None of those coordinates is a delivery fact.
    """

    item_ref: NonEmptyString
    authorization_record_ref: NonEmptyString
    source_ref: NonEmptyString
    source_layer_ref: NonEmptyString
    participant_address: NonEmptyString
    episode_id: NonEmptyString
    audience_scope_ref: NonEmptyString
    decision_epoch: StrictInt = Field(ge=0)
    decision_cut_ref: NonEmptyString
    visibility_basis_ref: NonEmptyString
    projection_policy_ref: NonEmptyString
    projection_policy_revision: NonEmptyString
    projection_policy_decision_ref: NonEmptyString
    exposure_policy_ref: NonEmptyString
    exposure_policy_version: NonEmptyString
    exposure_policy_digest: Sha256DigestString
    operation: ParticipantExposureOperation
    operation_basis_ref: NonEmptyString
    actor_ref: NonEmptyString
    controller_ref: NonEmptyString
    authority_basis_ref: NonEmptyString
    source_marking_definition_refs: list[NonEmptyString] = Field(default_factory=list)
    result_marking_definition_refs: list[NonEmptyString] = Field(default_factory=list)
    source_provenance_refs: list[NonEmptyString] = Field(min_length=1)
    result_provenance_refs: list[NonEmptyString] = Field(min_length=1)
    declassification_basis_ref: NonEmptyString | None = None
    redaction_policy_ref: NonEmptyString | None = None
    transformation_rule_ref: NonEmptyString | None = None
    evidence_refs: list[NonEmptyString] = Field(min_length=1)
    provenance_refs: list[NonEmptyString] = Field(min_length=1)
    loss_and_limitations: list[NonEmptyString] = Field(min_length=1)

    @model_validator(mode="after")
    def _validate_exposure_basis(self) -> ParticipantDecisionSurfaceExposureBindingV2Model:
        for field_name in _EXPOSURE_REF_COLLECTIONS:
            require_no_duplicates(getattr(self, field_name), field_name)
        _validate_operation_requirements(self)
        _validate_inherited_information(self)
        _validate_provenance_carriage(self)
        return self


__all__ = (
    "ParticipantDecisionSurfaceExposureBindingV2Model",
    "ParticipantDecisionSurfaceStateCutOrderModel",
)
