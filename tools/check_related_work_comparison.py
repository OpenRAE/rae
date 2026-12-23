#!/usr/bin/env python3
"""Validate the frozen, evidence-backed related-work comparison bundle."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import json
from collections.abc import Mapping
from pathlib import Path

from raes_contracts.errors import InvalidInputError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.policy.common import (
    PolicyFailure,
    load_bounded_json_object,
)
from tools.policy.record_shape import bounded_list, exact_keys, record_ids
from tools.related_work_comparison.analysis import validate_analysis
from tools.related_work_comparison.evidence import validate_observations, validate_sources, validate_task_observations
from tools.related_work_comparison.protocol import (
    ANALYSIS_PATH,
    ANALYSIS_RULE_KEYS,
    AXIS_KEYS,
    CASE_CRITERIA_KEYS,
    CASE_KEYS,
    EXPECTED_AXIS_IDS,
    MAX_AXES,
    MAX_CASES,
    MAX_FILE_BYTES,
    MAX_OBSERVATIONS,
    MAX_SOURCES,
    MAX_SYSTEMS,
    PROTOCOL_KEYS,
    PROTOCOL_PATH,
    SNAPSHOT_KEYS,
    SNAPSHOT_PATH,
    STRATUM_KEYS,
    SYSTEM_KEYS,
)
from tools.related_work_comparison.publication import render_publication, validate_publication

__all__ = (
    "EXPECTED_AXIS_IDS",
    "PROTOCOL_PATH",
    "evaluate",
    "load_bundle",
    "main",
    "render_publication",
    "validate_bundle",
)


def load_bundle(
    repo_root: Path = REPO_ROOT,
) -> tuple[dict[str, object], dict[str, object], dict[str, object]]:
    """Load the three frozen bundle artifacts with strict duplicate-key handling."""

    return (
        load_bounded_json_object(repo_root, PROTOCOL_PATH, max_bytes=MAX_FILE_BYTES),
        load_bounded_json_object(repo_root, SNAPSHOT_PATH, max_bytes=MAX_FILE_BYTES),
        load_bounded_json_object(repo_root, ANALYSIS_PATH, max_bytes=MAX_FILE_BYTES),
    )


def validate_bundle(
    repo_root: Path,
    protocol: dict[str, object],
    snapshot: dict[str, object],
    analysis: dict[str, object],
    *,
    validate_paths: bool = True,
) -> list[PolicyFailure]:
    """Validate closed shapes, joins, evidence, analysis recomputation, and publication parity."""

    failures: list[PolicyFailure] = []
    if not exact_keys(
        protocol,
        PROTOCOL_KEYS,
        failures,
        rule_id="related-work-protocol-shape",
        label="protocol",
        path=PROTOCOL_PATH,
    ):
        return failures
    strata = bounded_list(
        protocol["scope_strata"],
        MAX_SYSTEMS,
        failures,
        rule_id="related-work-protocol-shape",
        label="scope_strata",
        path=PROTOCOL_PATH,
    )
    systems = bounded_list(
        protocol["systems"],
        MAX_SYSTEMS,
        failures,
        rule_id="related-work-protocol-shape",
        label="systems",
        path=PROTOCOL_PATH,
    )
    axes = bounded_list(
        protocol["axes"],
        MAX_AXES,
        failures,
        rule_id="related-work-protocol-shape",
        label="axes",
        path=PROTOCOL_PATH,
    )
    cases = bounded_list(
        protocol["cases"],
        MAX_CASES,
        failures,
        rule_id="related-work-protocol-shape",
        label="cases",
        path=PROTOCOL_PATH,
    )
    stratum_ids = record_ids(
        strata,
        "stratum_id",
        failures,
        rule_id="related-work-protocol-id",
        label="scope stratum",
        path=PROTOCOL_PATH,
    )
    system_ids = record_ids(
        systems,
        "system_id",
        failures,
        rule_id="related-work-protocol-id",
        label="system",
        path=PROTOCOL_PATH,
    )
    axis_ids = record_ids(
        axes,
        "axis_id",
        failures,
        rule_id="related-work-protocol-id",
        label="axis",
        path=PROTOCOL_PATH,
    )
    case_ids = record_ids(
        cases,
        "case_id",
        failures,
        rule_id="related-work-protocol-id",
        label="case",
        path=PROTOCOL_PATH,
    )
    if axis_ids != EXPECTED_AXIS_IDS:
        failures.append(
            PolicyFailure(
                "related-work-axis-set",
                f"protocol axes must exactly match {sorted(EXPECTED_AXIS_IDS)}; got {sorted(axis_ids)}",
                PROTOCOL_PATH,
            )
        )
    for index, stratum in enumerate(strata):
        exact_keys(
            stratum,
            STRATUM_KEYS,
            failures,
            rule_id="related-work-protocol-shape",
            label=f"scope_strata[{index}]",
            path=PROTOCOL_PATH,
        )
    system_by_id: dict[str, Mapping[str, object]] = {}
    for index, raw_system in enumerate(systems):
        if not exact_keys(
            raw_system,
            SYSTEM_KEYS,
            failures,
            rule_id="related-work-protocol-shape",
            label=f"systems[{index}]",
            path=PROTOCOL_PATH,
        ):
            continue
        system_by_id[raw_system["system_id"]] = raw_system
        if raw_system["scope_stratum"] not in stratum_ids:
            failures.append(
                PolicyFailure(
                    "related-work-system-stratum",
                    f"{raw_system['system_id']}: unknown scope stratum",
                    PROTOCOL_PATH,
                )
            )
        name = raw_system["name"]
        if not isinstance(name, str) or "/" in name or name.endswith("*"):
            failures.append(
                PolicyFailure(
                    "related-work-composite-system",
                    f"{raw_system['system_id']}: system identities must not be composite",
                    PROTOCOL_PATH,
                )
            )
    for index, raw_axis in enumerate(axes):
        if not exact_keys(
            raw_axis,
            AXIS_KEYS,
            failures,
            rule_id="related-work-protocol-shape",
            label=f"axes[{index}]",
            path=PROTOCOL_PATH,
        ):
            continue
        if (
            raw_axis["direction"] != "higher-is-stronger-evidence"
            or not isinstance(raw_axis["rubric"], dict)
            or set(raw_axis["rubric"]) != {"0", "1", "2", "3"}
        ):
            failures.append(
                PolicyFailure(
                    "related-work-axis-rubric",
                    f"{raw_axis['axis_id']}: invalid ordinal rubric",
                    PROTOCOL_PATH,
                )
            )
    case_kinds: set[str] = set()
    for index, raw_case in enumerate(cases):
        if not exact_keys(
            raw_case,
            CASE_KEYS,
            failures,
            rule_id="related-work-protocol-shape",
            label=f"cases[{index}]",
            path=PROTOCOL_PATH,
        ):
            continue
        case_kinds.add(raw_case["kind"])
        exact_keys(
            raw_case["criteria"],
            CASE_CRITERIA_KEYS,
            failures,
            rule_id="related-work-protocol-shape",
            label=f"cases[{index}].criteria",
            path=PROTOCOL_PATH,
        )
    if not {"authoring-task", "negative-case"}.issubset(case_kinds):
        failures.append(
            PolicyFailure(
                "related-work-case-coverage",
                "protocol requires representative authoring tasks and negative cases",
                PROTOCOL_PATH,
            )
        )
    exact_keys(
        protocol["analysis_rules"],
        ANALYSIS_RULE_KEYS,
        failures,
        rule_id="related-work-protocol-shape",
        label="analysis_rules",
        path=PROTOCOL_PATH,
    )
    if not isinstance(protocol["amendment_log"], list):
        failures.append(
            PolicyFailure(
                "related-work-protocol-shape",
                "amendment_log must be a list",
                PROTOCOL_PATH,
            )
        )

    if not exact_keys(
        snapshot,
        SNAPSHOT_KEYS,
        failures,
        rule_id="related-work-snapshot-shape",
        label="snapshot",
        path=SNAPSHOT_PATH,
    ):
        return failures
    if snapshot["protocol_revision"] != protocol["revision"]:
        failures.append(
            PolicyFailure(
                "related-work-snapshot-join",
                "snapshot protocol revision mismatch",
                SNAPSHOT_PATH,
            )
        )
    sources = bounded_list(
        snapshot["sources"],
        MAX_SOURCES,
        failures,
        rule_id="related-work-snapshot-shape",
        label="sources",
        path=SNAPSHOT_PATH,
    )
    observations = bounded_list(
        snapshot["observations"],
        MAX_OBSERVATIONS,
        failures,
        rule_id="related-work-snapshot-shape",
        label="observations",
        path=SNAPSHOT_PATH,
    )
    task_observations = bounded_list(
        snapshot["task_observations"],
        MAX_OBSERVATIONS,
        failures,
        rule_id="related-work-snapshot-shape",
        label="task_observations",
        path=SNAPSHOT_PATH,
    )
    source_by_id = validate_sources(repo_root, sources, system_ids, failures, validate_paths=validate_paths)
    scores = validate_observations(observations, system_ids, axis_ids, source_by_id, failures)
    validate_task_observations(task_observations, system_ids, case_ids, source_by_id, failures)
    validate_analysis(protocol, snapshot, analysis, system_by_id, axis_ids, scores, failures)
    validate_publication(repo_root, protocol, snapshot, analysis, failures)
    return failures


def evaluate(repo_root: Path = REPO_ROOT) -> list[PolicyFailure]:
    try:
        protocol, snapshot, analysis = load_bundle(repo_root)
    except (OSError, InvalidInputError) as exc:
        return [PolicyFailure("related-work-bundle-invalid", str(exc))]
    return validate_bundle(repo_root, protocol, snapshot, analysis)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true", help="Emit failures as JSON")
    parser.add_argument(
        "--render-publication",
        action="store_true",
        help="Print the expected generated publication block",
    )
    args = parser.parse_args()
    try:
        protocol, snapshot, analysis = load_bundle(REPO_ROOT)
    except (OSError, InvalidInputError) as exc:
        failures = [PolicyFailure("related-work-bundle-invalid", str(exc))]
    else:
        if args.render_publication:
            print(render_publication(protocol, snapshot, analysis))
            return 0
        failures = validate_bundle(REPO_ROOT, protocol, snapshot, analysis)
    if args.json:
        print(json.dumps([failure.__dict__ for failure in failures], indent=2, sort_keys=True))
    else:
        for failure in failures:
            print(failure.render())
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(run_application(main))
