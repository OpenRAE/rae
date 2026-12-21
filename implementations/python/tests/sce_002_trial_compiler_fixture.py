"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

import json
from dataclasses import replace

from contract_fixtures import load_contract_fixture
from paths import REPO_ROOT
from raes import admit_scenario_family, parse_sdl
from raes.canonical import canonical_sdl_digest
from raes.scenario import ExpandedScenario
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import (
    AdmittedApparatusBindingModel,
    AdmittedParticipantManifestReferenceModel,
    AdmittedTrialPlanInputRefsModel,
    BackendManifestV2Model,
    CleanStateRequirementModel,
    CleanupObligationModel,
    CleanupResourceBoundaryModel,
    ExperimentBackendReferenceModel,
    ExperimentCaptureSpecModel,
    ExperimentManifestReferenceModel,
    ExperimentReferenceModel,
    ExperimentScenarioFamilyReferenceModel,
    ExperimentSpecModel,
    ExperimentTaskModel,
    ParticipantImplementationManifestModel,
    TrialCleanupTemplateModel,
    TrialExecutionAuthorityModel,
)
from raes_contracts.realization_envelope import BackendRealizationEnvelopeModel
from raes_processor.trial_compiler import TrialCompilationRequest

_EXPERIMENT_FIXTURE = (
    REPO_ROOT
    / "contracts"
    / "fixtures"
    / "experiment-core"
    / "experiment-authoring-input-v1"
    / "valid"
    / "reference.json"
)


_TASK_FIXTURE = (
    REPO_ROOT / "contracts" / "fixtures" / "experiment-core" / "experiment-task-v1" / "valid" / "reference.json"
)


_CAPTURE_SPEC_FIXTURE = (
    REPO_ROOT / "contracts" / "fixtures" / "experiment-core" / "experiment-capture-spec-v1" / "valid" / "reference.json"
)


_ENVELOPE_FIXTURE = (
    REPO_ROOT / "contracts" / "fixtures" / "realization-envelope" / "realization-envelope-v1" / "valid" / "generic.json"
)


_BACKEND_MANIFEST_FIXTURE = (
    REPO_ROOT / "contracts" / "fixtures" / "backend-manifest" / "backend-manifest-v2" / "valid" / "stub.json"
)


_PARTICIPANT_MANIFEST_FIXTURE = (
    REPO_ROOT
    / "contracts"
    / "fixtures"
    / "participant-implementation-manifest"
    / "participant-implementation-manifest-v1"
    / "valid"
    / "reference.json"
)


def _family() -> ExpandedScenario:
    payload: dict[str, object] = {
        "name": "compiler-family",
        "variables": {
            "payload_path": {
                "type": "string",
                "default": "/opt/a",
                "allowed_values": ["/opt/a", "/opt/b"],
            }
        },
        "nodes": {
            "primary": {
                "type": "compute",
                "os": "linux",
                "resources": {"ram": "1 gib", "cpu": 1},
            }
        },
        "content": {
            "payload": {
                "type": "file",
                "target": "primary",
                "path": "${payload_path}",
            }
        },
        "variation_points": {
            "payload-path": {
                "kind": "parameter",
                "target": {"kind": "variable", "variable": "payload_path"},
                "domain": {"kind": "enum", "values": ["/opt/b", "/opt/a"]},
            }
        },
    }
    return admit_scenario_family(parse_sdl(json.dumps(payload)))


