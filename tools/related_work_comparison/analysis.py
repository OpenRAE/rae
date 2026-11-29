"""Recomputation and checks of the related-work analysis: frontier, weighted ranking and claims."""

from __future__ import annotations

from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass

from tools.policy.common import PolicyFailure
from tools.policy.record_shape import bounded_list, bounded_text, exact_keys, valid_id
from tools.related_work_comparison.protocol import (
    ANALYSIS_KEYS,
    ANALYSIS_PATH,
    CLAIM_DERIVATION_KEYS,
    CLAIM_EVIDENCE_STATUSES,
    CLAIM_KEYS,
    FALSIFICATION_KEYS,
    HISTORICAL_SYSTEM_ID,
    MAX_CASES,
    MAX_SYSTEMS,
    PARETO_KEYS,
    SENSITIVITY_KEYS,
    TEXT_LIMIT,
    WEIGHT_PROFILE_KEYS,
    bounded_text_list,
)


def _pareto_frontier(
    system_ids: Sequence[str],
    axis_ids: Sequence[str],
    scores: Mapping[tuple[str, str], int | None],
) -> list[str]:
    frontier: list[str] = []
    for candidate in system_ids:
        dominated = False
        for challenger in system_ids:
            if challenger == candidate:
                continue
            candidate_scores = [scores.get((candidate, axis_id)) for axis_id in axis_ids]
            challenger_scores = [scores.get((challenger, axis_id)) for axis_id in axis_ids]
            if any(value is None for value in candidate_scores + challenger_scores):
                continue
            if all(right >= left for left, right in zip(candidate_scores, challenger_scores, strict=True)) and any(
                right > left for left, right in zip(candidate_scores, challenger_scores, strict=True)
            ):
                dominated = True
                break
        if not dominated:
            frontier.append(candidate)
    return sorted(frontier)


def _weighted_totals(
    system_ids: Sequence[str],
    weights: Mapping[str, object],
    scores: Mapping[tuple[str, str], int | None],
) -> dict[str, int]:
    totals: dict[str, int] = {}
    for system_id in system_ids:
        total = 0
        for axis_id, raw_weight in weights.items():
            weight = raw_weight if isinstance(raw_weight, int) else 0
            score = scores.get((system_id, axis_id))
            if score is not None:
                total += score * weight
        totals[system_id] = total
    return totals


def _ranking(totals: Mapping[str, int]) -> list[str]:
    return sorted(totals, key=lambda system_id: (-totals[system_id], system_id))


def _count_word(value: int) -> str:
    return {
        0: "zero",
        1: "one",
        2: "two",
        3: "three",
        4: "four",
        5: "five",
        6: "six",
        7: "seven",
        8: "eight",
    }.get(value, str(value))


def _expected_claim_derivations(
    system_by_id: Mapping[str, Mapping[str, object]],
    scores: Mapping[tuple[str, str], int | None],
    profile_winner_by_id: Mapping[str, str],
) -> dict[str, dict[str, object]]:
    scope_strata = sorted({str(system["scope_stratum"]) for system in system_by_id.values()})
    scenario_system_ids = sorted(
        system_id for system_id, system in system_by_id.items() if system["scope_stratum"] == "scenario-authoring"
    )
    breadth_scores = {system_id: scores.get((system_id, "expressive-breadth")) for system_id in scenario_system_ids}
    numeric_breadth_scores = [score for score in breadth_scores.values() if isinstance(score, int)]
    max_breadth_score = max(numeric_breadth_scores) if numeric_breadth_scores else None
    breadth_leaders = sorted(system_id for system_id, score in breadth_scores.items() if score == max_breadth_score)

    comparison_specs = [
        ("cacao-v2", "governance-community", HISTORICAL_SYSTEM_ID),
        ("cyber-fom", "governance-community", HISTORICAL_SYSTEM_ID),
        ("cyborg", "implementation-maturity", HISTORICAL_SYSTEM_ID),
        ("ocr-sdl", "implementation-maturity", HISTORICAL_SYSTEM_ID),
    ]
    comparisons = [
        {
            "axis_id": axis_id,
            "left_system_id": left_system_id,
            "left_score": scores.get((left_system_id, axis_id)),
            "operator": "greater-than",
            "right_system_id": right_system_id,
            "right_score": scores.get((right_system_id, axis_id)),
        }
        for left_system_id, axis_id, right_system_id in comparison_specs
    ]
    all_profile_winners = dict(sorted(profile_winner_by_id.items()))
    selected_profile_winners = {
        profile_id: profile_winner_by_id.get(profile_id)
        for profile_id in (
            "breadth-and-composition",
            "formal-rigor",
            "maturity-and-governance",
        )
    }
    return {
        "no-overall-winner": {
            "kind": "scope-and-sensitivity",
            "scope_strata": scope_strata,
            "profile_winners": all_profile_winners,
            "ranking_reversal_observed": len(set(all_profile_winners.values())) > 1,
        },
        "scope-qualified-breadth": {
            "kind": "axis-maximum",
            "scope_stratum": "scenario-authoring",
            "axis_id": "expressive-breadth",
            "system_scores": breadth_scores,
            "max_score": max_breadth_score,
            "leading_system_ids": breadth_leaders,
        },
        "maturity-governance": {
            "kind": "cell-comparisons",
            "comparisons": comparisons,
        },
        "sensitivity": {
            "kind": "profile-winners",
            "profile_winners": selected_profile_winners,
            "ranking_reversal_observed": len(set(selected_profile_winners.values())) > 1,
        },
    }


