"""Measure, threshold, sampling, and execution-plan validation for the protocol."""

from __future__ import annotations

from collections.abc import Mapping

from tools.dsl_language_evaluation._keys import (
    ETHICS_KEYS,
    EXECUTION_PLAN_KEYS,
    MAX_CATALOG_ITEMS,
    MEASURE_KEYS,
    REQUIRED_TASK_KINDS,
    SAMPLING_KEYS,
    STAGE_APPLICABILITY_KEYS,
    SUBJECT_TASK_REQUIREMENT_KEYS,
    THRESHOLD_CONDITION_KEYS,
    THRESHOLD_KEYS,
)
from tools.dsl_language_evaluation._shape import protocol_records_by_id, string_list
from tools.policy.common import PolicyFailure
from tools.policy.record_shape import bounded_list, exact_keys, record_ids


def preregistration_failures(protocol: dict[str, object], failures: list[PolicyFailure], path: str) -> None:
    exact_keys(
        protocol["ethics_and_privacy"],
        ETHICS_KEYS,
        failures,
        rule_id="dsl-evaluation-protocol-shape",
        label="ethics_and_privacy",
        path=path,
    )
    if not protocol["validity_threats"] or not protocol["analysis_plan"]:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-preregistration",
                "validity threats and the analysis plan must be preregistered",
                path,
            )
        )
    if not isinstance(protocol["amendment_log"], list):
        failures.append(PolicyFailure("dsl-evaluation-protocol-shape", "amendment_log must be a list", path))


def _measure_join_failures(
    measure: Mapping[str, object],
    tasks: list[object],
    catalogs_ids: Mapping[str, set[str]],
    failures: list[PolicyFailure],
    path: str,
) -> list[str] | None:
    """Validate one measure's dimension/task joins; return its task ids."""

    measure_dimensions = string_list(measure["dimension_ids"], non_empty=True)
    if measure_dimensions is None or not set(measure_dimensions).issubset(catalogs_ids["dimension_ids"]):
        failures.append(
            PolicyFailure(
                "dsl-evaluation-measure-join",
                f"{measure['measure_id']}: invalid dimension ids",
                path,
            )
        )
    measure_tasks = string_list(measure["task_ids"], non_empty=True)
    if measure_tasks is None or not set(measure_tasks).issubset(catalogs_ids["task_ids"]):
        failures.append(
            PolicyFailure(
                "dsl-evaluation-measure-join",
                f"{measure['measure_id']}: invalid task ids",
                path,
            )
        )
    elif not all(
        set(measure_dimensions or []) & set(task["dimension_ids"])
        for task in tasks
        if isinstance(task, Mapping)
        and task.get("task_id") in measure_tasks
        and string_list(task.get("dimension_ids"), non_empty=True) is not None
    ):
        failures.append(
            PolicyFailure(
                "dsl-evaluation-measure-join",
                f"{measure['measure_id']}: task applicability must share a measured dimension",
                path,
            )
        )
    return measure_tasks


def _declaration_stage_pairs(
    measure: Mapping[str, object],
    declaration: Mapping[str, object],
    tasks_by_id: Mapping[str, Mapping[str, object]],
    measure_tasks: list[str] | None,
    failures: list[PolicyFailure],
    path: str,
) -> list[tuple[str, str]] | None:
    """Validate one stage-applicability declaration; return its task/variant pairs."""

    task_id = declaration["task_id"]
    task = tasks_by_id.get(task_id) if isinstance(task_id, str) else None
    declaration_variants = string_list(declaration["variant_ids"], non_empty=True)
    declaration_stages = string_list(declaration["artifact_stage_ids"], non_empty=True)
    invalid = any(
        (
            task is None,
            measure_tasks is None,
            task_id not in (measure_tasks or []),
            declaration_variants is None,
            not set(declaration_variants or []).issubset(_task_id_set(task, "variant_ids")),
            declaration_stages is None,
            not set(declaration_stages or []).issubset(_task_id_set(task, "artifact_stage_ids")),
        )
    )
    if invalid:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-measure-stage-applicability",
                f"{measure['measure_id']}: invalid task, variant, or stage applicability",
                path,
            )
        )
        return None
    assert declaration_variants is not None
    return [(task_id, variant_id) for variant_id in declaration_variants]


def _task_id_set(task: Mapping[str, object] | None, field: str) -> set[str]:
    if task is None:
        return set()
    return set(string_list(task.get(field), non_empty=True) or [])


