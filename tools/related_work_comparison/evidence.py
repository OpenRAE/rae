"""Checks of the related-work sources, evidence references and observations."""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from pathlib import Path

from tools.policy.common import PolicyFailure
from tools.policy.record_shape import bounded_text, exact_keys, valid_id
from tools.related_work_comparison.protocol import (
    EVIDENCE_REF_KEYS,
    GIT_REVISION_RE,
    HISTORICAL_SYSTEM_ID,
    MEASURE_BY_SCORE,
    OBSERVATION_KEYS,
    SHA256_RE,
    SNAPSHOT_PATH,
    SOURCE_KEYS,
    TASK_OBSERVATION_KEYS,
    TEXT_LIMIT,
    bounded_text_list,
    resolve_repository_artifact,
    safe_external_artifact_path,
    validate_locator,
)


def validate_sources(
    repo_root: Path,
    sources: Sequence[object],
    system_ids: set[str],
    failures: list[PolicyFailure],
    *,
    validate_paths: bool,
) -> dict[str, Mapping[str, object]]:
    source_by_id: dict[str, Mapping[str, object]] = {}
    allowed_kinds = {
        "repository-internal",
        "git",
        "standard",
        "publication",
        "official-doc",
    }
    allowed_evidence_classes = {
        "executable",
        "normative",
        "documentation",
        "publication",
        "source-code",
    }
    for index, raw_source in enumerate(sources):
        label = f"sources[{index}]"
        if not exact_keys(
            raw_source,
            SOURCE_KEYS,
            failures,
            rule_id="related-work-source-shape",
            label=label,
            path=SNAPSHOT_PATH,
        ):
            continue
        source = raw_source
        source_id = source["source_id"]
        if not valid_id(source_id):
            failures.append(
                PolicyFailure(
                    "related-work-source-id",
                    f"invalid source id {source_id!r}",
                    SNAPSHOT_PATH,
                )
            )
            continue
        if source_id in source_by_id:
            failures.append(
                PolicyFailure(
                    "related-work-source-id",
                    f"duplicate source id {source_id!r}",
                    SNAPSHOT_PATH,
                )
            )
            continue
        source_by_id[source_id] = source
        if source["system_id"] not in system_ids:
            failures.append(
                PolicyFailure(
                    "related-work-source-system",
                    f"{source_id}: unknown system {source['system_id']!r}",
                    SNAPSHOT_PATH,
                )
            )
        if source["kind"] not in allowed_kinds:
            failures.append(
                PolicyFailure(
                    "related-work-source-kind",
                    f"{source_id}: invalid source kind",
                    SNAPSHOT_PATH,
                )
            )
        if source["evidence_class"] not in allowed_evidence_classes:
            failures.append(
                PolicyFailure(
                    "related-work-source-kind",
                    f"{source_id}: invalid evidence class",
                    SNAPSHOT_PATH,
                )
            )
        if source["primary"] is not True:
            failures.append(
                PolicyFailure(
                    "related-work-source-primary",
                    f"{source_id}: comparison evidence must be primary",
                    SNAPSHOT_PATH,
                )
            )
        validate_locator(source["locator"], failures, source_id)
        revision = source["revision"]
        if source["kind"] in {"git", "repository-internal"} and (
            not isinstance(revision, str) or not GIT_REVISION_RE.fullmatch(revision)
        ):
            failures.append(
                PolicyFailure(
                    "related-work-source-pin",
                    f"{source_id}: Git evidence requires a full 40-hex commit",
                    SNAPSHOT_PATH,
                )
            )
        if source["kind"] in {"standard", "publication"} and (
            not isinstance(revision, str)
            or not revision.strip()
            or revision.casefold() in {"current", "head", "latest", "main", "master"}
        ):
            failures.append(
                PolicyFailure(
                    "related-work-source-pin",
                    f"{source_id}: standard/publication evidence requires an exact immutable revision",
                    SNAPSHOT_PATH,
                )
            )
        digest = source["content_sha256"]
        if digest is not None and (not isinstance(digest, str) or not SHA256_RE.fullmatch(digest)):
            failures.append(
                PolicyFailure(
                    "related-work-source-pin",
                    f"{source_id}: invalid SHA-256 digest",
                    SNAPSHOT_PATH,
                )
            )
        if source["kind"] == "official-doc" and (not isinstance(source["retrieved_at"], str) or digest is None):
            failures.append(
                PolicyFailure(
                    "related-work-source-pin",
                    f"{source_id}: mutable official documentation requires retrieval date and digest",
                    SNAPSHOT_PATH,
                )
            )
        artifact_path = source["artifact_path"]
        if source["kind"] in {"git", "repository-internal"}:
            if not safe_external_artifact_path(artifact_path):
                failures.append(
                    PolicyFailure(
                        "related-work-source-path",
                        f"{source_id}: Git artifact path is missing or unsafe",
                        SNAPSHOT_PATH,
                    )
                )
            elif source["kind"] == "repository-internal" and validate_paths:
                resolved = resolve_repository_artifact(repo_root, artifact_path)
                if resolved is None or not resolved.exists():
                    failures.append(
                        PolicyFailure(
                            "related-work-source-path",
                            f"{source_id}: internal artifact path does not exist",
                            str(artifact_path),
                        )
                    )
        elif artifact_path is not None:
            failures.append(
                PolicyFailure(
                    "related-work-source-path",
                    f"{source_id}: non-Git source must not claim a repository artifact path",
                    SNAPSHOT_PATH,
                )
            )
    return source_by_id


