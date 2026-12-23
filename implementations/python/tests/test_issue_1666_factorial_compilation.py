"""Typed factorial effects through compilation, reconstruction and realization."""

from dataclasses import replace

import pytest
from issue_1666_factorial_compilation_fixture import _treatment_request as _treatment_request
from issue_1666_factorial_compilation_fixture import _with_design as _with_design
from raes_contracts.canonical import canonical_json_bytes, canonical_json_digest
from raes_contracts.contracts import (
    ParticipantImplementationManifestModel,
)
from raes_processor.trial_compiler import compile_admitted_trial_plan
from raes_processor.trial_realization import instantiate_admitted_trial_entry, realize_admitted_trial_entry
from test_sce_002_trial_realization import _realization_inputs, _request_with_processor


@pytest.mark.parametrize("multiple", [False, True])
def test_crossed_models_prompts_and_structure_retain_every_effect(multiple):
    request = _treatment_request(multiple=multiple)
    result = compile_admitted_trial_plan(request)
    assert result.plan is not None, result.diagnostics
    plan = result.plan
    assert len(plan.entries) == (32 if multiple else 16)
    assert plan.profiles.treatment_profile == "factorial-treatments-v1"
    seen = set()
    for entry in plan.entries.values():
        assignment = request.experiment.run_plan.allocation.condition_assignments[entry.coordinate.condition_id]
        assert [
            selection.treatment for selection in entry.selections if selection.treatment
        ] == assignment.required_selections
        assert len(entry.participant_configurations) == (2 if multiple else 1)
        selected = instantiate_admitted_trial_entry(plan=plan, plan_entry_id=entry.plan_entry_id, family=request.family)
        present = "relay-47" in selected.nodes
        assert present == (assignment.factor_levels["terrain-x"] == "observed")
        if present:
            assert [job.scheduled_job_id for job in selected.nodes["relay-47"].runtime.scheduled_jobs] == ["audit"]
        assert selected.content["payload"].path == "/opt/a"
        configurations = []
        for configuration in entry.participant_configurations:
            values = {value.target_id: value for value in configuration.configuration.values}
            assert values["policy.mode"].origin == "default"
            assert values["context.briefing"].control_context_selection.asset_ref.asset_digest
            configurations.append((values["policy.model"].value.value, values["context.briefing"].value.value))
        seen.add((present, tuple(configurations)))
    assert len(seen) == (32 if multiple else 8)


def test_crossed_plan_reload_reconstruction_and_public_realization():
    from raes_contracts.contracts.admitted_trial_plan_ingress import parse_admitted_trial_plan_json

    request = _treatment_request()
    processor = _request_with_processor()
    request = replace(
        request,
        apparatus_manifests=processor.apparatus_manifests,
        apparatus=processor.apparatus.model_copy(
            update={"participant_manifest_refs": request.apparatus.participant_manifest_refs}
        ),
    )
    result = compile_admitted_trial_plan(request)
    assert result.plan is not None, result.diagnostics
    plan = parse_admitted_trial_plan_json(result.plan.model_dump_json())
    replay = compile_admitted_trial_plan(request, coordinate_partitions=(tuple(reversed(range(16))),))
    assert replay.plan is not None, replay.diagnostics
    assert canonical_json_bytes(plan.model_dump(mode="json")) == canonical_json_bytes(
        replay.plan.model_dump(mode="json")
    )
    entry = next(
        entry
        for entry in plan.entries.values()
        if any(selection.treatment and selection.outcome.member_id == "offline" for selection in entry.selections)
    )
    realized = realize_admitted_trial_entry(
        inputs=_realization_inputs(request, plan, request.task), plan_entry_id=entry.plan_entry_id
    )
    assert realized.participant_configurations == tuple(entry.participant_configurations)
    trial = realized.instantiated.instantiation_provenance.trial
    assert any(selection.record.get("treatment") for selection in trial.selections)


def test_distinct_prompt_descriptor_pins_with_equal_content_are_not_new_effects():
    result = compile_admitted_trial_plan(_treatment_request(same_prompts=True))
    assert result.plan is None
    assert result.diagnostics[0].code == "trial-compiler.factorial-conditions-indistinguishable"


