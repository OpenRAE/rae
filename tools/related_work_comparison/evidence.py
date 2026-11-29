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
    for index, raw_source in enumerate(sources):
        source_id = _admitted_source_id(index, raw_source, source_by_id, failures)
        if source_id is None:
            continue
        source_by_id[source_id] = raw_source
        failures.extend(_source_failures(repo_root, raw_source, source_id, system_ids, validate_paths=validate_paths))
    return source_by_id


_SOURCE_KINDS = {"repository-internal", "git", "standard", "publication", "official-doc"}
_SOURCE_EVIDENCE_CLASSES = {"executable", "normative", "documentation", "publication", "source-code"}
_GIT_SOURCE_KINDS = {"git", "repository-internal"}
_MUTABLE_REVISIONS = {"current", "head", "latest", "main", "master"}


def _admitted_source_id(
    index: int, raw_source: object, source_by_id: Mapping[str, object], failures: list[PolicyFailure]
) -> str | None:
    """Return the source id of a well-shaped, unique source; report and skip any other source."""
    if not exact_keys(
        raw_source,
        SOURCE_KEYS,
        failures,
        rule_id="related-work-source-shape",
        label=f"sources[{index}]",
        path=SNAPSHOT_PATH,
    ) or not isinstance(raw_source, dict):
        # exact_keys admits only an object; the isinstance test only narrows its type.
        return None
    source_id = raw_source["source_id"]
    message = None
    if not valid_id(source_id):
        message = f"invalid source id {source_id!r}"
    elif source_id in source_by_id:
        message = f"duplicate source id {source_id!r}"
    if message is not None:
        failures.append(PolicyFailure("related-work-source-id", message, SNAPSHOT_PATH))
    return source_id if message is None else None


def _source_failures(
    repo_root: Path,
    source: Mapping[str, object],
    source_id: str,
    system_ids: set[str],
    *,
    validate_paths: bool,
) -> list[PolicyFailure]:
    classification = (
        (
            "related-work-source-system",
            source["system_id"] not in system_ids,
            f"unknown system {source['system_id']!r}",
        ),
        ("related-work-source-kind", source["kind"] not in _SOURCE_KINDS, "invalid source kind"),
        (
            "related-work-source-kind",
            source["evidence_class"] not in _SOURCE_EVIDENCE_CLASSES,
            "invalid evidence class",
        ),
        ("related-work-source-primary", source["primary"] is not True, "comparison evidence must be primary"),
    )
    failures = [
        PolicyFailure(rule_id, f"{source_id}: {message}", SNAPSHOT_PATH)
        for rule_id, failed, message in classification
        if failed
    ]
    validate_locator(source["locator"], failures, source_id)
    failures.extend(
        PolicyFailure("related-work-source-pin", f"{source_id}: {message}", SNAPSHOT_PATH)
        for message in _source_pin_problems(source)
    )
    path_failure = _source_path_failure(repo_root, source, source_id, validate_paths=validate_paths)
    if path_failure is not None:
        failures.append(path_failure)
    return failures


def _source_pin_problems(source: Mapping[str, object]) -> list[str]:
    return _revision_pin_problems(source) + _digest_pin_problems(source)


def _revision_pin_problems(source: Mapping[str, object]) -> list[str]:
    revision = source["revision"]
    pins = (
        (
            source["kind"] in _GIT_SOURCE_KINDS
            and (not isinstance(revision, str) or not GIT_REVISION_RE.fullmatch(revision)),
            "Git evidence requires a full 40-hex commit",
        ),
        (
            source["kind"] in {"standard", "publication"}
            and (not isinstance(revision, str) or not revision.strip() or revision.casefold() in _MUTABLE_REVISIONS),
            "standard/publication evidence requires an exact immutable revision",
        ),
    )
    return [message for failed, message in pins if failed]


def _digest_pin_problems(source: Mapping[str, object]) -> list[str]:
    digest = source["content_sha256"]
    pins = (
        (
            digest is not None and (not isinstance(digest, str) or not SHA256_RE.fullmatch(digest)),
            "invalid SHA-256 digest",
        ),
        (
            source["kind"] == "official-doc" and (not isinstance(source["retrieved_at"], str) or digest is None),
            "mutable official documentation requires retrieval date and digest",
        ),
    )
    return [message for failed, message in pins if failed]


def _source_path_failure(
    repo_root: Path, source: Mapping[str, object], source_id: str, *, validate_paths: bool
) -> PolicyFailure | None:
    artifact_path = source["artifact_path"]
    refusal = None
    if source["kind"] in _GIT_SOURCE_KINDS and not safe_external_artifact_path(artifact_path):
        refusal = (f"{source_id}: Git artifact path is missing or unsafe", SNAPSHOT_PATH)
    elif source["kind"] == "repository-internal" and validate_paths:
        resolved = resolve_repository_artifact(repo_root, artifact_path)
        if resolved is None or not resolved.exists():
            refusal = (f"{source_id}: internal artifact path does not exist", str(artifact_path))
    elif source["kind"] not in _GIT_SOURCE_KINDS and artifact_path is not None:
        refusal = (f"{source_id}: non-Git source must not claim a repository artifact path", SNAPSHOT_PATH)
    return None if refusal is None else PolicyFailure("related-work-source-path", *refusal)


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
        key = (observation["system_id"], observation["axis_id"])
        if key[0] not in system_ids or key[1] not in axis_ids:
            failures.append(
                PolicyFailure("related-work-observation-reference", f"{label}: unknown system or axis", SNAPSHOT_PATH)
            )
            continue
        if key in scores:
            failures.append(
                PolicyFailure("related-work-observations-rectangular", f"duplicate observation {key}", SNAPSHOT_PATH)
            )
            continue
        score_problem = _observation_score_problem(observation)
        if score_problem is not None:
            failures.append(PolicyFailure("related-work-observation-score", f"{label}: {score_problem}", SNAPSHOT_PATH))
        score = observation["score"]
        scores[key] = score if isinstance(score, int) else None
        failures.extend(_observation_evidence_failures(label, observation, source_by_id))
    expected = {(system_id, axis_id) for system_id in system_ids for axis_id in axis_ids}
    if set(scores) != expected:
        missing = sorted(expected - set(scores))
        unexpected = sorted(set(scores) - expected)
        failures.append(
            PolicyFailure(
                "related-work-observations-rectangular",
                f"observations must cover every system × axis cell; missing={missing[:10]}, "
                f"unexpected={unexpected[:10]}",
                SNAPSHOT_PATH,
            )
        )
    return scores


