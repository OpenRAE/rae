"""Mandatory v2 participant-control composition and effect admission."""

from __future__ import annotations

from typing import Literal, Self

from pydantic import model_validator

from .._validation import require_sorted_unique
from .base import FrozenContractModel
from .participant_control_applicability import ParticipantControlRequestV2Model, control_digest
from .participant_control_coordinates import ControlRefs, require_unique_control_identities
from .participant_control_decisions_v2 import ControlEffectPlanV2Model, base_parent_disposition_v2
from .participant_control_invocation import (
    ControlLostAdviceV2Model,
    ControlMechanismResultV2Model,
    _satisfied,
)
from .participant_control_results import ControlOwnerSecurityFactModel
from .participant_control_support_v2 import ControlSupportAssessmentV2Model, admitted_control_support_preserved

_INPUT_PREFIX = "input:"


class ControlCompositionV2Model(FrozenContractModel):
    rule_revision: Literal["participant-control-applicability/rev1"]
    disposition: Literal["eligible", "deny", "withhold", "unsupported", "stale", "weakened", "failed", "conflict"]
    blockers: ControlRefs
    contributing_result_ids: ControlRefs
    lost_advice_slot_ids: ControlRefs

    @model_validator(mode="after")
    def _canonical(self) -> Self:
        for values in (self.blockers, self.contributing_result_ids, self.lost_advice_slot_ids):
            require_sorted_unique(values, "composition evidence must be canonical and unique")
        return self


def _required_support_keys(request: ParticipantControlRequestV2Model) -> set[tuple[str, str]]:
    slots = {slot.slot_id: slot for slot in request.selection.slots}
    roots: set[str] = set()
    required: set[tuple[str, str]] = set()
    for item in request.applicability.coverage:
        if item.status != "applies":
            continue
        for slot_id in item.slot_ids:
            roots.add(slot_id)
            required.add((item.obligation_id, slots[slot_id].instance_id))
    for slot_id in request.applicability.required_slot_ids:
        if slot_id not in roots:
            required.add((_INPUT_PREFIX + slot_id, slots[slot_id].instance_id))
    return required


def derive_control_composition_v2(
    request: ParticipantControlRequestV2Model,
    results: tuple[ControlMechanismResultV2Model, ...] | list[ControlMechanismResultV2Model | dict],
    support: tuple[ControlSupportAssessmentV2Model, ...] | list[ControlSupportAssessmentV2Model | dict],
    lost_advice: tuple[ControlLostAdviceV2Model, ...] | list[ControlLostAdviceV2Model | dict],
    effect_plan: ControlEffectPlanV2Model,
) -> ControlCompositionV2Model:
    """One canonical summary of mandatory availability and parent decisions."""

    results = tuple(ControlMechanismResultV2Model.model_validate(item) for item in results)
    support = tuple(ControlSupportAssessmentV2Model.model_validate(item) for item in support)
    lost_advice = tuple(ControlLostAdviceV2Model.model_validate(item) for item in lost_advice)
    require_unique_control_identities(tuple(item.slot_id for item in results))
    require_unique_control_identities(tuple((item.obligation_id, item.instance_id) for item in support))
    require_unique_control_identities(tuple(item.slot_id for item in lost_advice))
    validate_control_support_v2(request, support)
    failed_optional = _validate_lost_advice(request, results, lost_advice)
    blockers, causes = _composition_causes(request, results, support, effect_plan)
    disposition = next(
        (
            item
            for item in ("conflict", "stale", "unsupported", "weakened", "deny", "withhold", "failed")
            if item in causes
        ),
        "eligible",
    )
    return ControlCompositionV2Model(
        rule_revision="participant-control-applicability/rev1",
        disposition=disposition,
        blockers=tuple(sorted(blockers)),
        contributing_result_ids=tuple(sorted(item.result_id for item in results)),
        lost_advice_slot_ids=tuple(sorted(failed_optional)),
    )