@pytest.mark.parametrize("field", ["owner", "family", "digest", "target", "point", "member"])
def test_typed_owner_admission_rejects_the_whole_design(field):
    request = _treatment_request()
    payload = request.experiment.model_dump(mode="json")
    selection = payload["factorial_design"]["level_effects"]["terrain-x"]["isolated"]["selections"][0]
    if field == "owner":
        selection["owner"]["validator_id"] = "private-canary"
    elif field == "family":
        selection["target"]["scenario_family_id"] = "private-canary"
    elif field == "digest":
        selection["scenario_family_digest"] = "sha256:" + "f" * 64
    elif field in {"point", "target"}:
        selection["target"]["variation_point_id" if field == "point" else "target_id"] = "private-canary"
        if field == "point":
            payload["factorial_design"]["level_effects"]["terrain-x"]["observed"]["selections"][0]["target"][
                "variation_point_id"
            ] = "private-canary"
    else:
        selection["outcome"]["member_id"] = "private-canary"
    result = compile_admitted_trial_plan(_with_design(request, payload))
    assert result.plan is None
    assert result.diagnostics[0].code == "trial-compiler.selection-treatment-rejected"
    assert "private-canary" not in repr(result.diagnostics)


def test_public_example_runs_loader_compiler_readmission_and_one_entry():
    import runpy

    from paths import REPO_ROOT

    example = runpy.run_path(str(REPO_ROOT / "implementations/python/examples/factorial_treatments.py"))
    request = _treatment_request()
    processor = _request_with_processor()
    request = replace(
        request,
        apparatus_manifests=processor.apparatus_manifests,
        apparatus=processor.apparatus.model_copy(
            update={"participant_manifest_refs": request.apparatus.participant_manifest_refs}
        ),
    )
    plan = example["compile_example"](request)
    assert len(plan.entries) == 16
    entry = next(
        entry
        for entry in plan.entries.values()
        if any(selection.treatment and selection.outcome.member_id == "offline" for selection in entry.selections)
    )
    realized = example["realize_example"](
        plan,
        request,
        plan_entry_id=entry.plan_entry_id,
        backend_key=next(key for key in request.apparatus_manifests if key[0] == "backend"),
    )
    assert realized.participant_configurations == tuple(entry.participant_configurations)
    assert "relay-47" not in realized.instantiated.nodes


def test_typed_aliases_remain_canonical_through_source_aware_realization():
    request = _treatment_request()
    processor = _request_with_processor()
    key, manifest = next(iter(request.participant_manifests.items()))
    manifest_payload = manifest.model_dump(mode="json")
    manifest_payload["configuration_registry"]["targets"]["policy.model"]["aliases"] = ["model-choice"]
    manifest = ParticipantImplementationManifestModel.model_validate(manifest_payload)
    reference = request.apparatus.participant_manifest_refs[0].model_copy(
        update={"manifest_digest": canonical_json_digest(manifest.model_dump(mode="json"))}
    )
    request = replace(
        request,
        participant_manifests={key: manifest},
        apparatus_manifests=processor.apparatus_manifests,
        apparatus=processor.apparatus.model_copy(update={"participant_manifest_refs": [reference]}),
    )
    payload = request.experiment.model_dump(mode="json")
    for effects in payload["factorial_design"]["level_effects"]["operator-0-engine"].values():
        effects["bindings"][0]["target"]["target_id"] = "model-choice"
    request = _with_design(request, payload)
    result = compile_admitted_trial_plan(request)
    assert result.plan is not None, result.diagnostics
    plan = result.plan
    entry = next(
        entry
        for entry in plan.entries.values()
        if any(selection.treatment and selection.outcome.member_id == "offline" for selection in entry.selections)
    )
    inputs = replace(
        _realization_inputs(request, plan, request.task), participant_manifests=request.participant_manifests
    )
    realized = realize_admitted_trial_entry(inputs=inputs, plan_entry_id=entry.plan_entry_id)
    assert realized.participant_configurations == tuple(entry.participant_configurations)
    assert {binding.descriptor.target.target_id for binding in entry.bindings} == {"policy.model", "context.briefing"}
