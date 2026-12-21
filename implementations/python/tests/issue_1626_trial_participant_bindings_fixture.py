"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from dataclasses import replace

from exp_719_factorial_allocation_fixture import _factorial_request
from issue_1015_mixed_staged_trial_admission_fixture import _mixed_request
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import ExperimentSpecModel


def _with_spec(request, payload):
    spec = ExperimentSpecModel.model_validate(payload)
    request = request.with_experiment(spec)
    return replace(
        request,
        input_refs=request.input_refs.model_copy(
            update={
                "binding_descriptor_set_ref": request.input_refs.binding_descriptor_set_ref.model_copy(
                    update={"ref_digest": canonical_json_digest(spec.binding_descriptors.model_dump(mode="json"))}
                )
            }
        ),
    )


def _participant_request(*, mixed: bool = False):
    request = _factorial_request()
    payload = request.experiment.model_dump(mode="json")
    payload.pop("factorial_design")
    allocation = payload["run_plan"]["allocation"]
    allocation["condition_assignments"] = {
        key: assignment
        for key, assignment in allocation["condition_assignments"].items()
        if assignment["factor_levels"]["path"] == "a"
    }
    allocation["compared_conditions"] = sorted(allocation["condition_assignments"])
    for assignment in allocation["condition_assignments"].values():
        assignment["required_bindings"] = [
            binding
            for binding in assignment["required_bindings"]
            if binding["target"]["plane"] == "participant-implementation"
        ]
    payload["binding_descriptors"]["descriptors"] = [
        binding
        for binding in payload["binding_descriptors"]["descriptors"]
        if binding["target"]["plane"] == "participant-implementation"
        and binding["source_condition_id"] in allocation["condition_assignments"]
    ]
    payload["run_plan"]["selection_policies"] = {
        "fixed-path": {
            "kind": "fixed",
            "policy_id": "fixed-path",
            "purpose": "fixed-configuration",
            "point_ref": "payload-path",
            "outcome": {"kind": "literal", "value": "/opt/a"},
            "output_bound": 1,
        }
    }
    request = _with_spec(request, payload)
    if mixed:
        request = _mixed_request(base_request=request)
        request = replace(
            request,
            realization_assignments={
                key: binding.model_copy(
                    update={"participant_manifest_refs": list(request.apparatus.participant_manifest_refs)}
                )
                for key, binding in request.realization_assignments.items()
            },
        )
    return request
