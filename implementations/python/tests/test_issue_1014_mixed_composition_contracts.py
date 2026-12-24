"""Portable SEM-234 mixed-composition contract and resolution tests."""

from __future__ import annotations

import json
from copy import deepcopy
from dataclasses import replace
from pathlib import Path

import pytest
from contract_fixtures import load_contract_fixture
from issue_1014_mixed_composition_contracts_fixture import SHA_A as SHA_A
from issue_1014_mixed_composition_contracts_fixture import SHA_B as SHA_B
from issue_1014_mixed_composition_contracts_fixture import SHA_C as SHA_C
from issue_1014_mixed_composition_contracts_fixture import SHA_D as SHA_D
from issue_1014_mixed_composition_contracts_fixture import SHA_F as SHA_F
from issue_1014_mixed_composition_contracts_fixture import _allocation as _allocation
from issue_1014_mixed_composition_contracts_fixture import _alternative_profile as _alternative_profile
from issue_1014_mixed_composition_contracts_fixture import _backend_manifest as _backend_manifest
from issue_1014_mixed_composition_contracts_fixture import _base_fields as _base_fields
from issue_1014_mixed_composition_contracts_fixture import _component as _component
from issue_1014_mixed_composition_contracts_fixture import _context as _context
from issue_1014_mixed_composition_contracts_fixture import _edge as _edge
from issue_1014_mixed_composition_contracts_fixture import _feature_support_resolver as _feature_support_resolver
from issue_1014_mixed_composition_contracts_fixture import _manifest_ref as _manifest_ref
from issue_1014_mixed_composition_contracts_fixture import _profile as _profile
from issue_1014_mixed_composition_contracts_fixture import _time_model as _time_model
from pydantic import ValidationError
from raes_conformance.conformance import contract_validation_strength, validate_contract_payload
from raes_contracts.contracts.mixed_composition import (
    MIXED_COMPOSITION_CONTRACT_ID,
    MixedCompositionValidationLimits,
    MixedParticipantCompositionProfileModel,
    parse_mixed_composition_profile,
    seal_mixed_composition_profile,
)
from raes_contracts.contracts.mixed_composition_resolution import (
    MixedCompositionFeatureDowngradeAuthorization,
    validate_mixed_composition_context,
)
from raes_contracts.errors import InvalidInputError
from raes_contracts.json_ingress import parse_bounded_json_object
from raes_contracts.vocabulary import ParticipantFeatureSupportLevel
from raes_schemas import schema_bundle

SHA_E = "sha256:" + "e" * 64
REPO_ROOT = Path(__file__).resolve().parents[3]
SCHEMA_PATH = REPO_ROOT / "contracts/schemas/plans/mixed-participant-composition-profile-v1.json"
FIXTURE_ROOT = REPO_ROOT / "contracts/fixtures/plans/mixed-participant-composition-profile-v1"
PUBLICATION_PATH = REPO_ROOT / "contracts/schema-publication/entries/mixed-participant-composition-profile-v1.json"


