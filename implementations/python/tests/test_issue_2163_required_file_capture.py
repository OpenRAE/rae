"""Whole-file retention is distinct from coverage and content interpretation."""

import hashlib
import io
from dataclasses import replace

import pytest
from raes_backend_protocols.manifest import backend_manifest_v2_model
from raes_backend_stubs.stubs import create_stub_manifest
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.contracts import ExperimentCaptureSpecModel, ExperimentEvidenceRecordModel
from raes_contracts.contracts.evidence_satisfaction import validate_experiment_run_evidence
from test_issue_1112_capture_admission import _evidence_bundle, _offer


def file_bundle(media_type="application/vnd.tcpdump.pcap"):
    task, run, spec, record, _ = _evidence_bundle()
    payload = b"\xd4\xc3\xb2\xa1\x00retained original bytes\xff"
    artifact = run.evidence_artifacts[0]
    artifact.media_type = media_type
    artifact.size_bytes = len(payload)
    artifact.checksum.value = hashlib.sha256(payload).hexdigest()
    spec_data = spec.model_dump(mode="json")
    requirement = spec_data["capture_requirements"]["auth-log-evidence"]
    requirement.update(output_contract="whole-file-v1", field_selectors=[], expected_media_types=[media_type])
    record_data = record.model_dump(mode="json")
    record_data.update(output_contract="whole-file-v1", raw_content={"artifact_ref": artifact.model_dump(mode="json")})
    record_data["collection_coverage"] = {
        "status": "complete",
        "started_at": run.started_at,
        "ended_at": run.ended_at,
        "configuration_digest": canonical_json_digest(
            {
                "apparatus": run.apparatus_context.model_dump(mode="json"),
                "parameter_set": [item.model_dump(mode="json") for item in run.parameter_set],
            }
        ),
    }
    return (
        task,
        run,
        ExperimentCaptureSpecModel.model_validate(spec_data),
        ExperimentEvidenceRecordModel.model_validate(record_data),
        payload,
    )


def backend_for(spec, media=None):
    requirement = next(iter(spec.capture_requirements.values()))
    base = create_stub_manifest()
    base = replace(base, identity=replace(base.identity, name="stub-backend", version="0.1.0"))
    offer = _offer(
        output_contract="whole-file-v1",
        field_selectors=(),
        media_types=frozenset(media or requirement.expected_media_types),
        capture_kind=requirement.capture_kind,
        scopes=frozenset({requirement.capture_scope}),
        channel_refs=frozenset({requirement.channel_ref.ref_id}),
        window_kinds=frozenset({"run"}),
        integrity_modes=frozenset(requirement.integrity_requirements),
        sensitivity=requirement.sensitivity,
        retention_policy_refs=frozenset({requirement.retention_policy} if requirement.retention_policy else ()),
    )
    observation = replace(
        base.observation,
        capture_offers=(offer,),
        supported_media_types=base.observation.supported_media_types | offer.media_types,
    )
    return replace(
        base,
        supported_contract_versions=base.supported_contract_versions | {"whole-file-v1"},
        capabilities=replace(base.capabilities, observation=observation),
    )


def prove(bundle, readers=None):
    task, run, spec, record, payload = bundle
    return validate_experiment_run_evidence(
        task,
        run,
        backend_manifest=backend_manifest_v2_model(backend_for(spec)),
        capture_specs={spec.capture_spec_id: spec},
        evidence_records={record.evidence_record_id: record},
        artifact_readers={run.evidence_artifacts[0].artifact_id: io.BytesIO(payload)} if readers is None else readers,
    )


@pytest.mark.parametrize("media_type", ["application/vnd.tcpdump.pcap", "application/octet-stream"])
def test_required_file_proves_exact_bytes_without_format_parser(media_type):
    bundle = file_bundle(media_type)
    proof = prove(bundle)
    assert proof.satisfies(bundle[1], bundle[0].evaluation_protocol.observation_requirements[0])
    assert _offer(output_contract="whole-file-v1", field_selectors=(), media_types=frozenset({media_type}))


