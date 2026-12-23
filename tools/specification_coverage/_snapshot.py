"""Execution-snapshot validation for the specification-coverage bundle."""

from __future__ import annotations

import re
from dataclasses import dataclass, field
from pathlib import Path

from tools.policy.common import PolicyFailure, safe_repo_path, sha256_file
from tools.policy.record_shape import exact_keys, hashable, member, members
from tools.research_evidence import source_state_failures
from tools.specification_coverage._artifacts import (
    validate_artifacts,
    validate_implementation_surfaces,
)
from tools.specification_coverage._baseline import validate_current_deviations
from tools.specification_coverage._keys import (
    BACKEND_OCCURRENCE_KEYS,
    CONCEPT_RESULT_KEYS,
    EXPECTED_CLASSIFICATIONS,
    HISTORICAL_REVISION_FIELD,
    PROTOCOL_PATH,
    SNAPSHOT_KEYS,
    STAGE_RESULT_KEYS,
)
from tools.specification_coverage._primitives import bounded_list, json_pointer_get, record_ids

_TYPED_CLASSIFICATIONS = {"directly-expressible", "profile-or-manifest-constraint"}


@dataclass(frozen=True)
class _SnapshotContext:
    """Shared read-only state threaded through the per-result validators."""

    repo_root: Path
    executed: dict[str, dict[str, object]]
    valid_outcomes: set[object] = field(default_factory=set)
    valid_strengths: set[object] = field(default_factory=set)
    replay_current: bool = True