def _observation_score_problem(observation: Mapping[str, object]) -> str | None:
    applicability = observation["applicability"]
    score = observation["score"]
    measure = observation["measure"]
    problem = None
    if applicability == "out-of-scope":
        if score is not None or measure != "not-applicable":
            problem = "out-of-scope cells require null score and not-applicable measure"
    elif applicability == "applicable":
        if not isinstance(score, int) or score not in MEASURE_BY_SCORE or measure != MEASURE_BY_SCORE.get(score):
            problem = "applicable cells require a 0..3 score and matching measure"
    else:
        problem = "invalid applicability"
    return problem


def _observation_evidence_failures(
    label: str, observation: Mapping[str, object], source_by_id: Mapping[str, Mapping[str, object]]
) -> list[PolicyFailure]:
    failures = _record_text_failures(label, observation, "related-work-observation", "scoring")
    _validate_evidence_refs(
        observation["evidence_refs"],
        system_id=observation["system_id"],
        source_by_id=source_by_id,
        failures=failures,
        rule_id="related-work-observation-evidence",
        label=label,
    )
    if observation["system_id"] == HISTORICAL_SYSTEM_ID and observation["axis_id"] in {
        "concrete-syntax-soundness",
        "implementation-maturity",
    }:
        evidence_classes = {
            source_by_id[ref["source_id"]]["evidence_class"]
            for ref in observation["evidence_refs"]
            if isinstance(ref, dict) and ref.get("source_id") in source_by_id
        }
        if "executable" not in evidence_classes:
            failures.append(
                PolicyFailure(
                    "related-work-raes-executable-evidence",
                    f"{label}: RAES delivery claims require executable evidence",
                    SNAPSHOT_PATH,
                )
            )
    return failures


def _record_text_failures(
    label: str, record: Mapping[str, object], rule_prefix: str, rationale_kind: str
) -> list[PolicyFailure]:
    """Require a bounded rationale and at least one bounded limitation on an observation record."""
    failures: list[PolicyFailure] = []
    if not bounded_text(record["rationale"], maximum=TEXT_LIMIT):
        failures.append(
            PolicyFailure(
                f"{rule_prefix}-rationale",
                f"{label}: a bounded reproducible {rationale_kind} rationale is required",
                SNAPSHOT_PATH,
            )
        )
    if not bounded_text_list(record["limitations"]):
        failures.append(
            PolicyFailure(
                f"{rule_prefix}-limitations",
                f"{label}: at least one bounded limitation is required",
                SNAPSHOT_PATH,
            )
        )
    return failures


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
        key = (observation["system_id"], observation["case_id"])
        if key[0] not in system_ids or key[1] not in case_ids or key in seen:
            failures.append(
                PolicyFailure(
                    "related-work-task-observations-rectangular",
                    f"{label}: unknown or duplicate system/case pair {key}",
                    SNAPSHOT_PATH,
                )
            )
            continue
        seen.add(key)
        failures.extend(_task_observation_failures(label, observation, source_by_id))
    expected = {(system_id, case_id) for system_id in system_ids for case_id in case_ids}
    if seen != expected:
        failures.append(
            PolicyFailure(
                "related-work-task-observations-rectangular",
                f"task observations must cover every system × case pair; missing={sorted(expected - seen)[:10]}",
                SNAPSHOT_PATH,
            )
        )


_TASK_OUTCOMES = {"supported", "partial", "unsupported", "not-applicable", "not-evaluated"}


def _task_observation_failures(
    label: str, observation: Mapping[str, object], source_by_id: Mapping[str, Mapping[str, object]]
) -> list[PolicyFailure]:
    choices = (
        (observation["applicability"] not in {"applicable", "out-of-scope"}, "invalid applicability"),
        (observation["outcome"] not in _TASK_OUTCOMES, "invalid outcome"),
        (observation["method"] not in {"repository-execution", "source-walkthrough"}, "invalid method"),
    )
    failures = [
        PolicyFailure("related-work-task-observation-outcome", f"{label}: {message}", SNAPSHOT_PATH)
        for failed, message in choices
        if failed
    ]
    failures.extend(_record_text_failures(label, observation, "related-work-task-observation", "case"))
    _validate_evidence_refs(
        observation["evidence_refs"],
        system_id=observation["system_id"],
        source_by_id=source_by_id,
        failures=failures,
        rule_id="related-work-task-observation-evidence",
        label=label,
    )
    return failures
