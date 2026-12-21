"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from types import SimpleNamespace

from raes_backend_protocols.capabilities import ParticipantFeatureSupport
from raes_backend_protocols.participant_feature_admission import resolve_participant_feature_support
from raes_contracts.contracts.mixed_composition import (
    CompositionFeatureRequirementModel,
    MixedParticipantCompositionProfileModel,
    seal_mixed_composition_profile,
)
from raes_contracts.contracts.mixed_composition_resolution import (
    MixedCompositionFeatureDowngradeAuthorization,
    MixedCompositionResolutionContext,
    MixedCompositionTrustedAllocation,
    MixedCompositionTrustedComponent,
    MixedCompositionTrustedEdge,
    MixedCompositionTrustedTransition,
)
from raes_contracts.contracts.time_model import (
    ClockDeclarationModel,
    ExactRatioModel,
    TimeDomainDeclarationModel,
    TimeDomainMappingDeclarationModel,
    TimeModelDeclarationModel,
)
from raes_contracts.vocabulary import ParticipantFeatureSupportLevel

SHA_A = "sha256:" + "a" * 64


SHA_B = "sha256:" + "b" * 64


SHA_C = "sha256:" + "c" * 64


SHA_D = "sha256:" + "d" * 64


SHA_F = "sha256:" + "f" * 64


def _manifest_ref(component: str, digest: str) -> dict[str, object]:
    return {
        "ref_kind": "manifest",
        "ref_id": component,
        "ref_version": "backend-manifest/v2",
        "ref_digest": digest,
        "subject_ref": {
            "ref_kind": "backend",
            "ref_id": component,
            "ref_version": "1",
        },
    }


def _component(component_id: str, form: str, digest: str, envelope_digest: str) -> dict[str, object]:
    return {
        "component_id": component_id,
        "apparatus_identity_ref": f"apparatus:{component_id}",
        "realization_form": form,
        "manifest_ref": _manifest_ref(component_id, digest),
        "realization_envelope": {
            "contract_id": "realization-envelope-v1",
            "envelope_id": f"envelope:{component_id}",
            "schema_version": "realization-envelope/v1",
            "digest": envelope_digest,
            "configuration_digest": SHA_F,
        },
        "native_ownership_ref": f"native-ownership:{component_id}",
    }


def _allocation(
    allocation_id: str,
    target_kind: str,
    target_address: str,
    provider: str,
    *,
    phase_ids: list[str] | None = None,
) -> dict[str, object]:
    return {
        "allocation_id": allocation_id,
        "target_kind": target_kind,
        "target_address": target_address,
        "provider_component_id": provider,
        "phase_ids": phase_ids or ["phase.main"],
        "participant_identity_ref": "participant:alice",
        "controller_ref": "controller:operator",
        "action_authority_ref": "authority:action",
        "routing_ref": "route:portable",
        "feature_requirements": [
            {
                "feature": "participant_ingress_admission",
                "required_level": "exact",
            }
        ],
    }


def _edge(*, phase_ids: list[str] | None = None) -> dict[str, object]:
    return {
        "edge_id": "edge.sim-to-emu",
        "source_component_id": "sim",
        "target_component_id": "emu",
        "phase_ids": phase_ids or ["phase.main"],
        "crossing_scope_address": "crossings.alice.status",
        "crossing_subject": {
            "subject_kind": "participant-observation",
            "contract_id": "participant-observation-envelope-v1",
            "subject_ref": "observation:status",
            "subject_revision": "7",
            "participant_address": "participants.alice",
            "episode_id": "episode:1",
        },
        "audience_scope_ref": "audience:alice",
        "policy": {
            "policy_id": "policy:crossing",
            "policy_revision": "3",
            "policy_digest": SHA_C,
            "policy_decision_ref": "decision:7",
            "decision_cut_ref": "cut:7",
            "effective_order": 7,
            "valid_from_order": 1,
            "valid_until_order": 9,
        },
        "controller_ref": "controller:operator",
        "authority_ref": "authority:edge",
        "routing_ref": "route:portable",
        "disclosure_authority_ref": "authority:disclosure",
        "native_ownership_ref": "native-ownership:sim",
        "time_binding": {
            "time_model_ref": "time-model:composition",
            "time_model_digest": SHA_D,
            "source_clock_address": "time.clocks.sim",
            "target_clock_address": "time.clocks.emu",
            "mapping_address": "time.mappings.sim-to-emu",
            "ordering_basis": "partial_order",
            "temporal_coupling": "bounded-asynchronous",
        },
        "mapping_loss": {
            "kind": "semantics_approximated",
            "basis_ref": "mapping:basis",
            "affected_ref": "observation:status",
            "limitation_ref": "limitation:mapping",
        },
        "failure_behavior": {
            "failure_ref": "failure:edge",
            "disposition": "fail-profile",
        },
        "evidence_bindings": [
            {
                "obligation_ref": "obligation:edge-realization",
                "evidence_ref": "evidence:edge-realization",
            }
        ],
    }