def _staged_profile() -> MixedParticipantCompositionProfileModel:
    fields = _base_fields()
    fields.update(composition_mode="staged", initial_phase_id="phase.sim", phase_order=["phase.sim", "phase.emu"])
    for allocation_id in ("allocation.participant", "allocation.action"):
        fields["allocations"][allocation_id]["phase_ids"] = ["phase.sim"]
    for allocation_id in ("allocation.scope", "allocation.observation", "allocation.crossing"):
        fields["allocations"][allocation_id]["phase_ids"] = ["phase.emu"]
    fields["allocations"]["allocation.participant"]["provider_component_id"] = "sim"
    fields["allocations"]["allocation.action"]["provider_component_id"] = "sim"
    for allocation_id in ("allocation.scope", "allocation.observation", "allocation.crossing"):
        fields["allocations"][allocation_id]["provider_component_id"] = "emu"
    fields["edges"] = {}
    fields["phases"] = {
        "phase.sim": {
            "phase_id": "phase.sim",
            "active_component_ids": ["sim"],
            "active_allocation_ids": ["allocation.participant", "allocation.action"],
            "active_edge_ids": [],
            "evidence_bindings": [{"obligation_ref": "obligation:sim", "evidence_ref": "evidence:phase-realization"}],
        },
        "phase.emu": {
            "phase_id": "phase.emu",
            "active_component_ids": ["emu"],
            "active_allocation_ids": [
                "allocation.scope",
                "allocation.observation",
                "allocation.crossing",
            ],
            "active_edge_ids": [],
            "evidence_bindings": [{"obligation_ref": "obligation:emu", "evidence_ref": "evidence:phase-realization"}],
        },
    }
    fields["transitions"] = {
        "transition.sim-to-emu": {
            "transition_id": "transition.sim-to-emu",
            "source_phase_id": "phase.sim",
            "target_phase_id": "phase.emu",
            "trigger_ref": "trigger:advance",
            "evaluator_ref": "evaluator:admitted",
            "progress_bound": 1,
            "failure_disposition": "fail-profile",
            "evidence_bindings": [
                {"obligation_ref": "obligation:transition", "evidence_ref": "evidence:phase-realization"}
            ],
        }
    }
    return seal_mixed_composition_profile(**fields)


def test_profile_round_trip_seals_one_closed_root_and_requires_semantic_context() -> None:
    profile = _profile()
    payload = profile.model_dump(mode="json")

    reparsed = parse_mixed_composition_profile(json.dumps(payload))
    assert reparsed == profile
    assert reparsed.contract_id == MIXED_COMPOSITION_CONTRACT_ID
    assert reparsed.semantic_revision == "sem-234/rev1"
    assert reparsed.profile_revision == "mixed-cross-backend-participant-control-v1@rev1"
    assert profile.profile_digest.startswith("sha256:")
    assert contract_validation_strength(MIXED_COMPOSITION_CONTRACT_ID) == "structural-context-required"
    diagnostics = validate_contract_payload(MIXED_COMPOSITION_CONTRACT_ID, payload)
    assert {diagnostic.code for diagnostic in diagnostics} == {"conformance.semantic-context-required"}
    assert (
        validate_contract_payload(
            MIXED_COMPOSITION_CONTRACT_ID,
            payload,
            mixed_composition_context=_context(),
        )
        == ()
    )


@pytest.mark.parametrize("forbidden", ["backend_choice", "metadata", "trial_id", "run_id", "current_phase"])
def test_profile_rejects_backend_local_open_or_runtime_fields(forbidden: str) -> None:
    payload = _profile().model_dump(mode="json")
    payload[forbidden] = {"hla_handle": "17", "command": "start"}
    with pytest.raises(ValidationError, match="Extra inputs are not permitted"):
        MixedParticipantCompositionProfileModel.model_validate(payload)


def test_profile_rejects_duplicate_apparatus_identity_and_contradictory_target_authority() -> None:
    fields = _base_fields()
    fields["components"]["emu"]["apparatus_identity_ref"] = "apparatus:sim"
    with pytest.raises(ValidationError, match="apparatus identity"):
        seal_mixed_composition_profile(**fields)

    fields = _base_fields()
    duplicate = deepcopy(fields["allocations"]["allocation.participant"])
    duplicate["allocation_id"] = "allocation.participant.competing"
    duplicate["provider_component_id"] = "emu"
    fields["allocations"][duplicate["allocation_id"]] = duplicate
    fields["phases"]["phase.main"]["active_allocation_ids"].append(duplicate["allocation_id"])
    with pytest.raises(ValidationError, match="canonical provider"):
        seal_mixed_composition_profile(**fields)


def test_profile_modes_are_distinct_and_staged_membership_is_finite() -> None:
    alternative = _alternative_profile()
    assert alternative.composition_mode == "alternative"

    staged = _staged_profile()
    assert staged.composition_mode == "staged"

    invalid = _base_fields()
    invalid["composition_mode"] = "alternative"
    with pytest.raises(ValidationError, match="alternative"):
        seal_mixed_composition_profile(**invalid)


