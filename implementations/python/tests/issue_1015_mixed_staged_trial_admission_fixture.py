"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from dataclasses import replace

from issue_1014_mixed_composition_contracts_fixture import _alternative_profile, _context
from raes import canonical_instantiated_sdl_digest, select_scenario_family
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import (
    AdmittedMixedCompositionBindingModel,
    BackendManifestV2Model,
    ExperimentBackendReferenceModel,
    ExperimentManifestReferenceModel,
    ExperimentReferenceModel,
    seal_mixed_composition_profile,
)
from raes_processor.trial_compiler import compile_admitted_trial_plan
from raes_processor.trial_compiler.profiles import realization_assignment_key
from sce_002_trial_compiler_fixture import _request


def _mixed_request(profile_factory=_alternative_profile, *, base_request=None):
    request = base_request or _request(run_count=2)
    pure = compile_admitted_trial_plan(request)
    assert pure.plan is not None
    assignments = {}
    profiles = {}
    contexts = {}
    profile_refs = []
    apparatus_manifests = dict(request.apparatus_manifests)
    for pure_entry in pure.plan.entries.values():
        outcomes = {selection.variation_point_id: selection.outcome for selection in pure_entry.selections}
        selected = select_scenario_family(request.family, outcomes)
        snapshot_ref = ExperimentReferenceModel(
            ref_kind="scenario-snapshot",
            ref_id=f"snapshot:compiler-family:{pure_entry.coordinate.replicate_id}",
            ref_version="instantiated-scenario-snapshot/v1",
            ref_digest=canonical_instantiated_sdl_digest(selected).value,
        )

        source = profile_factory()
        fields = source.model_dump(mode="python", exclude={"profile_digest"})
        profile_suffix = ":".join(
            filter(None, (pure_entry.coordinate.condition_id, pure_entry.coordinate.replicate_id))
        )
        fields["profile_id"] = f"profile:{profile_suffix}"
        for component_id, component in fields["components"].items():
            component["apparatus_identity_ref"] = f"apparatus:{component_id}"
            manifest_name = f"backend-{profile_suffix}-{component_id}"
            manifest_payload = next(iter(request.apparatus_manifests.values())).model_dump(mode="python")
            manifest_payload["identity"]["name"] = manifest_name
            manifest = BackendManifestV2Model.model_validate(manifest_payload)
            manifest_ref = ExperimentManifestReferenceModel(
                ref_kind="manifest",
                ref_id=manifest_name,
                ref_version=manifest.schema_version,
                ref_digest=canonical_json_digest(manifest.model_dump(mode="json")),
                subject_ref=ExperimentBackendReferenceModel(
                    ref_kind="backend",
                    ref_id=manifest_name,
                    ref_version=manifest.identity.version,
                ),
            )
            component["manifest_ref"] = manifest_ref.model_dump(mode="python")
            component["realization_envelope"] = request.realization_envelope.identity.model_dump(mode="python")
            apparatus_manifests[("backend", manifest_name, manifest.identity.version, manifest.schema_version)] = (
                manifest
            )
        fields["scenario_snapshot_ref"] = snapshot_ref
        profile = seal_mixed_composition_profile(**fields)
        profile_ref = ExperimentReferenceModel(
            ref_kind="profile",
            ref_id=profile.profile_id,
            ref_version=profile.profile_revision,
            ref_digest=profile.profile_digest,
        )
        assignments[realization_assignment_key(pure_entry.coordinate)] = AdmittedMixedCompositionBindingModel(
            profile_ref=profile_ref
        )
        profiles[profile.profile_id] = profile
        contexts[profile.profile_id] = replace(
            _context(profile),
            allocation_effects={
                (profile.profile_id, allocation_id): frozenset({f"effect:{allocation_id}"})
                for allocation_id in profile.allocations
            },
            resource_refs={profile.profile_id: frozenset({"range:compiler-fixture"})},
            component_projection_membership={
                (profile.profile_id, component_id): True for component_id in profile.components
            },
        )
        profile_refs.append(profile_ref)
    refs = request.input_refs.model_copy(update={"mixed_composition_profile_refs": profile_refs})
    return replace(
        request,
        input_refs=refs,
        realization_assignments=assignments,
        mixed_profiles=profiles,
        mixed_profile_contexts=contexts,
        mixed_realization_envelopes={
            request.realization_envelope.identity.envelope_id: request.realization_envelope,
        },
        apparatus_manifests=apparatus_manifests,
    )