def _expected_claim_statement(
    kind: str,
    derivation: Mapping[str, object],
    system_by_id: Mapping[str, Mapping[str, object]],
) -> str:
    def system_name(system_id: object) -> str:
        system = system_by_id.get(str(system_id), {})
        name = system.get("name")
        return name if isinstance(name, str) else str(system_id)

    render = _CLAIM_STATEMENTS.get(kind)
    return render(derivation, system_name) if render is not None else ""


def _no_winner_statement(derivation: Mapping[str, object], _system_name: Callable[[object], str]) -> str:
    scope_count = len(derivation["scope_strata"])
    profile_count = len(derivation["profile_winners"])
    return (
        f"No overall winner is supported: the {_count_word(scope_count)} declared scope strata are analyzed "
        f"separately, and the scenario-authoring first-ranked system changes across the "
        f"{_count_word(profile_count)} declared weight profiles."
    )


def _breadth_statement(derivation: Mapping[str, object], system_name: Callable[[object], str]) -> str:
    system_scores = derivation["system_scores"]
    leaders = derivation["leading_system_ids"]
    leader_name = system_name(leaders[0]) if isinstance(leaders, list) and len(leaders) == 1 else "No system"
    return (
        f"Within the {_count_word(len(system_scores))}-system scenario-authoring stratum and this frozen "
        f"rubric, {leader_name} is the sole expressive-breadth leader at level {derivation['max_score']}. "
        "This is the broadest combined surface observed in this corpus; `highest quality` is not supported, "
        "and standardization or maturity do not follow from breadth."
    )


def _maturity_statement(derivation: Mapping[str, object], system_name: Callable[[object], str]) -> str:
    comparisons = {
        comparison["left_system_id"]: comparison
        for comparison in derivation["comparisons"]
        if isinstance(comparison, dict)
    }
    historical_level = comparisons["cacao-v2"]["right_score"]
    return (
        f"Against {system_name(HISTORICAL_SYSTEM_ID)}'s recorded level {historical_level}, "
        f"{system_name('cacao-v2')} and "
        f"{system_name('cyber-fom')} each record level {comparisons['cacao-v2']['left_score']} for governance "
        f"and community, while {system_name('cyborg')} records level {comparisons['cyborg']['left_score']} "
        f"and {system_name('ocr-sdl')} level {comparisons['ocr-sdl']['left_score']} for implementation "
        "maturity. These are axis-specific evidence comparisons, not cross-scope overall rankings or "
        "adoption claims."
    )


def _sensitivity_statement(derivation: Mapping[str, object], system_name: Callable[[object], str]) -> str:
    winners = derivation["profile_winners"]
    return (
        "Across the declared scenario-authoring profiles, breadth and composition ranks "
        f"{system_name(winners['breadth-and-composition'])} first, formal rigor ranks "
        f"{system_name(winners['formal-rigor'])} first, and maturity and governance ranks "
        f"{system_name(winners['maturity-and-governance'])} first; this observed reversal prohibits a "
        "weight-independent winner claim."
    )