def _validate_evidence_refs(
    refs: object,
    *,
    system_id: object,
    source_by_id: Mapping[str, Mapping[str, object]],
    failures: list[PolicyFailure],
    rule_id: str,
    label: str,
) -> None:
    if not isinstance(refs, list) or not refs:
        failures.append(
            PolicyFailure(
                rule_id,
                f"{label}: at least one primary-source reference is required",
                SNAPSHOT_PATH,
            )
        )
        return
    for index, raw_ref in enumerate(refs):
        if not exact_keys(
            raw_ref,
            EVIDENCE_REF_KEYS,
            failures,
            rule_id=rule_id,
            label=f"{label}.evidence_refs[{index}]",
            path=SNAPSHOT_PATH,
        ):
            continue
        source = source_by_id.get(raw_ref["source_id"])
        if source is None or source.get("primary") is not True:
            failures.append(
                PolicyFailure(
                    rule_id,
                    f"{label}: unknown or non-primary source {raw_ref['source_id']!r}",
                    SNAPSHOT_PATH,
                )
            )
        elif source.get("system_id") != system_id:
            failures.append(
                PolicyFailure(
                    rule_id,
                    f"{label}: source {raw_ref['source_id']!r} belongs to another system",
                    SNAPSHOT_PATH,
                )
            )
        locator = raw_ref["locator"]
        if not isinstance(locator, str) or not locator.strip() or len(locator) > 500:
            failures.append(
                PolicyFailure(
                    rule_id,
                    f"{label}: evidence locator must be bounded and exact",
                    SNAPSHOT_PATH,
                )
            )


def validate_observations(
    observations: Sequence[object],
    system_ids: set[str],
    axis_ids: set[str],
    source_by_id: Mapping[str, Mapping[str, object]],
    failures: list[PolicyFailure],
) -> dict[tuple[str, str], int | None]:
    scores: dict[tuple[str, str], int | None] = {}
    executable_classes = {"executable"}
    for index, raw_observation in enumerate(observations):
        label = f"observations[{index}]"
        if not exact_keys(
            raw_observation,
            OBSERVATION_KEYS,
            failures,
            rule_id="related-work-observation-shape",
            label=label,
            path=SNAPSHOT_PATH,
        ):
            continue
        observation = raw_observation
        system_id = observation["system_id"]
        axis_id = observation["axis_id"]
        key = (system_id, axis_id)
        if system_id not in system_ids or axis_id not in axis_ids:
            failures.append(
                PolicyFailure(
                    "related-work-observation-reference",
                    f"{label}: unknown system or axis",
                    SNAPSHOT_PATH,
                )
            )
            continue
        if key in scores:
            failures.append(
                PolicyFailure(
                    "related-work-observations-rectangular",
                    f"duplicate observation {key}",
                    SNAPSHOT_PATH,
                )
            )
            continue
        applicability = observation["applicability"]
        score = observation["score"]
        measure = observation["measure"]
        if applicability == "out-of-scope":
            if score is not None or measure != "not-applicable":
                failures.append(
                    PolicyFailure(
                        "related-work-observation-score",
                        f"{label}: out-of-scope cells require null score and not-applicable measure",
                        SNAPSHOT_PATH,
                    )
                )
        elif applicability == "applicable":
            if not isinstance(score, int) or score not in MEASURE_BY_SCORE or measure != MEASURE_BY_SCORE.get(score):
                failures.append(
                    PolicyFailure(
                        "related-work-observation-score",
                        f"{label}: applicable cells require a 0..3 score and matching measure",
                        SNAPSHOT_PATH,
                    )
                )
        else:
            failures.append(
                PolicyFailure(
                    "related-work-observation-score",
                    f"{label}: invalid applicability",
                    SNAPSHOT_PATH,
                )
            )
        scores[key] = score if isinstance(score, int) else None
        if not bounded_text(observation["rationale"], maximum=TEXT_LIMIT):
            failures.append(
                PolicyFailure(
                    "related-work-observation-rationale",
                    f"{label}: a bounded reproducible scoring rationale is required",
                    SNAPSHOT_PATH,
                )
            )
        if not bounded_text_list(observation["limitations"]):
            failures.append(
                PolicyFailure(
                    "related-work-observation-limitations",
                    f"{label}: at least one bounded limitation is required",
                    SNAPSHOT_PATH,
                )
            )
        _validate_evidence_refs(
            observation["evidence_refs"],
            system_id=system_id,
            source_by_id=source_by_id,
            failures=failures,
            rule_id="related-work-observation-evidence",
            label=label,
        )
        if system_id == HISTORICAL_SYSTEM_ID and axis_id in {
            "concrete-syntax-soundness",
            "implementation-maturity",
        }:
            evidence_classes = {
                source_by_id[ref["source_id"]]["evidence_class"]
                for ref in observation["evidence_refs"]
                if isinstance(ref, dict) and ref.get("source_id") in source_by_id
            }
            if not evidence_classes & executable_classes:
                failures.append(
                    PolicyFailure(
                        "related-work-raes-executable-evidence",
                        f"{label}: RAES delivery claims require executable evidence",
                        SNAPSHOT_PATH,
                    )
                )
    expected = {(system_id, axis_id) for system_id in system_ids for axis_id in axis_ids}
    if set(scores) != expected:
        missing = sorted(expected - set(scores))
        unexpected = sorted(set(scores) - expected)
        failures.append(
            PolicyFailure(
                "related-work-observations-rectangular",
                f"observations must cover every system × axis cell; missing={missing[:10]}, unexpected={unexpected[:10]}",
                SNAPSHOT_PATH,
            )
        )
    return scores