def validate_control_support_v2(
    request: ParticipantControlRequestV2Model, support: tuple[ControlSupportAssessmentV2Model, ...]
) -> None:
    """Validate total required support before any provider consumes an input."""
    require_unique_control_identities(tuple((item.obligation_id, item.instance_id) for item in support))
    if {(item.obligation_id, item.instance_id) for item in support} != _required_support_keys(request):
        raise ValueError("participant control required support coverage is incomplete")
    _validate_support_bindings(request, support)


def control_slot_support_failure_v2(
    request: ParticipantControlRequestV2Model,
    slot_id: str,
    support: tuple[ControlSupportAssessmentV2Model, ...],
) -> str | None:
    """Use the canonical support cause for a required slot's invocation gate."""
    if slot_id not in request.applicability.required_slot_ids:
        return None
    slot = next(item for item in request.selection.slots if item.slot_id == slot_id)
    owners = {
        item.obligation_id
        for item in request.applicability.coverage
        if item.status == "applies" and slot_id in item.slot_ids
    }
    if not owners:
        owners = {_INPUT_PREFIX + slot_id}
    causes = {
        _admitted_support_cause(request, item)
        for item in support
        if item.instance_id == slot.instance_id and item.obligation_id in owners
    }
    return next((cause for cause in ("stale", "unsupported", "weakened", "failed") if cause in causes), None)


def _validate_support_bindings(
    request: ParticipantControlRequestV2Model, support: tuple[ControlSupportAssessmentV2Model, ...]
) -> None:
    cut_digest = control_digest(request.context)
    obligations = {item.obligation_id: item for item in request.selection.obligations}
    for item in support:
        if item.effective_support.context_digest != cut_digest:
            raise ValueError("participant control support uses a different state cut")
        obligation = obligations.get(item.obligation_id)
        if obligation is not None and (
            item.required_strength != obligation.required_strength
            or item.required_constraints != obligation.constraints
        ):
            raise ValueError("participant control support differs from the admitted obligation")
        if item.obligation_id.startswith(_INPUT_PREFIX):
            slot = next(
                (slot for slot in request.selection.slots if _INPUT_PREFIX + slot.slot_id == item.obligation_id), None
            )
            if slot is None or (item.required_strength, item.required_constraints) != (
                slot.required_strength,
                slot.constraints,
            ):
                raise ValueError("participant control support differs from the admitted input pin")


def _validate_lost_advice(
    request: ParticipantControlRequestV2Model,
    results: tuple[ControlMechanismResultV2Model, ...],
    lost_advice: tuple[ControlLostAdviceV2Model, ...],
) -> set[str]:
    required_slots = set(request.applicability.required_slot_ids)
    failed_optional = {item.slot_id for item in results if item.slot_id not in required_slots and not _satisfied(item)}
    if {item.slot_id for item in lost_advice} != failed_optional:
        raise ValueError("optional failure must have exactly one safe lost-advice record")
    by_slot = {item.slot_id: item for item in results}
    for item in lost_advice:
        result = by_slot[item.slot_id]
        if result.next_provider_state is not None or result.payload is not None:
            raise ValueError("discarded optional contribution cannot carry state or effect payload")
    return failed_optional


def _composition_causes(
    request: ParticipantControlRequestV2Model,
    results: tuple[ControlMechanismResultV2Model, ...],
    support: tuple[ControlSupportAssessmentV2Model, ...],
    effect_plan: ControlEffectPlanV2Model,
) -> tuple[set[str], set[str]]:
    blockers: set[str] = set()
    causes: set[str] = set()
    for coverage in request.applicability.coverage:
        if coverage.status == "unresolved":
            blockers.add("coverage:" + coverage.obligation_id)
            causes.add("withhold")
    _required_result_causes(request, results, blockers, causes)
    _support_causes(request, support, blockers, causes)
    if effect_plan.parent_disposition != "permit":
        blockers.add("parent:" + effect_plan.parent_disposition)
        causes.add(effect_plan.parent_disposition)
    return blockers, causes