def test_alternative_realizations_are_distinct_roots_without_trial_or_run_identity() -> None:
    simulation = _alternative_profile("sim")
    emulation = _alternative_profile("emu")
    assert simulation.scenario_snapshot_ref == emulation.scenario_snapshot_ref
    assert simulation.profile_digest != emulation.profile_digest
    assert not ({"trial_id", "run_id"} & set(type(simulation).model_fields))


def test_bounded_ingress_rejects_duplicate_members_depth_nodes_and_unknown_revision() -> None:
    assert parse_bounded_json_object('{"value":"[[{{"}', max_bytes=64, max_depth=1) == {"value": "[[{{"}
    with pytest.raises(InvalidInputError, match="duplicate JSON member"):
        parse_mixed_composition_profile('{"profile_id":"a","profile_id":"b"}')

    payload = _profile().model_dump(mode="json")
    encoded_payload = json.dumps(payload)
    depth_limits = MixedCompositionValidationLimits(max_json_depth=2)
    with pytest.raises(InvalidInputError, match="depth limit"):
        parse_mixed_composition_profile(encoded_payload, limits=depth_limits)
    node_limits = MixedCompositionValidationLimits(max_json_nodes=10)
    with pytest.raises(InvalidInputError, match="node limit"):
        parse_mixed_composition_profile(encoded_payload, limits=node_limits)
    deeply_nested = '{"value":' + "[" * 2_000 + "0" + "]" * 2_000 + "}"
    nesting_limits = MixedCompositionValidationLimits(max_json_depth=64)
    with pytest.raises(InvalidInputError, match="depth limit"):
        parse_mixed_composition_profile(deeply_nested, limits=nesting_limits)

    payload["schema_version"] = "mixed-participant-composition-profile/v2"
    with pytest.raises(ValidationError):
        MixedParticipantCompositionProfileModel.model_validate(payload)


def test_contextual_validation_resolves_all_authorities_without_mutation_or_inference() -> None:
    profile = _profile()
    original = profile.model_dump(mode="json")
    validate_mixed_composition_context(profile, _context())
    assert profile.model_dump(mode="json") == original

    missing_target = replace(_context(), compiled_targets={})
    with pytest.raises(ValueError, match="compiled target"):
        validate_mixed_composition_context(profile, missing_target)

    missing_policy = replace(_context(), edges={})
    with pytest.raises(ValueError, match="edge authority relationship"):
        validate_mixed_composition_context(profile, missing_policy)

    stale_mapping = replace(_context(), time_model_digests={"time-model:composition": SHA_E})
    with pytest.raises(ValueError, match="time model"):
        validate_mixed_composition_context(profile, stale_mapping)

    missing_evidence = replace(_context(), evidence_satisfaction={})
    with pytest.raises(ValueError, match="evidence"):
        validate_mixed_composition_context(profile, missing_evidence)


