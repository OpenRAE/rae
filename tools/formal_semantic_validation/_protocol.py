"""Protocol validation for the formal-semantic evidence bundle."""

from __future__ import annotations

from pathlib import Path

from tools.formal_semantic_validation._replay import validate_test_ref
from tools.formal_semantic_validation._shape import closed_object, lookup, stable_ids, string_list
from tools.formal_semantic_validation._types import (
    ANALYSIS_RULE_KEYS,
    CLAIM_CLASS_KEYS,
    EVIDENCE_STATUSES,
    PARTICIPANT_KEYS,
    PROTOCOL_KEYS,
    REQUIRED_CLAIM_CLASS_IDS,
    REQUIRED_PARTICIPANT_OBLIGATION_IDS,
    JsonObject,
)
from tools.policy.common import PolicyFailure
from tools.policy.record_shape import hashable, member, members


def validate_protocol(repo_root: Path, protocol: JsonObject, failures: list[PolicyFailure], path: str) -> None:
    if not closed_object(
        protocol,
        PROTOCOL_KEYS,
        rule_id="formal-validation-protocol-shape",
        label="protocol",
        failures=failures,
        path=path,
    ):
        return
    _protocol_scope_failures(protocol, failures, path)
    _claim_class_failures(protocol, failures, path)
    _participant_obligation_failures(repo_root, protocol, failures, path)


def _protocol_scope_failures(protocol: JsonObject, failures: list[PolicyFailure], path: str) -> None:
    expected_issue = lookup({"1.0.0": 168, "2.0.0": 828}, protocol.get("revision"))
    if (
        expected_issue is None
        or protocol.get("issue_number") != expected_issue
        or protocol.get("requirement_uid") != "ASR-530"
    ):
        failures.append(
            PolicyFailure(
                "formal-validation-protocol-scope",
                "protocol must bind a supported revision to its issue and ASR-530",
                path,
            )
        )
    status_values = list(members(protocol.get("evidence_status_values", [])))
    if not all(hashable(item) for item in status_values) or set(status_values) != EVIDENCE_STATUSES:
        failures.append(
            PolicyFailure(
                "formal-validation-evidence-status",
                "protocol must use the ADR-021 evidence statuses",
                path,
            )
        )
    closed_object(
        protocol.get("analysis_rules"),
        ANALYSIS_RULE_KEYS,
        rule_id="formal-validation-analysis-rules",
        label="analysis_rules",
        failures=failures,
        path=path,
    )


def _claim_class_failures(protocol: JsonObject, failures: list[PolicyFailure], path: str) -> None:
    claim_ids, unique_claim_ids = stable_ids(protocol.get("claim_classes"), "claim_class_id")
    if claim_ids != REQUIRED_CLAIM_CLASS_IDS or not unique_claim_ids:
        failures.append(
            PolicyFailure(
                "formal-validation-claim-coverage",
                "protocol must contain each required claim class exactly once",
                path,
            )
        )
    for item in members(protocol.get("claim_classes", [])):
        if not closed_object(
            item,
            CLAIM_CLASS_KEYS,
            rule_id="formal-validation-claim-shape",
            label="claim class",
            failures=failures,
            path=path,
        ):
            continue
        if not member(item.get("expected_evidence_status"), EVIDENCE_STATUSES):
            failures.append(
                PolicyFailure(
                    "formal-validation-evidence-status",
                    f"invalid expected status for {item.get('claim_class_id')!r}",
                    path,
                )
            )
        for key in ("allowed_evidence", "disallowed_evidence"):
            if not string_list(item.get(key)):
                failures.append(
                    PolicyFailure(
                        "formal-validation-claim-evidence",
                        f"{item.get('claim_class_id')!r} needs non-empty {key}",
                        path,
                    )
                )


def _participant_obligation_failures(
    repo_root: Path,
    protocol: JsonObject,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    obligation_ids, unique_obligation_ids = stable_ids(protocol.get("participant_obligations"), "obligation_id")
    if obligation_ids != REQUIRED_PARTICIPANT_OBLIGATION_IDS or not unique_obligation_ids:
        failures.append(
            PolicyFailure(
                "formal-validation-participant-coverage",
                "protocol must contain every participant-semantics obligation exactly once",
                path,
            )
        )
    for item in members(protocol.get("participant_obligations", [])):
        if not closed_object(
            item,
            PARTICIPANT_KEYS,
            rule_id="formal-validation-participant-shape",
            label="participant obligation",
            failures=failures,
            path=path,
        ):
            continue
        positive = item.get("positive_test_ref")
        negative = item.get("negative_test_ref")
        if (
            positive == negative
            or not validate_test_ref(repo_root, positive)
            or not validate_test_ref(repo_root, negative)
        ):
            failures.append(
                PolicyFailure(
                    "formal-validation-participant-fixtures",
                    f"{item.get('obligation_id')!r} needs distinct existing positive and negative test refs",
                    path,
                )
            )