def _complete_refusal(result: ControlMechanismResultV2Model) -> bool:
    return (
        result.status == "resolved"
        and result.payload is not None
        and result.payload.kind == "decision"
        and result.payload.disposition in {"deny", "withhold"}
    )


def _required_result_causes(
    request: ParticipantControlRequestV2Model,
    results: tuple[ControlMechanismResultV2Model, ...],
    blockers: set[str],
    causes: set[str],
) -> None:
    by_slot = {item.slot_id: item for item in results}
    required_slots = set(request.applicability.required_slot_ids)
    for slot_id in required_slots:
        result = by_slot[slot_id]
        if _satisfied(result) or _complete_refusal(result):
            continue
        blockers.add("slot:" + slot_id)
        causes.add(_required_result_cause(result))


def _required_result_cause(result: ControlMechanismResultV2Model) -> str:
    if result.status in {"stale", "unsupported", "weakened"}:
        cause = result.status
    elif isinstance(result.payload, ControlOwnerSecurityFactModel):
        cause = result.payload.sink_disposition if result.payload.sink_disposition != "unresolved" else "withhold"
    elif result.payload is not None and result.payload.kind == "decision":
        cause = result.payload.disposition if result.payload.disposition != "abstain" else "failed"
    else:
        cause = "failed"
    return cause


def _support_causes(
    request: ParticipantControlRequestV2Model,
    support: tuple[ControlSupportAssessmentV2Model, ...],
    blockers: set[str],
    causes: set[str],
) -> None:
    for item in support:
        cause = _admitted_support_cause(request, item)
        if cause is not None:
            blockers.add("support:" + item.obligation_id + ":" + item.instance_id)
            causes.add(cause)


def _admitted_support_cause(
    request: ParticipantControlRequestV2Model, item: ControlSupportAssessmentV2Model
) -> str | None:
    if not item.satisfied:
        return _support_cause(item)
    obligation = next((o for o in request.selection.obligations if o.obligation_id == item.obligation_id), None)
    if obligation is not None:
        promise = next((p for p in obligation.admitted_support if p.instance_id == item.instance_id), None)
        if promise is not None and not admitted_control_support_preserved(promise, item.effective_support):
            return "weakened"
    return None


def _support_cause(item: ControlSupportAssessmentV2Model) -> str:
    observed = item.effective_support
    if observed.status in {"stale", "unsupported", "weakened"}:
        cause = observed.status
    elif observed.effective_level == "unsupported":
        cause = "unsupported"
    elif observed.status == "resolved":
        cause = "weakened"
    else:
        cause = "failed"
    return cause


def admitted_control_effect_ids_v2(
    composition: ControlCompositionV2Model, plan: ControlEffectPlanV2Model
) -> frozenset[str]:
    """Join decision-local effect readiness to mandatory composition."""

    if composition.disposition == "eligible" and plan.parent_disposition == "permit":
        return frozenset(plan.runnable_effect_ids)
    if set(composition.blockers) != {"parent:" + plan.parent_disposition}:
        return frozenset()
    base = base_parent_disposition_v2(plan.decisions, plan.incumbent_gate_disposition)
    if plan.parent_disposition == "withhold" and base == "permit":
        admitted = _runnable_effects_in_phase(plan, "required-predecessor")
    elif base in {"deny", "withhold"} and plan.parent_disposition == base:
        admitted = frozenset(
            item.effect_id
            for item in plan.effects
            if item.phase == "independent"
            and base in item.allowed_parent_dispositions
            and item.effect_id in plan.runnable_effect_ids
        )
    else:
        admitted = frozenset()
    return admitted


def _runnable_effects_in_phase(plan: ControlEffectPlanV2Model, phase: str) -> frozenset[str]:
    return frozenset(
        item.effect_id for item in plan.effects if item.phase == phase and item.effect_id in plan.runnable_effect_ids
    )