def _spec(*, run_count: int = 2, sample: bool = False) -> ExperimentSpecModel:
    payload = json.loads(_EXPERIMENT_FIXTURE.read_text(encoding="utf-8"))
    payload["intended_scenario_ref"] = {"ref_kind": "scenario", "ref_id": "compiler-family"}
    payload["factors"] = {}
    run_plan = payload["run_plan"]
    run_plan.pop("allocation")
    run_plan["target_run_count"] = run_count
    run_plan["red_variant_selections"] = {}
    run_plan["stochastic_controls"] = []
    if sample:
        run_plan["stochastic_controls"] = [
            {
                "control_id": "sample-control",
                "role": "sampling",
                "executable_binding": {
                    "profile_ref": {
                        "ref_kind": "profile",
                        "ref_id": "blake3-xof-v1",
                        "ref_version": "random-stream-profile/v1",
                    },
                    "namespace": "compiler-sampling",
                    "root_entropy": {
                        "kind": "public-seed",
                        "encoding": "hex-fixed-width",
                        "value": "01" * 32,
                    },
                },
            }
        ]
        run_plan["selection_policies"] = {
            "sample-path": {
                "kind": "sample",
                "policy_id": "sample-path",
                "purpose": "nuisance-variation",
                "point_ref": "payload-path",
                "algorithm_profile": "uniform-index-v1",
                "distribution": "uniform",
                "replacement": "with-replacement",
                "sample_count": run_count,
                "output_bound": run_count,
                "stochastic_control_ref": "sample-control",
            }
        }
    else:
        run_plan["selection_policies"] = {
            "enumerate-path": {
                "kind": "enumerate",
                "policy_id": "enumerate-path",
                "purpose": "nuisance-variation",
                "point_ref": "payload-path",
                "output_bound": run_count,
            }
        }
    return ExperimentSpecModel.model_validate(payload)


def _execution_authority() -> TrialExecutionAuthorityModel:
    return TrialExecutionAuthorityModel(
        attempt_timeout_seconds=600,
        on_timeout="cleanup-and-fail",
        on_cancellation="cleanup-and-fail",
        cleanup=TrialCleanupTemplateModel(
            clean_state=CleanStateRequirementModel(
                mode="fresh",
                boundary_refs=["range"],
                verification_probe_refs=["probe:fresh"],
            ),
            resource_boundaries={
                "range": CleanupResourceBoundaryModel(
                    boundary_id="range",
                    resource_kind="range-instance",
                    owner_ref="apparatus:range",
                    resource_refs=["range:compiler-fixture"],
                )
            },
            cleanup_obligations={
                "destroy": CleanupObligationModel(
                    obligation_id="destroy",
                    boundary_refs=["range"],
                    action_kind="destroy",
                    triggers=["success", "failure", "cancellation", "timeout", "abort"],
                    requirement="required",
                    idempotency="idempotent",
                    verification_probe_refs=["probe:absent"],
                    timeout_seconds=120,
                )
            },
            retry_policy={"max_attempts": 1, "after_effect_policy": "disallow"},
        ),
    )