_CLAIM_STATEMENTS: dict[str, Callable[[Mapping[str, object], Callable[[object], str]], str]] = {
    "no-overall-winner": _no_winner_statement,
    "scope-qualified-breadth": _breadth_statement,
    "maturity-governance": _maturity_statement,
    "sensitivity": _sensitivity_statement,
}


def _validate_claim_evidence_gate(
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
    raw_claim: Mapping[str, object],
    label: str,
    failures: list[PolicyFailure],
) -> None:
    issues: list[str] = []
    status = raw_claim["evidence_status"]
    if not isinstance(status, str) or status not in CLAIM_EVIDENCE_STATUSES:
        issues.append(f"unknown ADR-021 evidence status {status!r}")
    elif status != "partial":
        issues.append("corpus-bounded public claims must retain evidence_status='partial'")
    if not bounded_text_list(raw_claim["threats_to_validity"]):
        issues.append("threats_to_validity must be a non-empty bounded text list")
    falsification = raw_claim["falsification"]
    if not isinstance(falsification, dict) or set(falsification) != FALSIFICATION_KEYS:
        issues.append(f"falsification fields must exactly match {sorted(FALSIFICATION_KEYS)}")
    else:
        issues.extend(_falsification_issues(protocol, snapshot, analysis, falsification))
    if issues:
        failures.append(
            PolicyFailure(
                "related-work-claim-evidence-gate",
                f"{label}: " + "; ".join(issues),
                ANALYSIS_PATH,
            )
        )


def _falsification_issues(
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
    falsification: Mapping[str, object],
) -> list[str]:
    issues: list[str] = []
    if not bounded_text(falsification["protocol"], maximum=TEXT_LIMIT):
        issues.append("falsification protocol must be non-empty bounded text")
    issues.extend(
        f"{field} must be a non-empty bounded text list"
        for field in ("objective_pass_criteria", "objective_fail_criteria")
        if not bounded_text_list(falsification[field])
    )
    issues.extend(_evidence_class_issues(snapshot, falsification))
    expected_artifacts = [
        protocol.get("revision"),
        snapshot.get("snapshot_id"),
        analysis.get("analysis_id"),
    ]
    if falsification["evidence_artifact_refs"] != expected_artifacts:
        issues.append(f"named evidence artifacts must exactly match {expected_artifacts}")
    return issues


def _evidence_class_issues(snapshot: Mapping[str, object], falsification: Mapping[str, object]) -> list[str]:
    allowed = falsification["allowed_evidence_classes"]
    disallowed = falsification["disallowed_evidence_classes"]
    if not bounded_text_list(allowed) or not bounded_text_list(disallowed):
        return ["allowed and disallowed evidence classes must be non-empty bounded text lists"]
    issues: list[str] = []
    allowed_set = set(allowed)
    source_classes = {
        source.get("evidence_class")
        for source in snapshot.get("sources", [])
        if isinstance(source, dict) and isinstance(source.get("evidence_class"), str)
    }
    if not source_classes.issubset(allowed_set):
        issues.append(f"allowed evidence omits frozen source classes {sorted(source_classes - allowed_set)}")
    if allowed_set & set(disallowed):
        issues.append("allowed and disallowed evidence classes overlap")
    return issues


def validate_analysis(
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
    system_by_id: Mapping[str, Mapping[str, object]],
    axis_ids: set[str],
    scores: Mapping[tuple[str, str], int | None],
    failures: list[PolicyFailure],
) -> None:
    if not exact_keys(
        analysis,
        ANALYSIS_KEYS,
        failures,
        rule_id="related-work-analysis-shape",
        label="analysis",
        path=ANALYSIS_PATH,
    ):
        return
    if analysis["protocol_revision"] != protocol.get("revision") or analysis["snapshot_id"] != snapshot.get(
        "snapshot_id"
    ):
        failures.append(
            PolicyFailure(
                "related-work-analysis-join",
                "analysis does not identify the loaded protocol and snapshot",
                ANALYSIS_PATH,
            )
        )
    context = _AnalysisContext(system_by_id=system_by_id, axis_ids=axis_ids, scores=scores)
    _validate_pareto_groups(analysis["pareto_groups"], context, failures)
    profile_ids, winners, profile_winner_by_id = _validate_weight_profiles(
        analysis["weight_profiles"], context, failures
    )
    _validate_sensitivity(analysis["sensitivity"], profile_ids, winners, failures)
    _validate_claims(protocol, snapshot, analysis, context, profile_winner_by_id, failures)