@pytest.mark.parametrize(
    ("path", "replacement"),
    [
        (("scenario_snapshot_ref", "ref_version"), "2"),
        (("components", "sim", "apparatus_identity_ref"), "apparatus:other"),
        (("components", "sim", "realization_envelope", "envelope_id"), "envelope:other"),
        (("allocations", "allocation.participant", "participant_identity_ref"), "participant:mallory"),
        (("allocations", "allocation.participant", "controller_ref"), "controller:other"),
        (("allocations", "allocation.participant", "action_authority_ref"), "authority:other"),
        (("allocations", "allocation.participant", "routing_ref"), "route:other"),
        (("edges", "edge.sim-to-emu", "crossing_scope_address"), "crossings.mallory.status"),
        (("edges", "edge.sim-to-emu", "crossing_subject", "participant_address"), "participants.mallory"),
        (("edges", "edge.sim-to-emu", "audience_scope_ref"), "audience:other"),
        (("edges", "edge.sim-to-emu", "policy", "policy_decision_ref"), "decision:other"),
        (("edges", "edge.sim-to-emu", "controller_ref"), "controller:other"),
        (("edges", "edge.sim-to-emu", "authority_ref"), "authority:other"),
        (("edges", "edge.sim-to-emu", "routing_ref"), "route:other"),
        (("edges", "edge.sim-to-emu", "disclosure_authority_ref"), "authority:other"),
        (("edges", "edge.sim-to-emu", "native_ownership_ref"), "native-ownership:other"),
        (("edges", "edge.sim-to-emu", "time_binding", "mapping_address"), "time.mappings.other"),
        (("edges", "edge.sim-to-emu", "mapping_loss", "basis_ref"), "mapping:other"),
        (("edges", "edge.sim-to-emu", "mapping_loss", "affected_ref"), "observation:other"),
        (("edges", "edge.sim-to-emu", "mapping_loss", "limitation_ref"), "limitation:other"),
        (("edges", "edge.sim-to-emu", "failure_behavior", "failure_ref"), "failure:other"),
        (("edges", "edge.sim-to-emu", "evidence_bindings", 0, "obligation_ref"), "obligation:other"),
    ],
)
def test_context_rejects_resealed_profiles_with_untrusted_external_coordinates(
    path: tuple[str | int, ...],
    replacement: str,
) -> None:
    trusted = _profile()
    fields = _base_fields()
    target = fields
    for coordinate in path[:-1]:
        target = target[coordinate]
    target[path[-1]] = replacement
    attacker_profile = seal_mixed_composition_profile(**fields)
    trusted_context = _context(trusted)

    with pytest.raises(ValueError, match="unresolved|stale"):
        validate_mixed_composition_context(attacker_profile, trusted_context)


def test_context_rejects_resealed_component_with_consistently_rekeyed_manifest_identity() -> None:
    trusted = _profile()
    fields = _base_fields()
    manifest = fields["components"]["sim"]["manifest_ref"]
    manifest["ref_id"] = "backend:other"
    manifest["subject_ref"]["ref_id"] = "backend:other"
    attacker_profile = seal_mixed_composition_profile(**fields)
    trusted_context = _context(trusted)

    with pytest.raises(ValueError, match="component identity relationship"):
        validate_mixed_composition_context(attacker_profile, trusted_context)


@pytest.mark.parametrize("coordinate", ["trigger_ref", "evaluator_ref"])
def test_context_rejects_untrusted_staged_transition_ownership(coordinate: str) -> None:
    trusted = _staged_profile()
    fields = trusted.model_dump(
        mode="python",
        exclude={"contract_id", "schema_version", "semantic_revision", "profile_revision", "profile_digest"},
    )
    fields["transitions"]["transition.sim-to-emu"][coordinate] = f"{coordinate}:other"
    attacker_profile = seal_mixed_composition_profile(**fields)
    trusted_context = _context(trusted)

    with pytest.raises(ValueError, match="transition trigger or evaluator"):
        validate_mixed_composition_context(attacker_profile, trusted_context)


def test_capability_support_is_resolved_per_provider_and_downgrade_requires_authority() -> None:
    profile = _profile()
    unsupported = _context(
        profile,
        backend_manifests={
            "sim": _backend_manifest(ParticipantFeatureSupportLevel.BOUNDED),
            "emu": _backend_manifest(),
        },
    )
    with pytest.raises(ValueError, match="feature support"):
        validate_mixed_composition_context(profile, unsupported)

    fields = _base_fields()
    for allocation in fields["allocations"].values():
        if allocation["provider_component_id"] != "sim":
            continue
        requirement = allocation["feature_requirements"][0]
        requirement.update(
            allowed_downgrade_level="bounded",
            downgrade_policy_ref="policy:downgrade",
            downgrade_provenance_ref="provenance:downgrade",
        )
    downgraded = seal_mixed_composition_profile(**fields)
    authorization = MixedCompositionFeatureDowngradeAuthorization(
        profile_id=downgraded.profile_id,
        provider_component_id="sim",
        feature="participant_ingress_admission",
        required_level=ParticipantFeatureSupportLevel.EXACT,
        allowed_downgrade_level=ParticipantFeatureSupportLevel.BOUNDED,
        policy_ref="policy:downgrade",
        provenance_ref="provenance:downgrade",
    )
    context = _context(
        downgraded,
        backend_manifests={
            "sim": _backend_manifest(ParticipantFeatureSupportLevel.BOUNDED),
            "emu": _backend_manifest(),
        },
        downgrade_authorizations=frozenset({authorization}),
    )
    validate_mixed_composition_context(downgraded, context)

    unrelated_authorization = replace(authorization, provider_component_id="emu")
    unrelated_context = _context(
        downgraded,
        backend_manifests={
            "sim": _backend_manifest(ParticipantFeatureSupportLevel.BOUNDED),
            "emu": _backend_manifest(),
        },
        downgrade_authorizations=frozenset({unrelated_authorization}),
    )
    with pytest.raises(ValueError, match="downgrade authorization"):
        validate_mixed_composition_context(downgraded, unrelated_context)


