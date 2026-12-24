"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from dataclasses import replace

from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import (
    ExperimentReferenceModel,
    ExperimentSpecModel,
    ParticipantImplementationManifestModel,
)
from sce_002_trial_compiler_fixture import _request, _spec, _with_participant_manifest


def _payload() -> dict:
    payload = _spec().model_dump(mode="json")
    payload["run_plan"].pop("target_run_count")
    payload["run_plan"]["selection_policies"] = {}
    payload["factors"] = {
        "path": {"name": "Payload path", "factor_kind": "treatment", "levels": ["a", "b"]},
        "agent": {"name": "Agent temperature", "factor_kind": "treatment", "levels": ["cold", "warm"]},
    }
    scenario_owner = {
        "contract_id": "sdl-authoring-input-v1",
        "contract_version": "1",
        "validator_id": "raes-selected-scenario",
        "validator_version": "1",
    }
    participant_owner = {
        "contract_id": "participant-configuration-result-v1",
        "contract_version": "1",
        "validator_id": "participant-config",
        "validator_version": "1",
    }
    payload["factorial_design"] = {
        "profile": "factorial-bindings-v1",
        "factor_ids": ["path", "agent"],
        "target_runs_per_condition": 2,
        "condition_bound": 4,
        "level_bindings": {
            "path": {
                level: [
                    {
                        "target": {
                            "plane": "scenario",
                            "scenario_family_id": "compiler-family",
                            "variation_point_id": "payload-path",
                            "target_id": "variables.payload_path",
                        },
                        "value_type": "string",
                        "value": {"kind": "literal", "value": value},
                        "owner": scenario_owner,
                    }
                ]
                for level, value in (("a", "/opt/a"), ("b", "/opt/b"))
            },
            "agent": {
                level: [
                    {
                        "target": {
                            "plane": "participant-implementation",
                            "participant_address": "agents.red",
                            "implementation_name": "reference-agent",
                            "implementation_version": "1.0.0",
                            "manifest_version": "participant-implementation-manifest/v1",
                            "target_id": "policy.temperature",
                        },
                        "value_type": "number",
                        "value": {"kind": "literal", "value": value},
                        "owner": participant_owner,
                    }
                ]
                for level, value in (("cold", 0.0), ("warm", 1.0))
            },
        },
    }
    return payload


def _factorial_request():
    request = _with_participant_manifest(_request())
    key, manifest = next(iter(request.participant_manifests.items()))
    payload = _payload()
    for bindings in payload["factorial_design"]["level_bindings"]["agent"].values():
        bindings[0]["target"].update(
            participant_address=key[0],
            implementation_name=key[1],
            implementation_version=key[2],
            manifest_version=key[3],
        )
    manifest_payload = manifest.model_dump(mode="json")
    manifest_payload["supported_contract_versions"] = sorted(
        set(manifest_payload["supported_contract_versions"])
        | {"experiment-binding-descriptors-v1", "participant-configuration-result-v1"}
    )
    manifest_payload["configuration_registry"] = {
        "owner": payload["factorial_design"]["level_bindings"]["agent"]["cold"][0]["owner"],
        "targets": {
            "policy.temperature": {
                "target_id": "policy.temperature",
                "value_type": "number",
                "allowed_value_kinds": ["literal"],
                "sensitivity": "public",
            },
            "policy.mode": {
                "target_id": "policy.mode",
                "value_type": "string",
                "allowed_value_kinds": ["literal"],
                "sensitivity": "public",
                "default": {"kind": "literal", "value": "safe"},
            },
        },
    }
    manifest = ParticipantImplementationManifestModel.model_validate(manifest_payload)
    reference = request.apparatus.participant_manifest_refs[0].model_copy(
        update={"manifest_digest": canonical_json_digest(manifest.model_dump(mode="json"))}
    )
    spec = ExperimentSpecModel.model_validate(payload)
    request = request.with_experiment(spec)
    return replace(
        request,
        participant_manifests={key: manifest},
        apparatus=request.apparatus.model_copy(update={"participant_manifest_refs": [reference]}),
        input_refs=request.input_refs.model_copy(
            update={
                "binding_descriptor_set_ref": ExperimentReferenceModel(
                    ref_kind="other",
                    ref_id="factorial-bindings",
                    ref_digest=canonical_json_digest(spec.binding_descriptors.model_dump(mode="json")),
                )
            }
        ),
    )