@dataclass(frozen=True)
class _AnalysisContext:
    system_by_id: Mapping[str, Mapping[str, object]]
    axis_ids: set[str]
    scores: Mapping[tuple[str, str], int | None]


def _validate_pareto_groups(raw_groups: object, context: _AnalysisContext, failures: list[PolicyFailure]) -> None:
    pareto_groups = bounded_list(
        raw_groups,
        MAX_SYSTEMS,
        failures,
        rule_id="related-work-pareto-shape",
        label="pareto_groups",
        path=ANALYSIS_PATH,
    )
    for index, raw_group in enumerate(pareto_groups):
        label = f"pareto_groups[{index}]"
        if exact_keys(
            raw_group,
            PARETO_KEYS,
            failures,
            rule_id="related-work-pareto-shape",
            label=label,
            path=ANALYSIS_PATH,
        ):
            failures.extend(_pareto_group_failures(label, raw_group, context))


def _pareto_group_failures(
    label: str, raw_group: Mapping[str, object], context: _AnalysisContext
) -> list[PolicyFailure]:
    system_ids = raw_group["system_ids"]
    group_axis_ids = raw_group["axis_ids"]
    if not isinstance(system_ids, list) or not isinstance(group_axis_ids, list):
        return [PolicyFailure("related-work-pareto-shape", f"{label}: ids must be lists", ANALYSIS_PATH)]
    if any(system_id not in context.system_by_id for system_id in system_ids) or any(
        axis_id not in context.axis_ids for axis_id in group_axis_ids
    ):
        return [PolicyFailure("related-work-pareto-shape", f"{label}: unknown system or axis", ANALYSIS_PATH)]
    failures: list[PolicyFailure] = []
    if any(context.system_by_id[system_id]["scope_stratum"] != raw_group["scope_stratum"] for system_id in system_ids):
        failures.append(PolicyFailure("related-work-pareto-scope", f"{label}: mixed scope strata", ANALYSIS_PATH))
    if any(context.scores.get((system_id, axis_id)) is None for system_id in system_ids for axis_id in group_axis_ids):
        failures.append(
            PolicyFailure("related-work-pareto-scope", f"{label}: includes out-of-scope cells", ANALYSIS_PATH)
        )
    else:
        expected_frontier = _pareto_frontier(system_ids, group_axis_ids, context.scores)
        if raw_group["frontier_system_ids"] != expected_frontier:
            failures.append(
                PolicyFailure(
                    "related-work-pareto-drift",
                    f"{label}: recorded frontier does not match {expected_frontier}",
                    ANALYSIS_PATH,
                )
            )
    return failures


def _validate_weight_profiles(
    raw_profiles: object, context: _AnalysisContext, failures: list[PolicyFailure]
) -> tuple[list[str], list[str], dict[str, str]]:
    """Check each weight profile.

    Return the profile ids in order, the recomputed winner of each ranked profile in order, and the
    winner by profile id.
    """
    profiles = bounded_list(
        raw_profiles,
        MAX_CASES,
        failures,
        rule_id="related-work-weight-shape",
        label="weight_profiles",
        path=ANALYSIS_PATH,
    )
    profile_ids: list[str] = []
    profile_winner_by_id: dict[str, str] = {}
    winners: list[str] = []
    for index, raw_profile in enumerate(profiles):
        label = f"weight_profiles[{index}]"
        if not exact_keys(
            raw_profile,
            WEIGHT_PROFILE_KEYS,
            failures,
            rule_id="related-work-weight-shape",
            label=label,
            path=ANALYSIS_PATH,
        ):
            continue
        profile_ids.append(raw_profile["profile_id"])
        winner, profile_failures = _weight_profile_winner(label, raw_profile, context)
        failures.extend(profile_failures)
        if winner is not None:
            winners.append(winner)
            profile_winner_by_id[raw_profile["profile_id"]] = winner
    return profile_ids, winners, profile_winner_by_id