def test_graph_work_limit_and_unresolved_nested_profile_fail_closed() -> None:
    profile = _profile(nested_profile_refs={"profile:child": SHA_E})
    context = _context()
    with pytest.raises(ValueError, match="nested profile"):
        validate_mixed_composition_context(profile, context)
    base_profile = _profile()
    base_context = _context()
    work_limits = MixedCompositionValidationLimits(max_context_work=1)
    with pytest.raises(ValueError, match="work limit"):
        validate_mixed_composition_context(base_profile, base_context, limits=work_limits)
    base = _profile()
    cyclic = base.model_copy(update={"nested_profile_refs": {base.profile_id: base.profile_digest}})
    cyclic_context = replace(_context(cyclic), nested_profiles={base.profile_id: cyclic})
    with pytest.raises(ValueError, match="reconstruction|cycle"):
        validate_mixed_composition_context(cyclic, cyclic_context)

    child = _alternative_profile()
    parent = _profile(nested_profile_refs={"profile:child": child.profile_digest})
    wrong_identity = replace(_context(parent), nested_profiles={"profile:child": child})
    with pytest.raises(ValueError, match="nested profile"):
        validate_mixed_composition_context(parent, wrong_identity)


def test_contract_layer_keeps_feature_resolution_dependency_inverted() -> None:
    contracts = REPO_ROOT / "implementations/python/packages/raes_contracts/contracts"
    for module in (
        "mixed_composition.py",
        "mixed_composition_validation.py",
        "mixed_composition_resolution.py",
    ):
        assert "raes_backend_protocols" not in (contracts / module).read_text(encoding="utf-8")


def test_published_schema_bundle_fixtures_and_change_ledger_are_consistent() -> None:
    schema = json.loads((SCHEMA_PATH).read_text(encoding="utf-8"))
    assert schema_bundle()[MIXED_COMPOSITION_CONTRACT_ID] == schema

    valid = sorted((FIXTURE_ROOT / "valid").glob("*.json"))
    invalid = sorted((FIXTURE_ROOT / "invalid").glob("*.json"))
    assert {path.stem for path in valid} == {"alternative", "simultaneous-mixed", "staged"}
    assert {path.stem for path in invalid} >= {
        "alternative-fallback-pool",
        "duplicate-apparatus-identity",
        "open-metadata",
        "simultaneous-single-form",
        "staged-unadmitted-member",
        "unknown-revision",
    }
    for path in valid:
        MixedParticipantCompositionProfileModel.model_validate(load_contract_fixture(path))
    for path in invalid:
        payload = load_contract_fixture(path)
        with pytest.raises(ValidationError):
            MixedParticipantCompositionProfileModel.model_validate(payload)

    publication = json.loads((PUBLICATION_PATH).read_text(encoding="utf-8"))
    assert publication == {
        "contract_id": MIXED_COMPOSITION_CONTRACT_ID,
        "schema_path": "contracts/schemas/plans/mixed-participant-composition-profile-v1.json",
        "stability": "draft",
    }