@pytest.mark.parametrize(
    "failure",
    [
        "reader",
        "short",
        "extra",
        "checksum",
        "media",
        "source",
        "run",
        "configuration",
        "period",
        "incomplete",
        "unknown",
        "loss",
        "substitution",
    ],
)
def test_file_satisfaction_rejects_invalid_bytes_or_collection(failure):
    task, run, spec, record, payload = file_bundle()
    readers = None
    if failure == "reader":
        readers = {}
    elif failure == "short":
        payload = payload[:-1]
    elif failure == "extra":
        payload += b"x"
    elif failure == "checksum":
        payload = b"x" * len(payload)
    elif failure == "media":
        spec.capture_requirements["auth-log-evidence"].expected_media_types = ["application/octet-stream"]
    elif failure == "source":
        record.source_refs[0].ref_id = "other-source"
    elif failure == "run":
        record.run_ref.ref_id = "other-run"
    elif failure == "configuration":
        record.collection_coverage.configuration_digest = "sha256:" + "0" * 64
    elif failure == "period":
        record.collection_coverage.started_at = run.ended_at
    elif failure in {"incomplete", "unknown"}:
        record.collection_coverage.status = failure
    elif failure == "loss":
        record.raw_content.loss_disclosure = "Collector dropped packets."
    elif failure == "substitution":
        record.raw_content.artifact_ref.source = "substituted collector"
    with pytest.raises(ValueError):
        prove((task, run, spec, record, payload), readers)


@pytest.mark.parametrize("selectors", [[""], ["/0"], ["*"], ["capture.pcap"]])
def test_file_selectors_cannot_claim_structured_content(selectors):
    bundle = file_bundle()
    bundle[2].capture_requirements["auth-log-evidence"].field_selectors = selectors
    with pytest.raises(ValueError):
        prove(bundle)
    offer_selectors = tuple(selectors)
    media_types = frozenset({"application/octet-stream"})
    with pytest.raises(ValueError):
        _offer(
            output_contract="whole-file-v1",
            field_selectors=offer_selectors,
            media_types=media_types,
        )


def test_checksum_cannot_satisfy_requested_format_check():
    media_types = frozenset({"application/vnd.tcpdump.pcap"})
    with pytest.raises(ValueError, match="output_contract"):
        _offer(
            output_contract="pcap-format-check-v1",
            field_selectors=(),
            media_types=media_types,
        )


def test_whole_file_sdl_and_manifest_round_trip():
    from raes_contracts.contracts import ObservationCaptureOfferModel
    from raes_contracts.evidence_requirements import EvidenceRequirement
    from test_issue_1112_capture_admission import _capture_scenario

    data = _capture_scenario().evidence_requirements["attacker-action-log"].model_dump(mode="json")
    data.update(output_contract="whole-file-v1", field_selectors=[], media_types=["application/octet-stream"])
    assert EvidenceRequirement.model_validate(data).field_selectors == []
    offer = _offer(
        output_contract="whole-file-v1", field_selectors=(), media_types=frozenset({"application/octet-stream"})
    )
    assert ObservationCaptureOfferModel.model_validate(offer.to_payload()).field_selectors == []


def test_limits_reject_before_reader_callbacks():
    from raes_contracts.artifact_bytes import AssociatedArtifactValidationLimits

    task, run, spec, record, payload = file_bundle()

    class Unreadable(io.BytesIO):
        def read(self, size=-1):
            pytest.fail("over-limit capture reached reader")

    backend = backend_manifest_v2_model(backend_for(spec))
    readers = {run.evidence_artifacts[0].artifact_id: Unreadable(payload)}
    limits = AssociatedArtifactValidationLimits(max_artifact_bytes=0)
    with pytest.raises(ValueError, match="limit"):
        validate_experiment_run_evidence(
            task,
            run,
            backend_manifest=backend,
            capture_specs={spec.capture_spec_id: spec},
            evidence_records={record.evidence_record_id: record},
            artifact_readers=readers,
            limits=limits,
        )


def test_same_file_can_also_require_independent_structured_validation():
    task, run, spec, record, payload = _evidence_bundle()
    requirement = spec.capture_requirements["auth-log-evidence"]
    spec.capture_requirements["a-file"] = requirement.model_copy(
        update={
            "requirement_id": "a-file",
            "output_contract": "whole-file-v1",
            "field_selectors": [],
        }
    )
    file_record = record.model_dump(mode="json")
    file_record.update(
        evidence_record_id="file-record",
        capture_requirement_ref="a-file",
        output_contract="whole-file-v1",
        collection_coverage=file_bundle()[3].collection_coverage.model_dump(mode="json"),
    )
    second = ExperimentEvidenceRecordModel.model_validate(file_record)
    run.traceability.evidence_record_refs.append(
        run.traceability.evidence_record_refs[0].model_copy(update={"ref_id": "file-record"})
    )
    proof = validate_experiment_run_evidence(
        task,
        run,
        backend_manifest=backend_manifest_v2_model(backend_for(spec)),
        capture_specs={spec.capture_spec_id: spec},
        evidence_records={record.evidence_record_id: record, second.evidence_record_id: second},
        artifact_readers={run.evidence_artifacts[0].artifact_id: io.BytesIO(payload)},
    )
    assert len(proof.bindings) == 2


