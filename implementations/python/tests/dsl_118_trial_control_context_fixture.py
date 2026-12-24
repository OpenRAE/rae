"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

from dataclasses import replace

from dsl_118_control_context_fixture import asset_payload, selection
from issue_1626_trial_participant_bindings_fixture import _participant_request, _with_spec
from raes.scenario import ExpandedScenario
from raes.validator import SemanticValidator
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import ParticipantImplementationManifestModel


def context_request(*, validator: bool = True):
    request = _participant_request()
    key, manifest = next(iter(request.participant_manifests.items()))
    # The SDL participant address is explicit, not inferred from an implementation label.
    participant_address = "agents.red"
    new_key = (participant_address, *key[1:])
    family_payload = request.family.model_dump(mode="python")
    family_payload["agents"] = {"red": {"role": "red"}}
    assets = {version: asset_payload(version=version) for version in ("one", "two")}
    family_payload["control_context_assets"] = assets
    family = ExpandedScenario.model_validate(family_payload)
    SemanticValidator(family).validate()
    family._set_semantic_validated(True)
    request = request.with_family(family)
    manifest_payload = manifest.model_dump(mode="json")
    registry = manifest_payload["configuration_registry"]
    registry["targets"].pop("policy.temperature")
    registry["targets"]["context.briefing"] = {
        "target_id": "context.briefing",
        "value_type": "string",
        "allowed_value_kinds": ["literal"],
        "sensitivity": "restricted",
        "control_context": {
            "slot_id": "briefing",
            "references": {
                "control_context_assets." + name: selection(asset)["asset_ref"] for name, asset in assets.items()
            },
        },
    }
    manifest = ParticipantImplementationManifestModel.model_validate(manifest_payload)
    refs = [
        ref.model_copy(
            update={
                "participant_address": participant_address,
                "manifest_digest": canonical_json_digest(manifest.model_dump(mode="json")),
            }
        )
        for ref in request.apparatus.participant_manifest_refs
    ]
    payload = request.experiment.model_dump(mode="json")
    for descriptor in payload["binding_descriptors"]["descriptors"]:
        descriptor["target"].update(participant_address=participant_address, target_id="context.briefing")
        descriptor["value_type"] = "string"
        descriptor["value"]["value"] = "control_context_assets." + (
            "one" if descriptor["value"]["value"] == 0 else "two"
        )
    for assignment in payload["run_plan"]["allocation"]["condition_assignments"].values():
        assignment["required_bindings"] = [
            d
            for d in payload["binding_descriptors"]["descriptors"]
            if d["source_condition_id"] == assignment["condition_id"]
        ]
    validators = {}
    if validator:
        from raes.participant_control_context import SDLControlContextConfigurationValidator

        validators[(registry["owner"]["validator_id"], registry["owner"]["validator_version"])] = (
            SDLControlContextConfigurationValidator(family)
        )
    request = replace(
        request,
        participant_manifests={new_key: manifest},
        apparatus=request.apparatus.model_copy(update={"participant_manifest_refs": refs}),
        participant_configuration_validators=validators,
    )
    return _with_spec(request, payload)