def _snapshot_join_failures(
    repo_root: Path,
    protocol: dict[str, object],
    snapshot: dict[str, object],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if snapshot.get("protocol_revision") != protocol.get("revision"):
        failures.append(
            PolicyFailure(
                "specification-coverage-snapshot-join",
                "snapshot protocol revision is stale",
                path,
            )
        )
    protocol_path = safe_repo_path(repo_root, PROTOCOL_PATH)
    if protocol_path is None or snapshot.get("protocol_sha256") != sha256_file(protocol_path):
        failures.append(
            PolicyFailure(
                "specification-coverage-snapshot-join",
                "snapshot protocol digest is stale",
                path,
            )
        )
    if snapshot.get("execution_status") != "complete":
        failures.append(
            PolicyFailure(
                "specification-coverage-snapshot-status",
                "execution snapshot must be complete",
                path,
            )
        )
    revision = snapshot.get("raes_revision" if "source_state" in snapshot else HISTORICAL_REVISION_FIELD)
    if not isinstance(revision, str) or not re.fullmatch(r"[0-9a-f]{40}", revision):
        failures.append(
            PolicyFailure(
                "specification-coverage-snapshot-shape",
                "historical revision is invalid",
                path,
            )
        )


def _result_classification_failures(
    result: dict[str, object],
    concept: dict[str, object],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    concept_id = result.get("concept_id")
    classification = result.get("classification")
    if not member(classification, EXPECTED_CLASSIFICATIONS):
        failures.append(
            PolicyFailure(
                "specification-coverage-classifications",
                "result classification is invalid",
                path,
            )
        )
    if classification != concept.get("expected_classification"):
        failures.append(
            PolicyFailure(
                "specification-coverage-classification-boundary",
                f"{concept_id!r} observed classification differs from the preregistered boundary",
                path,
            )
        )
    pointer = result.get("typed_pointer")
    if member(classification, _TYPED_CLASSIFICATIONS) and (not isinstance(pointer, str) or not pointer.startswith("/")):
        failures.append(
            PolicyFailure(
                "specification-coverage-typed-evidence",
                f"{concept_id!r} claims typed coverage without a typed pointer",
                path,
            )
        )
    if classification == "missing" and pointer is not None:
        failures.append(
            PolicyFailure(
                "specification-coverage-typed-evidence",
                "missing concept has a typed pointer",
                path,
            )
        )


def _stage_entry_failures(
    context: _SnapshotContext,
    stage: dict[str, object],
    concept: dict[str, object],
    classification: object,
    concept_id: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    stage_id = stage.get("stage_id")
    outcome = stage.get("outcome")
    _stage_outcome_failures(context, stage, concept_id, failures, path)
    _stage_classification_failures(stage_id, outcome, classification, concept, concept_id, failures, path)


def _stage_outcome_failures(
    context: _SnapshotContext,
    stage: dict[str, object],
    concept_id: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    outcome = stage.get("outcome")
    if not member(outcome, context.valid_outcomes):
        failures.append(
            PolicyFailure(
                "specification-coverage-stage-coverage",
                "stage outcome is invalid",
                path,
            )
        )
    if not member(stage.get("validation_strength"), context.valid_strengths):
        failures.append(
            PolicyFailure(
                "specification-coverage-stage-coverage",
                "validation strength is invalid",
                path,
            )
        )
    artifact_path = stage.get("artifact_path")
    if not isinstance(artifact_path, str) or artifact_path not in context.executed:
        failures.append(
            PolicyFailure(
                "specification-coverage-artifact-path",
                f"stage result for {concept_id!r} references an unknown artifact",
                path,
            )
        )
    if outcome == "passed" and context.replay_current:
        _passed_stage_evidence_failures(context, stage, concept_id, failures, path)


def _passed_stage_evidence_failures(
    context: _SnapshotContext,
    stage: dict[str, object],
    concept_id: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    stage_id = stage.get("stage_id")
    artifact_path = stage.get("artifact_path")
    executed = context.executed.get(artifact_path, {}) if hashable(artifact_path) else {}
    payload = executed.get(stage_id) if hashable(stage_id) else None
    exists, _ = json_pointer_get(payload, stage.get("pointer"))
    if payload is None or not exists:
        failures.append(
            PolicyFailure(
                "specification-coverage-typed-evidence",
                f"{concept_id!r} stage {stage_id!r} does not resolve its declared pointer",
                artifact_path if isinstance(artifact_path, str) else path,
            )
        )


def _stage_classification_failures(
    stage_id: object,
    outcome: object,
    classification: object,
    concept: dict[str, object],
    concept_id: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if member(classification, _TYPED_CLASSIFICATIONS) and outcome != "passed":
        failures.append(
            PolicyFailure(
                "specification-coverage-stage-coverage",
                f"typed concept {concept_id!r} has non-passing stage {stage_id!r}",
                path,
            )
        )
    if classification == "missing" and not member(outcome, {"unsupported", "not_run"}):
        failures.append(
            PolicyFailure(
                "specification-coverage-stage-coverage",
                "missing concept outcome is dishonest",
                path,
            )
        )
    if concept.get("load_bearing") is True and outcome != "passed":
        failures.append(
            PolicyFailure(
                "specification-coverage-load-bearing-stages",
                f"load-bearing concept {concept_id!r} has non-passing stage {stage_id!r}",
                path,
            )
        )


def _stage_results_failures(
    context: _SnapshotContext,
    result: dict[str, object],
    concept: dict[str, object],
    result_index: int,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    concept_id = result.get("concept_id")
    classification = result.get("classification")
    stages = bounded_list(
        result.get("stage_results"),
        failures,
        rule_id="specification-coverage-stage-coverage",
        label=f"concept_results[{result_index}].stage_results",
        path=path,
    )
    stage_ids: list[object] = []
    for stage_index, stage in enumerate(stages):
        if not exact_keys(
            stage,
            STAGE_RESULT_KEYS,
            failures,
            rule_id="specification-coverage-stage-coverage",
            label=f"concept_results[{result_index}].stage_results[{stage_index}]",
            path=path,
        ):
            continue
        stage_ids.append(stage.get("stage_id"))
        _stage_entry_failures(context, stage, concept, classification, concept_id, failures, path)
    expected_stages = concept.get("artifact_stage_ids")
    if (
        not isinstance(expected_stages, list)
        or not all(hashable(item) for item in (*stage_ids, *expected_stages))
        or len(stage_ids) != len(set(stage_ids))
        or set(stage_ids) != set(expected_stages)
    ):
        failures.append(
            PolicyFailure(
                "specification-coverage-stage-coverage",
                f"{concept_id!r} does not have rectangular preregistered stage coverage",
                path,
            )
        )


def _occurrence_failures(
    context: _SnapshotContext,
    result: dict[str, object],
    result_index: int,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    concept_id = result.get("concept_id")
    classification = result.get("classification")
    occurrences = bounded_list(
        result.get("backend_vocabulary_occurrences"),
        failures,
        rule_id="specification-coverage-backend-leakage",
        label=f"concept_results[{result_index}].backend_vocabulary_occurrences",
        path=path,
    )
    for occurrence_index, occurrence in enumerate(occurrences):
        if exact_keys(
            occurrence,
            BACKEND_OCCURRENCE_KEYS,
            failures,
            rule_id="specification-coverage-backend-leakage",
            label=f"backend occurrence {occurrence_index}",
            path=path,
        ):
            _occurrence_entry_failures(context, occurrence, classification, concept_id, failures, path)


def _occurrence_entry_failures(
    context: _SnapshotContext,
    occurrence: dict[str, object],
    classification: object,
    concept_id: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if occurrence.get("allowed") is not True or classification == "directly-expressible":
        failures.append(
            PolicyFailure(
                "specification-coverage-backend-leakage",
                f"{concept_id!r} contains unallowed backend vocabulary",
                path,
            )
        )
    occurrence_path = occurrence.get("artifact_path")
    if isinstance(occurrence_path, str) and not occurrence_path.startswith("source:"):
        resolved = safe_repo_path(context.repo_root, occurrence_path)
        if resolved is None:
            failures.append(
                PolicyFailure(
                    "specification-coverage-artifact-path",
                    "backend occurrence path is unsafe",
                    path,
                )
            )


def _validate_current_source_state(
    repo_root: Path,
    snapshot: dict[str, object],
    failures: list[PolicyFailure],
    path: str,
    *,
    replay_current: bool,
) -> None:
    if not replay_current:
        return
    failures.extend(validate_current_deviations(repo_root, snapshot, path))
    failures.extend(source_state_failures(repo_root, snapshot.get("source_state"), path, current=False))
    state = snapshot.get("source_state")
    if not isinstance(state, dict) or state.get("base_revision") != snapshot.get("raes_revision"):
        failures.append(
            PolicyFailure(
                "research-evidence-source-state",
                "base revision must join source identity",
                path,
            )
        )


def validate_snapshot(
    repo_root: Path,
    protocol: dict[str, object],
    snapshot: dict[str, object],
    catalogs: dict[str, object],
    failures: list[PolicyFailure],
    path: str,
    *,
    replay_current: bool = True,
) -> None:
    current_shape = replay_current or "source_state" in snapshot
    if not exact_keys(
        snapshot,
        (SNAPSHOT_KEYS - {HISTORICAL_REVISION_FIELD}) | {"raes_revision", "source_state", "baseline"}
        if current_shape
        else SNAPSHOT_KEYS,
        failures,
        rule_id="specification-coverage-snapshot-shape",
        label="snapshot",
        path=path,
    ):
        return
    _snapshot_join_failures(repo_root, protocol, snapshot, failures, path)
    _validate_current_source_state(repo_root, snapshot, failures, path, replay_current=replay_current)
    validate_implementation_surfaces(repo_root, snapshot, failures, path)

    artifacts_by_id, executed = validate_artifacts(repo_root, snapshot, failures, path, replay_current=replay_current)
    carrier_artifacts = [
        item.get("artifact_id")
        for item in members(protocol.get("carriers", []))
        if isinstance(item, dict) and item.get("artifact_id") is not None
    ]
    if not all(member(artifact_id, artifacts_by_id) for artifact_id in carrier_artifacts):
        failures.append(
            PolicyFailure(
                "specification-coverage-carriers",
                "carrier artifact is absent from snapshot",
                path,
            )
        )

    rules = protocol.get("execution_rules") if isinstance(protocol.get("execution_rules"), dict) else {}
    context = _SnapshotContext(
        repo_root=repo_root,
        executed=executed,
        valid_outcomes={item for item in members(rules.get("stage_outcomes", [])) if hashable(item)},
        valid_strengths={item for item in members(rules.get("validation_strength_values", [])) if hashable(item)},
        replay_current=replay_current,
    )
    _concept_results_failures(context, snapshot, catalogs, failures, path)


def _concept_results_failures(
    context: _SnapshotContext,
    snapshot: dict[str, object],
    catalogs: dict[str, object],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    results = bounded_list(
        snapshot.get("concept_results"),
        failures,
        rule_id="specification-coverage-concept-results",
        label="concept_results",
        path=path,
    )
    result_ids = record_ids(
        results,
        "concept_id",
        failures,
        rule_id="specification-coverage-concept-results",
        label="concept_results",
        path=path,
    )
    if result_ids != catalogs.get("concept_ids", set()):
        failures.append(
            PolicyFailure(
                "specification-coverage-concept-results",
                "concept results must join every protocol concept exactly once",
                path,
            )
        )
    concepts = catalogs.get("concepts", {})
    for index, result in enumerate(results):
        if not exact_keys(
            result,
            CONCEPT_RESULT_KEYS,
            failures,
            rule_id="specification-coverage-concept-results",
            label=f"concept_results[{index}]",
            path=path,
        ):
            continue
        concept_id = result.get("concept_id")
        concept = concepts.get(concept_id) if isinstance(concepts, dict) and hashable(concept_id) else None
        if not isinstance(concept, dict):
            continue
        _result_classification_failures(result, concept, failures, path)
        _stage_results_failures(context, result, concept, index, failures, path)
        _occurrence_failures(context, result, index, failures, path)