def validate_task_observations(
    task_observations: Sequence[object],
    system_ids: set[str],
    case_ids: set[str],
    source_by_id: Mapping[str, Mapping[str, object]],
    failures: list[PolicyFailure],
) -> None:
    seen: set[tuple[str, str]] = set()
    for index, raw_observation in enumerate(task_observations):
        label = f"task_observations[{index}]"
        if not exact_keys(
            raw_observation,
            TASK_OBSERVATION_KEYS,
            failures,
            rule_id="related-work-task-observation-shape",
            label=label,
            path=SNAPSHOT_PATH,
        ):
            continue
        observation = raw_observation
        system_id = observation["system_id"]
        case_id = observation["case_id"]
        key = (system_id, case_id)
        if system_id not in system_ids or case_id not in case_ids or key in seen:
            failures.append(
                PolicyFailure(
                    "related-work-task-observations-rectangular",
                    f"{label}: unknown or duplicate system/case pair {key}",
                    SNAPSHOT_PATH,
                )
            )
            continue
        seen.add(key)
        if observation["applicability"] not in {"applicable", "out-of-scope"}:
            failures.append(
                PolicyFailure(
                    "related-work-task-observation-outcome",
                    f"{label}: invalid applicability",
                    SNAPSHOT_PATH,
                )
            )
        if observation["outcome"] not in {
            "supported",
            "partial",
            "unsupported",
            "not-applicable",
            "not-evaluated",
        }:
            failures.append(
                PolicyFailure(
                    "related-work-task-observation-outcome",
                    f"{label}: invalid outcome",
                    SNAPSHOT_PATH,
                )
            )
        if observation["method"] not in {"repository-execution", "source-walkthrough"}:
            failures.append(
                PolicyFailure(
                    "related-work-task-observation-outcome",
                    f"{label}: invalid method",
                    SNAPSHOT_PATH,
                )
            )
        if not bounded_text(observation["rationale"], maximum=TEXT_LIMIT):
            failures.append(
                PolicyFailure(
                    "related-work-task-observation-rationale",
                    f"{label}: a bounded reproducible case rationale is required",
                    SNAPSHOT_PATH,
                )
            )
        if not bounded_text_list(observation["limitations"]):
            failures.append(
                PolicyFailure(
                    "related-work-task-observation-limitations",
                    f"{label}: at least one bounded limitation is required",
                    SNAPSHOT_PATH,
                )
            )
        _validate_evidence_refs(
            observation["evidence_refs"],
            system_id=system_id,
            source_by_id=source_by_id,
            failures=failures,
            rule_id="related-work-task-observation-evidence",
            label=label,
        )
    expected = {(system_id, case_id) for system_id in system_ids for case_id in case_ids}
    if seen != expected:
        failures.append(
            PolicyFailure(
                "related-work-task-observations-rectangular",
                f"task observations must cover every system × case pair; missing={sorted(expected - seen)[:10]}",
                SNAPSHOT_PATH,
            )
        )