def _base_fields() -> dict[str, object]:
    allocations = {
        "allocation.participant": _allocation("allocation.participant", "participant", "participants.alice", "sim"),
        "allocation.scope": _allocation("allocation.scope", "controlled-scope", "nodes.target", "emu"),
        "allocation.action": _allocation("allocation.action", "action-family", "actions.alice.inspect", "sim"),
        "allocation.observation": _allocation(
            "allocation.observation", "observation-source", "observations.target.status", "emu"
        ),
        "allocation.crossing": _allocation("allocation.crossing", "crossing", "crossings.alice.status", "emu"),
    }
    return {
        "profile_id": "profile:mixed",
        "scenario_snapshot_ref": {
            "ref_kind": "scenario-snapshot",
            "ref_id": "scenario:authored",
            "ref_version": "1",
            "ref_digest": SHA_A,
        },
        "composition_mode": "simultaneous-mixed",
        "control_loop_posture": "closed-loop",
        "world_assumption": "bounded-open-world",
        "federation_membership": "pre-admitted-staged",
        "components": {
            "sim": _component("sim", "simulation", SHA_A, SHA_B),
            "emu": _component("emu", "emulation-or-operation", SHA_C, SHA_D),
        },
        "allocations": allocations,
        "edges": {"edge.sim-to-emu": _edge()},
        "phases": {
            "phase.main": {
                "phase_id": "phase.main",
                "active_component_ids": ["sim", "emu"],
                "active_allocation_ids": list(allocations),
                "active_edge_ids": ["edge.sim-to-emu"],
                "evidence_bindings": [
                    {
                        "obligation_ref": "obligation:phase-realization",
                        "evidence_ref": "evidence:phase-realization",
                    }
                ],
            }
        },
        "initial_phase_id": "phase.main",
        "phase_order": ["phase.main"],
        "transitions": {},
        "nested_profile_refs": {},
    }


def _profile(**changes: object) -> MixedParticipantCompositionProfileModel:
    fields = _base_fields()
    fields.update(changes)
    return seal_mixed_composition_profile(**fields)


def _alternative_profile(component_id: str = "sim") -> MixedParticipantCompositionProfileModel:
    fields = _base_fields()
    fields.update(
        composition_mode="alternative",
        federation_membership="fixed",
        components={component_id: fields["components"][component_id]},
        edges={},
    )
    for allocation in fields["allocations"].values():
        allocation["provider_component_id"] = component_id
    fields["phases"]["phase.main"].update(active_component_ids=[component_id], active_edge_ids=[])
    return seal_mixed_composition_profile(**fields)


def _time_model() -> TimeModelDeclarationModel:
    ratio = ExactRatioModel(numerator=1, denominator=1)
    sim_domain = TimeDomainDeclarationModel(
        address="time.domains.sim",
        kind="simulated",
        tick_period_seconds=ratio,
        epoch="scenario_start",
        visibility="runtime_only",
        description="simulation domain",
    )
    emu_domain = TimeDomainDeclarationModel(
        address="time.domains.emu",
        kind="simulated",
        tick_period_seconds=ratio,
        epoch="scenario_start",
        visibility="runtime_only",
        description="emulation domain",
    )
    return TimeModelDeclarationModel(
        domains={sim_domain.address: sim_domain, emu_domain.address: emu_domain},
        clocks={
            "time.clocks.sim": ClockDeclarationModel(
                address="time.clocks.sim",
                time_domain_address=sim_domain.address,
                authority_kind="backend",
                authority_ref="sim",
                monotonicity="non_decreasing",
                description="simulation clock",
            ),
            "time.clocks.emu": ClockDeclarationModel(
                address="time.clocks.emu",
                time_domain_address=emu_domain.address,
                authority_kind="backend",
                authority_ref="emu",
                monotonicity="non_decreasing",
                description="emulation clock",
            ),
        },
        mappings={
            "time.mappings.sim-to-emu": TimeDomainMappingDeclarationModel(
                address="time.mappings.sim-to-emu",
                source_domain_address=sim_domain.address,
                target_domain_address=emu_domain.address,
                mapping_kind="identity",
                description="shared admitted tick scale",
            )
        },
    )


def _backend_manifest(level: ParticipantFeatureSupportLevel = ParticipantFeatureSupportLevel.EXACT) -> object:
    declaration = ParticipantFeatureSupport(
        feature="participant_ingress_admission",
        support_level=level,
        constraint_refs=("constraint:bounded",) if level is ParticipantFeatureSupportLevel.BOUNDED else (),
        limitation_refs=("limitation:bounded",) if level is not ParticipantFeatureSupportLevel.EXACT else (),
        disclosure_refs=("disclosure:bounded",) if level is not ParticipantFeatureSupportLevel.EXACT else (),
        evidence_refs=("evidence:feature",),
    )
    participant_runtime = SimpleNamespace(
        supported_behavior_features=frozenset({"participant_ingress_admission"}),
        supported_interaction_features=frozenset(),
        feature_support=(declaration,),
    )
    return SimpleNamespace(
        participant_runtime=participant_runtime,
        supported_contract_versions=frozenset(
            {"participant-control-occurrence-v1", "participant-crossing-occurrence-v1"}
        ),
    )