def _request(*, run_count: int = 2, sample: bool = False) -> TrialCompilationRequest:
    family = _family()
    family_digest = canonical_sdl_digest(family).value
    experiment = _spec(run_count=run_count, sample=sample)
    task = ExperimentTaskModel.model_validate_json(_TASK_FIXTURE.read_text(encoding="utf-8"))
    capture_payload = json.loads(_CAPTURE_SPEC_FIXTURE.read_text(encoding="utf-8"))
    capture_requirement = next(iter(capture_payload["capture_requirements"].values()))
    capture_payload["capture_requirements"] = {
        "auth-log-evidence": {
            **capture_requirement,
            "requirement_id": "auth-log-evidence",
        }
    }
    capture_spec = ExperimentCaptureSpecModel.model_validate(capture_payload)
    authoring_digest = canonical_json_digest(experiment.model_dump(mode="json"))
    envelope = BackendRealizationEnvelopeModel.model_validate(load_contract_fixture(_ENVELOPE_FIXTURE))
    manifest_payload = json.loads(_BACKEND_MANIFEST_FIXTURE.read_text(encoding="utf-8"))
    manifest_payload["identity"] = {"name": "backend-a", "version": "1"}
    manifest_payload["supported_contract_versions"].append("realization-envelope-v1")
    manifest_payload["realization_envelope"] = envelope.identity.model_dump(mode="json")
    manifest_payload["capabilities"]["provisioner"]["operating_systems"] = [
        {"family": "linux", "distribution": "ubuntu", "versions": ["22.04"]}
    ]
    manifest_payload["capabilities"]["observation"]["capture_offers"] = [
        {
            "offer_id": "compiler-fixture-auth-log-evidence",
            "offer_version": "1.0.0",
            "output_contract": capture_requirement["output_contract"],
            "field_selectors": capture_requirement["field_selectors"],
            "artifact_roles": capture_requirement["required_artifact_roles"],
            "media_types": capture_requirement["expected_media_types"],
            "capture_kind": capture_requirement["capture_kind"],
            "source_classes": ["experiment-capture-spec"],
            "source_refs": [],
            "scopes": [capture_requirement["capture_scope"]],
            "channel_kinds": [],
            "channel_refs": [capture_requirement["channel_ref"]["ref_id"]],
            "window_kinds": ["run"],
            "integrity_modes": capture_requirement["integrity_requirements"],
            "sensitivity": capture_requirement["sensitivity"],
            "availability": "available",
            "fidelity": "complete",
            "disclosure": "full",
            "retention_policy_refs": [capture_requirement["retention_policy"]],
            "export_policy": "not-required",
        }
    ]
    manifest_payload["realization_support"][0]["observation_capabilities"]["operating-system"] = {
        "verification_scope": "presence",
        "observation_strength": "guest-observed",
    }
    manifest = BackendManifestV2Model.model_validate(manifest_payload)
    manifest_ref = ExperimentManifestReferenceModel(
        ref_kind="manifest",
        ref_id="backend-a",
        ref_version="backend-manifest/v2",
        ref_digest=canonical_json_digest(manifest.model_dump(mode="json")),
        subject_ref=ExperimentBackendReferenceModel(ref_kind="backend", ref_id="backend-a", ref_version="1"),
    )
    apparatus = AdmittedApparatusBindingModel(
        manifest_refs=[manifest_ref],
        realization_envelope=envelope.identity,
        capability_refs=(
            sorted(experiment.apparatus_intent.required_capabilities) if experiment.apparatus_intent is not None else []
        ),
    )
    refs = AdmittedTrialPlanInputRefsModel(
        authoring_input_ref=ExperimentReferenceModel(
            ref_kind="authoring-input",
            ref_id=experiment.spec_id,
            ref_version=experiment.spec_version,
            ref_digest=authoring_digest,
        ),
        task_ref=experiment.task_ref,
        task_digest=canonical_json_digest(task.model_dump(mode="json")),
        scenario_family_ref=ExperimentScenarioFamilyReferenceModel(
            ref_kind="scenario-family",
            ref_id=family.name,
            ref_version="expanded-scenario-family/v1",
            ref_digest=family_digest,
        ),
        capture_spec_refs=[
            ExperimentReferenceModel(
                ref_kind="capture-spec",
                ref_id=capture_spec.capture_spec_id,
                ref_version=capture_spec.spec_version,
                ref_digest=canonical_json_digest(capture_spec.model_dump(mode="json")),
            )
        ],
    )
    return TrialCompilationRequest(
        family=family,
        experiment=experiment,
        task=task,
        input_refs=refs,
        apparatus=apparatus,
        realization_envelope=envelope,
        execution_authority=_execution_authority(),
        apparatus_manifests={
            ("backend", "backend-a", "1", "backend-manifest/v2"): manifest,
        },
        capture_specs={capture_spec.capture_spec_id: capture_spec},
    )


def _with_participant_manifest(
    request: TrialCompilationRequest,
) -> TrialCompilationRequest:
    manifest = ParticipantImplementationManifestModel.model_validate_json(
        _PARTICIPANT_MANIFEST_FIXTURE.read_text(encoding="utf-8")
    )
    participant_address = "participants.red"
    reference = AdmittedParticipantManifestReferenceModel(
        participant_address=participant_address,
        implementation_name=manifest.identity.name,
        implementation_version=manifest.identity.version,
        manifest_version=manifest.schema_version,
        manifest_digest=canonical_json_digest(manifest.model_dump(mode="json")),
    )
    key = (
        participant_address,
        manifest.identity.name,
        manifest.identity.version,
        manifest.schema_version,
    )
    apparatus = request.apparatus.model_copy(
        update={"participant_manifest_refs": [reference]},
    )
    return replace(
        request,
        apparatus=apparatus,
        participant_manifests={key: manifest},
    )
