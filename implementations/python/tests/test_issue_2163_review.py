"""Regression tests for the required-file capture review findings."""

from functools import partial

import pytest
from raes_backend_protocols.manifest import backend_manifest_from_v2_model, backend_manifest_v2_model
from raes_contracts.contracts import ExperimentCaptureSpecModel
from test_issue_1112_capture_admission import _evidence_bundle
from test_issue_2163_required_file_capture import backend_for, file_bundle, prove


def test_complete_backend_manifest_round_trip_supports_whole_files():
    manifest = backend_for(file_bundle()[2])
    assert backend_manifest_from_v2_model(backend_manifest_v2_model(manifest)) == manifest
    from raes_processor.capture_admission import capture_admission_diagnostics, compile_capture_spec_demands

    restored = backend_manifest_from_v2_model(backend_manifest_v2_model(manifest))
    assert capture_admission_diagnostics(compile_capture_spec_demands((file_bundle()[2],)), restored.observation) == []


def test_file_satisfaction_requires_original_backend_offer_context():
    import io

    from raes_contracts.contracts.evidence_satisfaction import validate_experiment_run_evidence

    task, run, spec, record, payload = file_bundle()
    readers = {run.evidence_artifacts[0].artifact_id: io.BytesIO(payload)}
    with pytest.raises(ValueError, match="backend"):
        validate_experiment_run_evidence(
            task,
            run,
            capture_specs={spec.capture_spec_id: spec},
            evidence_records={record.evidence_record_id: record},
            artifact_readers=readers,
        )


def test_multiple_required_file_windows_fail_before_effects():
    data = file_bundle()[2].model_dump(mode="json")
    data["capture_windows"].append({**data["capture_windows"][0], "window_id": "second"})
    data["capture_requirements"]["auth-log-evidence"]["window_refs"].append("second")
    with pytest.raises(ValueError, match="one.*window"):
        ExperimentCaptureSpecModel.model_validate(data)


def test_legacy_record_serialization_omits_absent_coverage():
    record = _evidence_bundle()[3]
    assert "collection_coverage" not in record.model_dump(mode="json")


def test_supplied_record_cannot_override_retained_original():
    from raes_contracts.contracts.evidence_satisfaction import _validate_supplied_evidence_sets
    from raes_contracts.contracts.experiment_execution_accounting import ExperimentExecutionAccountingModel

    _, run, spec, record, _ = file_bundle()
    original = record.model_copy(deep=True)
    original.collection_coverage.status = "incomplete"
    run.execution_accounting = ExperimentExecutionAccountingModel.model_validate(
        {
            "plan_id": "plan",
            "plan_digest": "sha256:" + "1" * 64,
            "plan_entry_id": "entry",
            "entry_digest": "sha256:" + "2" * 64,
            "attempts": [
                {
                    "execution_attempt_id": "attempt",
                    "attempt": 1,
                    "started_at": run.started_at,
                    "execution_status": "succeeded",
                    "evidence_records": [original.model_dump(mode="json")],
                }
            ],
        }
    )
    with pytest.raises(ValueError, match="retained"):
        _validate_supplied_evidence_sets(run, {spec.capture_spec_id: spec}, {record.evidence_record_id: record})


@pytest.mark.parametrize("uri", ["data:application/octet-stream;base64,eA==", "javascript:example", "vbscript:example"])
def test_metadata_locators_reject_inline_content(uri):
    from raes_contracts.uri_safety import validate_safe_absolute_uri

    with pytest.raises(ValueError, match="scheme"):
        validate_safe_absolute_uri(uri, field_name="artifact locator")


def test_declared_but_unoffered_media_cannot_satisfy_capture():
    import io

    from raes_contracts.contracts.evidence_satisfaction import validate_experiment_run_evidence

    task, run, spec, record, payload = file_bundle("application/octet-stream")
    spec.capture_requirements["auth-log-evidence"].expected_media_types.append("application/vnd.tcpdump.pcap")
    backend = backend_manifest_v2_model(backend_for(spec, media={"application/vnd.tcpdump.pcap"}))
    readers = {run.evidence_artifacts[0].artifact_id: io.BytesIO(payload)}
    with pytest.raises(ValueError, match="coherent.*offer"):
        validate_experiment_run_evidence(
            task,
            run,
            capture_specs={spec.capture_spec_id: spec},
            evidence_records={record.evidence_record_id: record},
            artifact_readers=readers,
            backend_manifest=backend,
        )


