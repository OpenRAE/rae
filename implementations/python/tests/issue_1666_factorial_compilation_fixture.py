"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from copy import deepcopy
from dataclasses import replace

from dsl_118_trial_control_context_fixture import context_request
from issue_1625_structural_variation_fixture import _family
from raes.canonical import canonical_sdl_digest
from raes.participant_control_context import SDLControlContextConfigurationValidator
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import (
    ExperimentReferenceModel,
    ExperimentSpecModel,
    ParticipantImplementationManifestModel,
)
from raes_contracts.participant_control_context import control_context_asset_reference


def _with_design(request, payload):
    payload = deepcopy(payload)
    payload.pop("binding_descriptors", None)
    payload["run_plan"].pop("allocation", None)
    spec = ExperimentSpecModel.model_validate(payload)
    request = request.with_experiment(spec)
    descriptor_ref = request.input_refs.binding_descriptor_set_ref
    if spec.binding_descriptors is not None:
        descriptor_ref = ExperimentReferenceModel(
            ref_kind="other",
            ref_id="factorial-bindings",
            ref_digest=canonical_json_digest(spec.binding_descriptors.model_dump(mode="json")),
        )
    else:
        descriptor_ref = None
    return replace(
        request,
        input_refs=request.input_refs.model_copy(update={"binding_descriptor_set_ref": descriptor_ref}),
    )


def _treatment_request(*, multiple=False, same_prompts=False):
    request = context_request()
    family_payload = request.family.model_dump(mode="python", by_alias=True)
    family_payload["nodes"]["relay-47"] = deepcopy(family_payload["nodes"]["primary"])
    family_payload["nodes"]["relay-47"]["runtime"] = {
        "scheduled_jobs": [{"scheduled_job_id": "audit"}, {"scheduled_job_id": "rotate"}]
    }
    family_payload["infrastructure"]["relay-47"] = {"count": 1}
    family_payload["variation_points"]["deployment-shape"] = {
        "kind": "alternative",
        "target": {"kind": "structural", "owner": "relay-47", "slot": "nodes.presence"},
        "alternatives": {
            "offline": {"kind": "node-presence", "present": False},
            "instrumented": {
                "kind": "node-presence",
                "present": True,
                "inventory": {"nodes.runtime.scheduled_jobs": ["nodes.relay-47.runtime.scheduled_jobs.audit"]},
            },
        },
    }
    if not same_prompts:
        family_payload["control_context_assets"]["two"]["content"]["checksum"]["value"] = "b" * 64
    if multiple:
        family_payload["agents"]["observer-9"] = {"role": "blue"}
    family = _family(family_payload)
    request = request.with_family(family)
    key, manifest = next(iter(request.participant_manifests.items()))
    manifest_payload = manifest.model_dump(mode="json")
    registry = manifest_payload["configuration_registry"]
    registry["targets"]["policy.model"] = {
        "target_id": "policy.model",
        "value_type": "string",
        "allowed_value_kinds": ["literal"],
        "sensitivity": "public",
        "default": {"kind": "literal", "value": "compact"},
    }
    registry["targets"]["context.briefing"]["control_context"]["references"] = {
        "control_context_assets." + name: control_context_asset_reference(asset).model_dump(mode="json")
        for name, asset in family.control_context_assets.items()
    }
    manifest = ParticipantImplementationManifestModel.model_validate(manifest_payload)
    addresses = ["agents.red", "agents.observer-9"] if multiple else ["agents.red"]
    manifests = {(address, *key[1:]): manifest for address in addresses}
    refs = [
        request.apparatus.participant_manifest_refs[0].model_copy(
            update={
                "participant_address": address,
                "manifest_digest": canonical_json_digest(manifest.model_dump(mode="json")),
            }
        )
        for address in addresses
    ]
    request = replace(
        request,
        participant_manifests=manifests,
        apparatus=request.apparatus.model_copy(update={"participant_manifest_refs": refs}),
        participant_configuration_validators={
            ("participant-config", "1"): SDLControlContextConfigurationValidator(family)
        },
    )
    payload = request.experiment.model_dump(mode="json")
    payload["factors"] = {}
    effects = {}
    for index, address in enumerate(addresses):
        for suffix, target_id, levels in (
            ("engine", "policy.model", {"small": "compact", "wide": "large"}),
            (
                "brief",
                "context.briefing",
                {"plain": "control_context_assets.one", "revised": "control_context_assets.two"},
            ),
        ):
            factor = f"operator-{index}-{suffix}"
            payload["factors"][factor] = {"name": factor, "factor_kind": "treatment", "levels": list(levels)}
            effects[factor] = {
                level: {
                    "bindings": [
                        {
                            "target": {
                                "plane": "participant-implementation",
                                "participant_address": address,
                                "implementation_name": key[1],
                                "implementation_version": key[2],
                                "manifest_version": key[3],
                                "target_id": target_id,
                            },
                            "value_type": "string",
                            "value": {"kind": "literal", "value": value},
                            "owner": registry["owner"],
                        }
                    ]
                }
                for level, value in levels.items()
            }
    payload["factors"]["terrain-x"] = {
        "name": "Optional relay",
        "factor_kind": "treatment",
        "levels": ["isolated", "observed"],
    }
    effects["terrain-x"] = {
        level: {
            "selections": [
                {
                    "target": {
                        "plane": "scenario",
                        "scenario_family_id": family.name,
                        "variation_point_id": "deployment-shape",
                        "target_id": "nodes.relay-47.presence",
                    },
                    "scenario_family_digest": canonical_sdl_digest(family).value,
                    "owner": {
                        "contract_id": "sdl-authoring-input-v1",
                        "contract_version": "1",
                        "validator_id": "raes-selected-scenario",
                        "validator_version": "1",
                    },
                    "outcome": {"kind": "member", "member_id": member},
                }
            ]
        }
        for level, member in (("isolated", "offline"), ("observed", "instrumented"))
    }
    payload["factorial_design"] = {
        "profile": "factorial-treatments-v1",
        "factor_ids": list(effects),
        "level_effects": effects,
        "target_runs_per_condition": 1 if multiple else 2,
        "condition_bound": 32,
    }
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
    return _with_design(request, payload)