def _stage_applicability_failures(
    measure: Mapping[str, object],
    index: int,
    tasks_by_id: Mapping[str, Mapping[str, object]],
    measure_tasks: list[str] | None,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    applicability = bounded_list(
        measure["stage_applicability"],
        MAX_CATALOG_ITEMS,
        failures,
        rule_id="dsl-evaluation-measure-stage-applicability",
        label=f"measures[{index}].stage_applicability",
        path=path,
    )
    actual_stage_pairs: set[tuple[str, str]] = set()
    duplicate_stage_pairs: set[tuple[str, str]] = set()
    for applicability_index, declaration in enumerate(applicability):
        if not exact_keys(
            declaration,
            STAGE_APPLICABILITY_KEYS,
            failures,
            rule_id="dsl-evaluation-measure-stage-applicability",
            label=(f"measures[{index}].stage_applicability[{applicability_index}]"),
            path=path,
        ):
            continue
        pairs = _declaration_stage_pairs(measure, declaration, tasks_by_id, measure_tasks, failures, path)
        if pairs is None:
            continue
        for pair in pairs:
            if pair in actual_stage_pairs:
                duplicate_stage_pairs.add(pair)
            actual_stage_pairs.add(pair)
    expected_stage_pairs = {
        (task_id, variant_id)
        for task_id in (measure_tasks or [])
        for variant_id in (string_list(tasks_by_id.get(task_id, {}).get("variant_ids"), non_empty=True) or [])
    }
    if actual_stage_pairs != expected_stage_pairs or duplicate_stage_pairs:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-measure-stage-coverage",
                f"{measure['measure_id']}: every task/variant requires one stage declaration",
                path,
            )
        )