def test_broken_reader_fails_with_contract_error():
    bundle = file_bundle()

    class Broken(io.BytesIO):
        def read(self, size=-1):
            raise OSError("private collector path")

    readers = {bundle[1].evidence_artifacts[0].artifact_id: Broken()}
    with pytest.raises(ValueError):
        prove(bundle, readers)


def test_file_admission_requires_complete_coherent_offer():
    from dataclasses import replace

    from raes_contracts.evidence_requirements import EvidenceRequirement
    from raes_processor.capture_admission import capture_admission_diagnostics, compile_scenario_capture_demands
    from test_issue_1112_capture_admission import _capture_scenario, _manifest_with_offers

    scenario = _capture_scenario()
    data = scenario.evidence_requirements["attacker-action-log"].model_dump(mode="json")
    data.update(output_contract="whole-file-v1", field_selectors=[], media_types=["application/octet-stream"])
    scenario.evidence_requirements["attacker-action-log"] = EvidenceRequirement.model_validate(data)
    demand = compile_scenario_capture_demands(scenario)
    offer = _offer(
        output_contract="whole-file-v1", field_selectors=(), media_types=frozenset({"application/octet-stream"})
    )
    observation = _manifest_with_offers().observation
    observation = replace(
        observation,
        supported_media_types=observation.supported_media_types | {"application/octet-stream"},
        capture_offers=(offer,),
    )
    assert capture_admission_diagnostics(demand, observation) == []
    assert capture_admission_diagnostics(
        demand, replace(observation, capture_offers=(replace(offer, fidelity="lossy"),))
    )


def test_generic_file_has_a_resolvable_verification_owner():
    from raes_contracts.contracts.evidence_output_contracts import resolve_evidence_output_contract

    assert callable(resolve_evidence_output_contract("whole-file-v1").verify_bytes)


def test_unsupported_file_period_fails_before_capture_admission():
    data = file_bundle()[2].model_dump(mode="json")
    window = data["capture_windows"][0]
    window.update(window_kind="manual", ends_at=None)
    with pytest.raises(ValueError, match="bounded"):
        ExperimentCaptureSpecModel.model_validate(data)


@pytest.mark.parametrize(
    "name,media",
    [("whole-file-pcap", "application/vnd.tcpdump.pcap"), ("whole-file-binary", "application/octet-stream")],
)
def test_published_file_fixtures_have_content_backed_satisfaction(name, media):
    import json

    from jsonschema import Draft202012Validator
    from paths import REPO_ROOT

    task, run, _, _, payload = file_bundle(media)
    models = []
    for contract, model in [
        ("experiment-capture-spec-v1", ExperimentCaptureSpecModel),
        ("experiment-evidence-record-v1", ExperimentEvidenceRecordModel),
    ]:
        data = json.loads(
            (REPO_ROOT / "contracts/fixtures/experiment-core" / contract / "valid" / (name + ".json")).read_text()
        )
        schema = json.loads((REPO_ROOT / "contracts/schemas/experiment-core" / (contract + ".json")).read_text())
        Draft202012Validator(schema).validate(data)
        models.append(model.model_validate(data))
    retained = (
        REPO_ROOT / "contracts/fixtures/experiment-core/experiment-evidence-record-v1/payloads/retained-file.bin"
    ).read_bytes()
    assert retained == payload
    assert prove((task, run, *models, retained)).bindings


@pytest.mark.parametrize("status", ["incomplete", "unknown"])
def test_retained_bytes_do_not_promote_collection_status(status):
    from raes_contracts.artifact_bytes import read_artifact_bytes

    task, run, spec, record, payload = file_bundle()
    record.collection_coverage.status = status
    size, checksum, content = read_artifact_bytes(io.BytesIO(payload), "sha256", len(payload))
    assert size == len(payload)
    assert checksum == hashlib.sha256(payload).hexdigest()
    assert content == b""
    with pytest.raises(ValueError, match="coverage"):
        prove((task, run, spec, record, payload))
    assert record.collection_coverage.status == status


def test_original_packet_capture_record_binds_to_network_requirement():
    task, run, spec, record, payload = file_bundle()
    spec.capture_requirements["auth-log-evidence"].capture_kind = "packet-capture"
    spec.capture_requirements["auth-log-evidence"].capture_scope = "network"
    record.evidence_kind = "packet-capture"
    assert prove((task, run, spec, record, payload)).bindings
    record.evidence_kind = "log"
    with pytest.raises(ValueError, match="kind"):
        prove((task, run, spec, record, payload))
