"""Historical satisfiability supplement loading and validation."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path

from raes_contracts.errors import EvidenceIntegrityError, InvalidInputError, OperationalError

from tools.formal_semantic_validation._shape import (
    closed_object,
    is_sequence,
    lookup,
    nonempty_string,
    stable_ids,
    string_list,
)
from tools.formal_semantic_validation._types import (
    COMMAND_KEYS,
    CURRENT_SATISFIABILITY_PROFILE,
    HISTORICAL_CLI,
    HISTORICAL_SATISFIABILITY_ANALYSIS_PROFILE,
    HISTORICAL_SATISFIABILITY_EXECUTION_PROFILE,
    HISTORICAL_SATISFIABILITY_PROFILE,
    MANIFEST_PATH,
    SATISFIABILITY_ANALYSIS_KEYS,
    SATISFIABILITY_CASE_KEYS,
    SATISFIABILITY_CONTROL_OUTCOMES,
    SATISFIABILITY_OBSERVATION_KEYS,
    SATISFIABILITY_SNAPSHOT_KEYS,
    SHA256_RE,
    JsonObject,
)
from tools.policy.common import PolicyFailure, safe_repo_path, sha256_file
from tools.policy.record_shape import hashable


@dataclass(frozen=True)
class _SatisfiabilityScope:
    repo_root: Path
    snapshot: JsonObject
    observations_by_case: dict[object, Mapping[str, object]]
    path: str
    snapshot_path: str
    replay_current: bool


def validate_satisfiability_analysis(
    repo_root: Path,
    manifest: JsonObject,
    snapshot: JsonObject,
    analysis: JsonObject,
    *,
    replay_current: bool = True,
) -> list[PolicyFailure]:
    """Recompute the finite-profile control matrix and replay every envelope."""

    failures: list[PolicyFailure] = []
    path = str(manifest.get("satisfiability_analysis_path"))
    snapshot_path = str(manifest.get("satisfiability_snapshot_path"))
    _manifest_revision_failures(manifest, failures)
    if not closed_object(
        analysis,
        SATISFIABILITY_ANALYSIS_KEYS,
        rule_id="formal-satisfiability-analysis-shape",
        label="satisfiability analysis",
        failures=failures,
        path=path,
    ):
        return failures
    snapshot_shape_valid = closed_object(
        snapshot,
        SATISFIABILITY_SNAPSHOT_KEYS,
        rule_id="formal-satisfiability-snapshot-shape",
        label="satisfiability execution snapshot",
        failures=failures,
        path=snapshot_path,
    )
    _satisfiability_scope_failures(analysis, failures, path)
    cases = None
    if snapshot_shape_valid:
        _satisfiability_join_failures(snapshot, analysis, failures, path, snapshot_path)
        cases = _validated_satisfiability_cases(analysis, failures, path)
    if cases is not None:
        cases_by_id = _cases_by_id(cases)
        _satisfiability_command_failures(snapshot, cases_by_id, analysis, failures, snapshot_path)
        observations_by_case = _satisfiability_observations(snapshot, cases_by_id, failures, snapshot_path)
        _satisfiability_case_failures(
            _SatisfiabilityScope(repo_root, snapshot, observations_by_case, path, snapshot_path, replay_current),
            cases,
            failures,
        )
    return failures


def _manifest_revision_failures(manifest: JsonObject, failures: list[PolicyFailure]) -> None:
    if manifest.get("revision") != "2.0.0":
        failures.append(
            PolicyFailure(
                "formal-satisfiability-manifest-revision",
                "the satisfiability supplement requires bundle revision 2.0.0",
                MANIFEST_PATH,
            )
        )


def _cases_by_id(cases: list[object]) -> dict[object, Mapping[str, object]]:
    return {
        item.get("case_id"): item
        for item in cases
        if isinstance(item, Mapping) and nonempty_string(item.get("case_id"))
    }


def _satisfiability_scope_failures(analysis: JsonObject, failures: list[PolicyFailure], path: str) -> None:
    if (
        analysis.get("profile") != HISTORICAL_SATISFIABILITY_ANALYSIS_PROFILE
        or analysis.get("revision") != "1.0.0"
        or analysis.get("issue_number") != 826
        or analysis.get("requirement_uid") != "ASR-530"
        or analysis.get("analysis_profile") != HISTORICAL_SATISFIABILITY_PROFILE
        or analysis.get("claim_class_id") != "constraint-satisfiability"
    ):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-scope",
                "the supplement must remain bound to issue 826, ASR-530, and the v1 finite-domain profile",
                path,
            )
        )


def _snapshot_binding_valid(snapshot: JsonObject, analysis: JsonObject) -> bool:
    return (
        snapshot.get("profile") == HISTORICAL_SATISFIABILITY_EXECUTION_PROFILE
        and snapshot.get("revision") == "1.0.0"
        and snapshot.get("execution_id") == analysis.get("execution_id")
        and snapshot.get("revision") == analysis.get("snapshot_revision")
        and snapshot.get("analysis_profile") == analysis.get("analysis_profile")
        and nonempty_string(snapshot.get("captured_at"))
        and nonempty_string(snapshot.get("solver_configuration_digest"))
        and snapshot.get("deviations") == []
    )


def _satisfiability_join_failures(
    snapshot: JsonObject,
    analysis: JsonObject,
    failures: list[PolicyFailure],
    path: str,
    snapshot_path: str,
) -> None:
    if not _snapshot_binding_valid(snapshot, analysis):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-snapshot-join",
                "the execution snapshot must bind the analysis, profile, configuration, and no-deviation run",
                snapshot_path,
            )
        )
    if (
        analysis.get("evidence_status") != "demonstrated"
        or not nonempty_string(analysis.get("scope"))
        or not string_list(analysis.get("limitations"))
    ):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-disclosure",
                "the bounded demonstrated result requires a scope and non-empty limitations",
                path,
            )
        )


def _validated_satisfiability_cases(
    analysis: JsonObject,
    failures: list[PolicyFailure],
    path: str,
) -> list[object] | None:
    cases = analysis.get("cases")
    if not is_sequence(cases) or len(cases) != len(SATISFIABILITY_CONTROL_OUTCOMES):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-control-coverage",
                "the supplement requires exactly one positive, negative, and unsupported control",
                path,
            )
        )
        return None
    controls = [item.get("control") for item in cases if isinstance(item, Mapping)]
    case_ids, unique_case_ids = stable_ids(cases, "case_id")
    if (
        not all(hashable(control) for control in controls)
        or set(controls) != set(SATISFIABILITY_CONTROL_OUTCOMES)
        or len(controls) != len(set(controls))
        or len(case_ids) != len(cases)
        or not unique_case_ids
    ):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-control-coverage",
                "controls and case ids must be complete, unique, and stable",
                path,
            )
        )
    return list(cases)


def _satisfiability_command_failures(
    snapshot: JsonObject,
    cases_by_id: dict[object, Mapping[str, object]],
    analysis: JsonObject,
    failures: list[PolicyFailure],
    snapshot_path: str,
) -> None:
    commands = snapshot.get("commands")
    command_ids, unique_command_ids = stable_ids(commands, "command_id")
    if not is_sequence(commands) or command_ids != set(cases_by_id) or not unique_command_ids:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-snapshot-commands",
                "the snapshot requires one fixed-argv command per satisfiability case",
                snapshot_path,
            )
        )
        commands = []
    for command in commands:
        if not closed_object(
            command,
            COMMAND_KEYS,
            rule_id="formal-satisfiability-command-shape",
            label="satisfiability command",
            failures=failures,
            path=snapshot_path,
        ):
            continue
        case = cases_by_id.get(command.get("command_id"))
        expected_argv = [
            HISTORICAL_CLI,
            "processor",
            "satisfiability",
            case.get("fixture_path") if isinstance(case, Mapping) else None,
            "--profile",
            analysis.get("analysis_profile"),
        ]
        if command.get("argv") != expected_argv or command.get("network") != "disabled":
            failures.append(
                PolicyFailure(
                    "formal-satisfiability-snapshot-commands",
                    f"command {command.get('command_id')!r} drifted from its fixed offline invocation",
                    snapshot_path,
                )
            )


def _satisfiability_observations(
    snapshot: JsonObject,
    cases_by_id: dict[object, Mapping[str, object]],
    failures: list[PolicyFailure],
    snapshot_path: str,
) -> dict[object, Mapping[str, object]]:
    observations = snapshot.get("observations")
    observation_ids, unique_observation_ids = stable_ids(observations, "case_id")
    if not is_sequence(observations) or observation_ids != set(cases_by_id) or not unique_observation_ids:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-snapshot-coverage",
                "the snapshot requires one observation per satisfiability case",
                snapshot_path,
            )
        )
        observations = []
    observations_by_case: dict[object, Mapping[str, object]] = {}
    for observation in observations:
        if not closed_object(
            observation,
            SATISFIABILITY_OBSERVATION_KEYS,
            rule_id="formal-satisfiability-observation-shape",
            label="satisfiability observation",
            failures=failures,
            path=snapshot_path,
        ):
            continue
        observations_by_case[observation.get("case_id")] = observation
        if (
            observation.get("evidence_profile") != "scenario-satisfiability-evidence/v1"
            or observation.get("replayable") is not True
            or not nonempty_string(observation.get("limitation"))
        ):
            failures.append(
                PolicyFailure(
                    "formal-satisfiability-snapshot-disclosure",
                    f"observation {observation.get('case_id')!r} lacks replay or limitation disclosure",
                    snapshot_path,
                )
            )
    return observations_by_case


def _normalized_case_digest_matches(evidence: object, item: Mapping[str, object]) -> bool:
    return evidence.normalized_model_digest == item.get("expected_normalized_model_digest")


def _observation_drifted(
    observation: Mapping[str, object] | None,
    evidence: object,
    snapshot: JsonObject,
) -> bool:
    if observation is None:
        return True
    observation_normalized_digest_matches = (
        observation.get("normalized_model_digest") == evidence.normalized_model_digest
    )
    solver_digest_matches = snapshot.get("solver_configuration_digest") == evidence.solver_configuration_digest
    return (
        observation.get("actual_outcome") != evidence.outcome.value
        or observation.get("source_byte_digest") != evidence.source.byte_digest
        or not observation_normalized_digest_matches
        or not solver_digest_matches
    )


def _control_evidence_failures(
    control: object,
    evidence: object,
    failures: list[PolicyFailure],
    path: str,
) -> None:
    if control == "positive" and evidence.witness is None:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-evidence-shape",
                "positive control lacks a witness",
                path,
            )
        )
    elif control == "negative" and evidence.unsat_core is None:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-evidence-shape",
                "negative control lacks a core",
                path,
            )
        )
    elif control == "unsupported" and (evidence.unsupported is None or not evidence.diagnostics):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-evidence-shape",
                "unsupported control lacks its fail-closed disclosure",
                path,
            )
        )


def _satisfiability_case_entry_failures(
    scope: _SatisfiabilityScope,
    item: Mapping[str, object],
    failures: list[PolicyFailure],
) -> None:
    path = scope.path
    case_id = item.get("case_id")
    control = item.get("control")
    expected_for_control = SATISFIABILITY_CONTROL_OUTCOMES.get(str(control))
    if expected_for_control is None or item.get("expected_outcome") != expected_for_control:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-replay-drift",
                f"case {case_id!r} does not preserve its control outcome",
                path,
            )
        )
    fixture_value = item.get("fixture_path")
    fixture = safe_repo_path(scope.repo_root, str(fixture_value)) if nonempty_string(fixture_value) else None
    if fixture is None or not fixture.is_file():
        failures.append(
            PolicyFailure(
                "formal-satisfiability-case-path",
                f"case {case_id!r} has a missing or unsafe fixture",
                path,
            )
        )
        return
    if not nonempty_string(item.get("limitation")):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-case-limit",
                f"case {case_id!r} must record a limitation",
                path,
            )
        )
    if not scope.replay_current:
        if not _historical_control_matches(scope, item, fixture, expected_for_control):
            failures.append(
                PolicyFailure(
                    "formal-satisfiability-snapshot-drift",
                    "historical control or source digest join is invalid",
                    scope.snapshot_path,
                )
            )
        return
    _current_control_failures(scope, item, fixture, failures)


def _historical_control_matches(
    scope: _SatisfiabilityScope, item: Mapping[str, object], fixture: Path, expected_for_control: object
) -> bool:
    case_id = item.get("case_id")
    observation = scope.observations_by_case.get(case_id, {}) if hashable(case_id) else {}
    digest = item.get("expected_normalized_model_digest")
    return (
        isinstance(digest, str)
        and digest.startswith("sha256:")
        and bool(SHA256_RE.fullmatch(digest[7:]))
        and observation.get("normalized_model_digest") == digest
        and observation.get("actual_outcome") == expected_for_control
        and observation.get("source_byte_digest") == "sha256:" + sha256_file(fixture)
    )


def _current_control_failures(
    scope: _SatisfiabilityScope, item: Mapping[str, object], fixture: Path, failures: list[PolicyFailure]
) -> None:
    from raes_processor.satisfiability import analyze_scenario_file, replay_satisfiability_evidence

    case_id = item.get("case_id")
    try:
        evidence = analyze_scenario_file(fixture, profile=CURRENT_SATISFIABILITY_PROFILE)
        replay_satisfiability_evidence(fixture, evidence)
    except (OSError, InvalidInputError, OperationalError, EvidenceIntegrityError) as exc:
        failures.append(
            PolicyFailure(
                "formal-satisfiability-replay-error",
                f"case {case_id!r} could not complete production replay ({type(exc).__name__})",
                scope.path,
            )
        )
        return
    if evidence.outcome.value != item.get("expected_outcome") or not _normalized_case_digest_matches(evidence, item):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-replay-drift",
                f"case {case_id!r} drifted from its frozen outcome or normalized model",
                scope.path,
            )
        )
    if _observation_drifted(lookup(scope.observations_by_case, case_id), evidence, scope.snapshot):
        failures.append(
            PolicyFailure(
                "formal-satisfiability-snapshot-drift",
                f"case {case_id!r} drifted from its execution snapshot",
                scope.snapshot_path,
            )
        )
    _control_evidence_failures(item.get("control"), evidence, failures, scope.path)


def _satisfiability_case_failures(
    scope: _SatisfiabilityScope,
    cases: list[object],
    failures: list[PolicyFailure],
) -> None:
    for item in cases:
        if not closed_object(
            item,
            SATISFIABILITY_CASE_KEYS,
            rule_id="formal-satisfiability-case-shape",
            label="satisfiability case",
            failures=failures,
            path=scope.path,
        ):
            continue
        _satisfiability_case_entry_failures(scope, item, failures)