def _weight_problem(weights: object, axis_ids: set[str]) -> str | None:
    """Return why a weight profile does not weigh every axis with a bounded integer, or None."""
    if (
        not isinstance(weights, dict)
        or set(weights) != axis_ids
        or any(not isinstance(weight, int) or weight < 0 or weight > 10 for weight in weights.values())
    ):
        return "weights must cover all axes with bounded non-negative integers"
    return None if any(weights.values()) else "at least one weight is required"


def _weight_profile_winner(
    label: str, raw_profile: Mapping[str, object], context: _AnalysisContext
) -> tuple[str | None, list[PolicyFailure]]:
    weights = raw_profile["weights"]
    problem = _weight_problem(weights, context.axis_ids)
    if problem is not None or not isinstance(weights, dict):
        return None, [PolicyFailure("related-work-weight-shape", f"{label}: {problem}", ANALYSIS_PATH)]
    systems = sorted(
        system_id
        for system_id, system in context.system_by_id.items()
        if system["scope_stratum"] == raw_profile["scope_stratum"]
    )
    expected_totals = _weighted_totals(systems, weights, context.scores)
    expected_ranking = _ranking(expected_totals)
    failures: list[PolicyFailure] = []
    if raw_profile["totals"] != expected_totals or raw_profile["ranking"] != expected_ranking:
        failures.append(
            PolicyFailure(
                "related-work-weight-drift",
                f"{label}: totals/ranking do not match recomputation",
                ANALYSIS_PATH,
            )
        )
    return (expected_ranking[0] if expected_ranking else None), failures


def _validate_sensitivity(
    sensitivity: object, profile_ids: list[str], winners: list[str], failures: list[PolicyFailure]
) -> None:
    if not exact_keys(
        sensitivity,
        SENSITIVITY_KEYS,
        failures,
        rule_id="related-work-sensitivity-shape",
        label="sensitivity",
        path=ANALYSIS_PATH,
    ) or not isinstance(sensitivity, dict):
        # exact_keys admits only an object; the isinstance test only narrows its type.
        return
    expected_winners = sorted(set(winners))
    reversal = len(expected_winners) > 1
    if (
        sensitivity["profile_ids"] != profile_ids
        or sensitivity["winning_systems"] != expected_winners
        or sensitivity["ranking_reversal_observed"] is not reversal
    ):
        failures.append(
            PolicyFailure(
                "related-work-sensitivity-drift",
                "sensitivity record hides or misstates recomputed profile reversals",
                ANALYSIS_PATH,
            )
        )


_REQUIRED_CLAIM_KINDS = {"no-overall-winner", "scope-qualified-breadth", "maturity-governance", "sensitivity"}


def _validate_claims(
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
    context: _AnalysisContext,
    profile_winner_by_id: Mapping[str, str],
    failures: list[PolicyFailure],
) -> None:
    claims = bounded_list(
        analysis["claims"],
        MAX_CASES,
        failures,
        rule_id="related-work-claim-shape",
        label="claims",
        path=ANALYSIS_PATH,
    )
    expected_derivations = _expected_claim_derivations(context.system_by_id, context.scores, profile_winner_by_id)
    claim_kinds: set[str] = set()
    claim_ids: set[str] = set()
    for index, raw_claim in enumerate(claims):
        label = f"claims[{index}]"
        if not exact_keys(
            raw_claim,
            CLAIM_KEYS,
            failures,
            rule_id="related-work-claim-shape",
            label=label,
            path=ANALYSIS_PATH,
        ):
            continue
        kind = _admitted_claim_kind(label, raw_claim, claim_ids, expected_derivations, failures)
        if kind is None:
            continue
        claim_kinds.add(kind)
        if not isinstance(raw_claim["statement"], str):
            failures.append(
                PolicyFailure("related-work-claim-shape", f"{label}: statement must be text", ANALYSIS_PATH)
            )
            continue
        _validate_claim_evidence_gate(protocol, snapshot, analysis, raw_claim, label, failures)
        failures.extend(_claim_derivation_failures(label, raw_claim, kind, expected_derivations[kind], context))
    if not _REQUIRED_CLAIM_KINDS.issubset(claim_kinds):
        failures.append(
            PolicyFailure(
                "related-work-claim-coverage",
                f"claims must distinguish {sorted(_REQUIRED_CLAIM_KINDS)}",
                ANALYSIS_PATH,
            )
        )