def test_legacy_embedded_record_keeps_its_original_run_digest():
    from raes_contracts.canonical import canonical_json_digest
    from raes_contracts.contracts import ExperimentRunModel
    from test_issue_1630_run_records import partial_payload

    data = partial_payload()
    record = _evidence_bundle()[3].model_dump(mode="json")
    record.pop("collection_coverage", None)
    record["run_ref"]["ref_id"] = data["run_id"]
    data["execution_accounting"]["attempts"][0]["evidence_records"] = [record]
    run = ExperimentRunModel.model_validate(data)
    legacy = run.model_dump(mode="json")
    legacy["execution_accounting"]["attempts"][0]["evidence_records"][0].pop("collection_coverage", None)
    assert canonical_json_digest(run.model_dump(mode="json")) == canonical_json_digest(legacy)


@pytest.mark.parametrize("boundary", ["evidence", "associated", "control-context"])
def test_inline_payload_locators_fail_at_metadata_owner(boundary):
    uri = "data:application/octet-stream;base64,eA=="
    if boundary == "associated":
        from raes_contracts.contracts import AssociatedArtifactManifestModel
        from test_associated_artifact_manifests import _manifest_payload

        data = _manifest_payload()
        data["artifacts"]["operator-guide"]["uri"] = uri
        validate = partial(AssociatedArtifactManifestModel.model_validate, data)
    elif boundary == "control-context":
        from test_act_620_control_context_assets import _asset

        data = _asset().model_dump(mode="json")
        data["content"]["uri"] = uri
        validate = partial(type(_asset()).model_validate, data)
    else:
        bundle = file_bundle()
        bundle[1].evidence_artifacts[0].uri = uri
        bundle[3].raw_content.artifact_ref.uri = uri

        class Unreadable:
            def read(self, size):
                pytest.fail("inline payload reached byte reader")

        validate = partial(prove, bundle, {bundle[1].evidence_artifacts[0].artifact_id: Unreadable()})
    with pytest.raises(ValueError, match="scheme"):
        validate()


def test_configuration_mismatch_reaches_original_run_comparison():
    bundle = file_bundle()
    bundle[3].collection_coverage.configuration_digest = "sha256:" + "0" * 64
    with pytest.raises(ValueError, match="configuration does not match"):
        prove(bundle)


@pytest.mark.parametrize("uri, valid", [("evidence/retained-file.bin", True), ("data:text/plain,x", False)])
def test_each_supplied_record_locator_is_inert(uri, valid):
    bundle = file_bundle()
    raw_content = bundle[3].raw_content
    raw_content.content_uri = uri
    raw_content.content_checksum = raw_content.artifact_ref.checksum
    if valid:
        assert len(prove(bundle).bindings) == 1
    else:
        with pytest.raises(ValueError, match="scheme"):
            prove(bundle)


@pytest.mark.parametrize("kind", ["capture specs", "evidence records"])
def test_supplied_evidence_cannot_share_one_identity(kind):
    from raes_contracts.contracts.evidence_satisfaction import _validate_supplied_evidence_sets

    _, run, spec, record, _ = file_bundle()
    specs = {"first": spec}
    records = {"first": record}
    _validate_supplied_evidence_sets(run, specs, records)
    if kind == "capture specs":
        specs["second"] = spec.model_copy(deep=True)
    else:
        records["second"] = record.model_copy(update={"capture_requirement_ref": "other"})
    with pytest.raises(ValueError, match=f"{kind} must have distinct"):
        _validate_supplied_evidence_sets(run, specs, records)


def test_file_redaction_needs_a_verifier_before_effects():
    from dataclasses import replace

    from raes_processor.capture_admission import capture_admission_diagnostics, compile_capture_spec_demands

    spec = file_bundle()[2]
    observation = backend_for(spec).observation
    policy = {"redaction_policy": "mask", "disclosure": "redacted"}
    offer = replace(observation.capture_offers[0], **policy)
    observation = replace(observation, capture_offers=(offer,))
    (demand,) = compile_capture_spec_demands((spec,))
    demand = replace(demand, **policy)
    (diagnostic,) = capture_admission_diagnostics((demand,), observation)
    assert diagnostic.code == "capture.redaction-verifier-unavailable"
    structured = {"output_contract": "experiment-evidence-record-v1", "field_selectors": ("",)}
    media = {"media_types": ("application/json",)}
    offer = replace(offer, **structured, media_types=frozenset(media["media_types"]))
    observation = replace(
        observation,
        capture_offers=(offer,),
        supported_media_types=observation.supported_media_types | offer.media_types,
    )
    assert capture_admission_diagnostics((replace(demand, **structured, **media),), observation) == []