def _measure_failures(
    protocol: dict[str, object],
    catalogs_ids: Mapping[str, set[str]],
    records: Mapping[str, list[object]],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    tasks_by_id = protocol_records_by_id(protocol, "tasks", "task_id")
    for index, measure in enumerate(records["measures"]):
        if not exact_keys(
            measure,
            MEASURE_KEYS,
            failures,
            rule_id="dsl-evaluation-protocol-shape",
            label=f"measures[{index}]",
            path=path,
        ):
            continue
        measure_tasks = _measure_join_failures(measure, records["tasks"], catalogs_ids, failures, path)
        _stage_applicability_failures(measure, index, tasks_by_id, measure_tasks, failures, path)


def _threshold_condition_failures(
    threshold: Mapping[str, object],
    index: int,
    conditions: list[object],
    measure_ids: set[str],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    for condition_index, condition in enumerate(conditions):
        if not exact_keys(
            condition,
            THRESHOLD_CONDITION_KEYS,
            failures,
            rule_id="dsl-evaluation-threshold-shape",
            label=f"thresholds[{index}].conditions[{condition_index}]",
            path=path,
        ):
            continue
        if (
            not isinstance(condition["measure_id"], str)
            or condition["measure_id"] not in measure_ids
            or not isinstance(condition["operator"], str)
            or condition["operator"] not in {">=", "<=", "=="}
            or isinstance(condition["target"], bool)
            or not isinstance(condition["target"], (int, float))
        ):
            failures.append(
                PolicyFailure(
                    "dsl-evaluation-threshold-join",
                    f"{threshold['dimension_id']}: invalid measure, operator, or target",
                    path,
                )
            )


def _threshold_failures(
    catalogs_ids: Mapping[str, set[str]],
    thresholds: list[object],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    threshold_ids = record_ids(
        thresholds,
        "dimension_id",
        failures,
        rule_id="dsl-evaluation-threshold-id",
        label="threshold",
        path=path,
    )
    for index, threshold in enumerate(thresholds):
        if not exact_keys(
            threshold,
            THRESHOLD_KEYS,
            failures,
            rule_id="dsl-evaluation-protocol-shape",
            label=f"thresholds[{index}]",
            path=path,
        ):
            continue
        conditions = bounded_list(
            threshold["conditions"],
            16,
            failures,
            rule_id="dsl-evaluation-threshold-shape",
            label=f"thresholds[{index}].conditions",
            path=path,
        )
        if threshold["logic"] != "all" or not conditions:
            failures.append(
                PolicyFailure(
                    "dsl-evaluation-threshold-shape",
                    f"{threshold['dimension_id']}: threshold requires non-empty all conditions",
                    path,
                )
            )
        _threshold_condition_failures(threshold, index, conditions, catalogs_ids["measure_ids"], failures, path)
    if threshold_ids != catalogs_ids["dimension_ids"]:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-threshold-coverage",
                "every dimension requires exactly one preregistered threshold",
                path,
            )
        )


def _sampling_plan_failures(
    protocol: dict[str, object],
    personas: list[object],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if not exact_keys(
        protocol["sampling_plan"],
        SAMPLING_KEYS,
        failures,
        rule_id="dsl-evaluation-protocol-shape",
        label="sampling_plan",
        path=path,
    ):
        return
    sampling = protocol["sampling_plan"]
    minimum = sampling["minimum_per_persona"]
    target = sampling["target_total"]
    if not isinstance(minimum, int) or minimum < 1 or not isinstance(target, int):
        failures.append(PolicyFailure("dsl-evaluation-sampling-plan", "invalid sample sizes", path))
    elif target < sum(
        item.get("minimum_completed_subjects", 0)
        for item in personas
        if isinstance(item, Mapping) and isinstance(item.get("minimum_completed_subjects"), int)
    ):
        failures.append(
            PolicyFailure(
                "dsl-evaluation-sampling-plan",
                "target_total cannot cover the required per-persona minimum",
                path,
            )
        )


def _subject_requirement_failures(
    requirement: Mapping[str, object],
    persona_ids: set[str],
    tasks_by_id: Mapping[str, Mapping[str, object]],
    failures: list[PolicyFailure],
    path: str,
) -> list[str] | None:
    """Validate one workload requirement; return its task kinds when valid."""

    task_kind_values = string_list(requirement["task_kinds"], non_empty=True)
    minimum = requirement["minimum_assigned_attempts"]
    if (
        task_kind_values is None
        or not set(task_kind_values).issubset(REQUIRED_TASK_KINDS)
        or isinstance(minimum, bool)
        or not isinstance(minimum, int)
        or minimum < 1
    ):
        failures.append(
            PolicyFailure(
                "dsl-evaluation-subject-workload-plan",
                f"{requirement['requirement_id']}: invalid task kinds or minimum",
                path,
            )
        )
        return None
    for persona_id in persona_ids:
        if not any(
            task.get("kind") in task_kind_values
            and persona_id in (string_list(task.get("persona_ids"), non_empty=True) or [])
            for task in tasks_by_id.values()
        ):
            failures.append(
                PolicyFailure(
                    "dsl-evaluation-subject-workload-plan",
                    f"{requirement['requirement_id']}: no eligible task for {persona_id}",
                    path,
                )
            )
    return task_kind_values


def _execution_plan_failures(
    protocol: dict[str, object],
    persona_ids: set[str],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if not exact_keys(
        protocol["execution_plan"],
        EXECUTION_PLAN_KEYS,
        failures,
        rule_id="dsl-evaluation-protocol-shape",
        label="execution_plan",
        path=path,
    ):
        return
    tasks_by_id = protocol_records_by_id(protocol, "tasks", "task_id")
    execution_plan = protocol["execution_plan"]
    requirements = bounded_list(
        execution_plan["subject_task_requirements"],
        16,
        failures,
        rule_id="dsl-evaluation-subject-workload-plan",
        label="execution_plan.subject_task_requirements",
        path=path,
    )
    requirement_ids = record_ids(
        requirements,
        "requirement_id",
        failures,
        rule_id="dsl-evaluation-subject-workload-plan",
        label="subject task requirement",
        path=path,
    )
    declared_kinds: set[str] = set()
    duplicate_kinds: set[str] = set()
    for index, requirement in enumerate(requirements):
        if not exact_keys(
            requirement,
            SUBJECT_TASK_REQUIREMENT_KEYS,
            failures,
            rule_id="dsl-evaluation-subject-workload-plan",
            label=f"execution_plan.subject_task_requirements[{index}]",
            path=path,
        ):
            continue
        task_kind_values = _subject_requirement_failures(requirement, persona_ids, tasks_by_id, failures, path)
        if task_kind_values is None:
            continue
        overlap = declared_kinds & set(task_kind_values)
        duplicate_kinds.update(overlap)
        declared_kinds.update(task_kind_values)
    if not requirement_ids or declared_kinds != REQUIRED_TASK_KINDS or duplicate_kinds:
        failures.append(
            PolicyFailure(
                "dsl-evaluation-subject-workload-plan",
                "subject task requirements must partition every required task kind",
                path,
            )
        )


def plan_failures(
    protocol: dict[str, object],
    catalogs_ids: Mapping[str, set[str]],
    records: Mapping[str, list[object]],
    failures: list[PolicyFailure],
    path: str,
) -> None:
    _measure_failures(protocol, catalogs_ids, records, failures, path)
    _threshold_failures(catalogs_ids, records["thresholds"], failures, path)
    _sampling_plan_failures(protocol, records["personas"], failures, path)
    _execution_plan_failures(protocol, catalogs_ids["persona_ids"], failures, path)