def _admitted_claim_kind(
    label: str,
    raw_claim: Mapping[str, object],
    claim_ids: set[str],
    expected_derivations: Mapping[str, object],
    failures: list[PolicyFailure],
) -> str | None:
    claim_id = raw_claim["claim_id"]
    kind = raw_claim["kind"]
    if not valid_id(claim_id) or claim_id in claim_ids:
        failures.append(
            PolicyFailure(
                "related-work-claim-shape",
                f"{label}: claim_id must be unique and use the closed id grammar",
                ANALYSIS_PATH,
            )
        )
    else:
        claim_ids.add(claim_id)
    if not isinstance(kind, str) or kind not in expected_derivations:
        failures.append(
            PolicyFailure("related-work-claim-shape", f"{label}: unknown claim kind {kind!r}", ANALYSIS_PATH)
        )
        return None
    return kind


def _claim_derivation_failures(
    label: str,
    raw_claim: Mapping[str, object],
    kind: str,
    expected_derivation: Mapping[str, object],
    context: _AnalysisContext,
) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    raw_derivation = raw_claim["derivation"]
    expected_derivation_keys = CLAIM_DERIVATION_KEYS[kind]
    if not isinstance(raw_derivation, dict) or set(raw_derivation) != expected_derivation_keys:
        failures.append(
            PolicyFailure(
                "related-work-claim-derivation",
                f"{label}: derivation fields must exactly match {sorted(expected_derivation_keys)}",
                ANALYSIS_PATH,
            )
        )
    elif raw_derivation != expected_derivation:
        failures.append(
            PolicyFailure(
                "related-work-claim-derivation",
                f"{label}: derivation does not match recomputed observations and profiles",
                ANALYSIS_PATH,
            )
        )
    statement = raw_claim["statement"]
    if statement != _expected_claim_statement(kind, expected_derivation, context.system_by_id):
        failures.append(
            PolicyFailure(
                "related-work-claim-derivation",
                f"{label}: statement is not the canonical rendering of its recomputed derivation",
                ANALYSIS_PATH,
            )
        )
    expected_system_ids, expected_axis_ids = _claim_scope(kind, expected_derivation, context)
    if not _declared_ids_match(raw_claim["system_ids"], expected_system_ids) or not _declared_ids_match(
        raw_claim["axis_ids"], expected_axis_ids
    ):
        failures.append(
            PolicyFailure(
                "related-work-claim-derivation",
                f"{label}: declared systems and axes do not match the recomputed derivation",
                ANALYSIS_PATH,
            )
        )
    folded = statement.casefold()
    if "highest quality" in folded and "not supported" not in folded:
        failures.append(
            PolicyFailure(
                "related-work-claim-overreach", f"{label}: highest-quality claim is not supported", ANALYSIS_PATH
            )
        )
    return failures


def _claim_scope(
    kind: str, expected_derivation: Mapping[str, object], context: _AnalysisContext
) -> tuple[set[str], set[str]]:
    """Return the system and axis ids that a recomputed claim of ``kind`` covers."""
    if kind == "no-overall-winner":
        scope = (set(context.system_by_id), set(context.axis_ids))
    elif kind == "scope-qualified-breadth":
        scope = (set(expected_derivation["system_scores"]), {str(expected_derivation["axis_id"])})
    elif kind == "maturity-governance":
        comparisons = expected_derivation["comparisons"]
        scope = (
            {str(comparison[field]) for comparison in comparisons for field in ("left_system_id", "right_system_id")},
            {str(comparison["axis_id"]) for comparison in comparisons},
        )
    else:
        profile_winners = expected_derivation["profile_winners"]
        scope = ({str(system_id) for system_id in profile_winners.values()}, set(context.axis_ids))
    return scope


def _declared_ids_match(raw_ids: object, expected: set[str]) -> bool:
    """Return whether ``raw_ids`` is a duplicate-free list of strings equal to ``expected`` as a set."""
    return (
        isinstance(raw_ids, list)
        and all(isinstance(item, str) for item in raw_ids)
        and len(raw_ids) == len(set(raw_ids))
        and set(raw_ids) == expected
    )