def _feature_support_resolver(manifests: dict[str, object]):
    def resolve(
        _profile_id: str,
        provider_component_id: str,
        requirement: CompositionFeatureRequirementModel,
    ) -> None:
        manifest = manifests.get(provider_component_id)
        if manifest is None:
            raise ValueError("provider manifest is unresolved")
        resolve_participant_feature_support(
            manifest,
            requirement.feature,
            required_level=requirement.required_level,
            allowed_downgrade_level=requirement.allowed_downgrade_level,
            downgrade_policy_ref=requirement.downgrade_policy_ref,
            downgrade_provenance_ref=requirement.downgrade_provenance_ref,
        )

    return resolve


def _context(
    profile: MixedParticipantCompositionProfileModel | None = None,
    *,
    backend_manifests: dict[str, object] | None = None,
    downgrade_authorizations: frozenset[MixedCompositionFeatureDowngradeAuthorization] = frozenset(),
) -> MixedCompositionResolutionContext:
    selected = profile or _profile()
    manifests = backend_manifests or {component_id: _backend_manifest() for component_id in selected.components}
    evidence_satisfaction: dict[tuple[str, str], set[str]] = {}
    evidence_carriers = (
        *selected.edges.values(),
        *selected.phases.values(),
        *selected.transitions.values(),
    )
    for carrier in evidence_carriers:
        for binding in carrier.evidence_bindings:
            evidence_satisfaction.setdefault((selected.profile_id, binding.obligation_ref), set()).add(
                binding.evidence_ref
            )
    return MixedCompositionResolutionContext(
        scenario_snapshots={selected.scenario_snapshot_ref.ref_id: selected.scenario_snapshot_ref},
        compiled_targets={
            allocation.target_address: allocation.target_kind for allocation in selected.allocations.values()
        },
        components={
            (selected.profile_id, component.component_id): MixedCompositionTrustedComponent(
                profile_id=selected.profile_id,
                component_id=component.component_id,
                apparatus_identity_ref=component.apparatus_identity_ref,
                manifest_ref=component.manifest_ref,
                realization_envelope=component.realization_envelope,
                native_ownership_ref=component.native_ownership_ref,
            )
            for component in selected.components.values()
        },
        allocations={
            (selected.profile_id, allocation.allocation_id): MixedCompositionTrustedAllocation(
                profile_id=selected.profile_id,
                allocation_id=allocation.allocation_id,
                target_kind=allocation.target_kind,
                target_address=allocation.target_address,
                provider_component_id=allocation.provider_component_id,
                participant_identity_ref=allocation.participant_identity_ref,
                controller_ref=allocation.controller_ref,
                action_authority_ref=allocation.action_authority_ref,
                routing_ref=allocation.routing_ref,
            )
            for allocation in selected.allocations.values()
        },
        edges={
            (selected.profile_id, edge.edge_id): MixedCompositionTrustedEdge(
                profile_id=selected.profile_id,
                edge_id=edge.edge_id,
                source_component_id=edge.source_component_id,
                target_component_id=edge.target_component_id,
                crossing_scope_address=edge.crossing_scope_address,
                crossing_subject=edge.crossing_subject,
                audience_scope_ref=edge.audience_scope_ref,
                policy=edge.policy,
                controller_ref=edge.controller_ref,
                authority_ref=edge.authority_ref,
                routing_ref=edge.routing_ref,
                disclosure_authority_ref=edge.disclosure_authority_ref,
                native_ownership_ref=edge.native_ownership_ref,
                time_binding=edge.time_binding,
                mapping_loss=edge.mapping_loss,
                failure_behavior=edge.failure_behavior,
            )
            for edge in selected.edges.values()
        },
        transitions={
            (selected.profile_id, transition.transition_id): MixedCompositionTrustedTransition(
                profile_id=selected.profile_id,
                transition_id=transition.transition_id,
                source_phase_id=transition.source_phase_id,
                target_phase_id=transition.target_phase_id,
                trigger_ref=transition.trigger_ref,
                evaluator_ref=transition.evaluator_ref,
            )
            for transition in selected.transitions.values()
        },
        feature_support_resolver=_feature_support_resolver(manifests),
        feature_downgrade_authorizations=downgrade_authorizations,
        time_models={"time-model:composition": _time_model()},
        time_model_digests={"time-model:composition": SHA_D},
        evidence_satisfaction={key: frozenset(values) for key, values in evidence_satisfaction.items()},
        nested_profiles={},
    )
