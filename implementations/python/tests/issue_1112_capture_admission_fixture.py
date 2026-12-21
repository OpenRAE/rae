"""Pure builders shared by tests and installed consumer qualification."""

from __future__ import annotations

import hashlib
import json

from paths import REPO_ROOT
from raes_contracts.contracts import (
    ExperimentCaptureSpecModel,
    ExperimentEvidenceRecordModel,
    ExperimentRunModel,
    ExperimentTaskModel,
)

FIXTURES = REPO_ROOT / "contracts" / "fixtures" / "experiment-core"


EVENT_STREAM_FIXTURE = (
    REPO_ROOT
    / "contracts"
    / "fixtures"
    / "control-plane"
    / "participant-behavior-history-event-stream-v1"
    / "valid"
    / "terminal-observation.json"
)


def _fixture(contract: str) -> dict[str, object]:
    path = FIXTURES / contract / "valid" / "reference.json"
    return json.loads(path.read_text(encoding="utf-8"))


def _evidence_bundle(
    payload: bytes | None = None,
    *,
    output_contract: str = "participant-behavior-history-event-stream-v1",
    field_selectors: list[str] | None = None,
    media_type: str = "application/json",
):
    if payload is None:
        payload = EVENT_STREAM_FIXTURE.read_bytes()
    checksum = hashlib.sha256(payload).hexdigest()
    task_payload = _fixture("experiment-task-v1")
    run_payload = _fixture("experiment-run-v1")
    capture_payload = _fixture("experiment-capture-spec-v1")
    record_payload = _fixture("experiment-evidence-record-v1")

    capture_payload["capture_requirements"] = {
        "auth-log-evidence": {
            **next(iter(capture_payload["capture_requirements"].values())),
            "requirement_id": "auth-log-evidence",
            "output_contract": output_contract,
            "field_selectors": field_selectors or ["/0/action_contract_address"],
            "expected_media_types": [media_type],
        }
    }
    record_payload["capture_requirement_ref"] = "auth-log-evidence"
    record_payload["output_contract"] = output_contract
    record_payload["raw_content"] = {
        "content_uri": "runs/run-techvault-001/evaluation-history.json",
        "content_checksum": {"algorithm": "sha256", "value": checksum},
    }
    run_payload["evidence_artifacts"][0].update(
        artifact_id="auth-log-evidence",
        uri="runs/run-techvault-001/evaluation-history.json",
        media_type=media_type,
        size_bytes=len(payload),
        checksum={"algorithm": "sha256", "value": checksum},
        satisfies_refs=[],
    )
    run_payload["result_summaries"]["foothold-achieved-result"]["evidence_refs"][0]["ref_id"] = "auth-log-evidence"
    return (
        ExperimentTaskModel.model_validate(task_payload),
        ExperimentRunModel.model_validate(run_payload),
        ExperimentCaptureSpecModel.model_validate(capture_payload),
        ExperimentEvidenceRecordModel.model_validate(record_payload),
        payload,
    )
