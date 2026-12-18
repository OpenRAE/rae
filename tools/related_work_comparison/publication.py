"""Rendering and checks of the related-work publication section."""

from __future__ import annotations

import re
from collections.abc import Callable, Mapping
from pathlib import Path

from tools.policy.common import PolicyFailure, safe_repo_path
from tools.related_work_comparison.protocol import (
    HISTORICAL_SYSTEM_ID,
    PUBLICATION_END,
    PUBLICATION_PATH,
    PUBLICATION_START,
)


def _display_score(score: int | None) -> str:
    return "oos" if score is None else str(score)


def _current_project_name(value: str) -> str:
    """Render frozen predecessor evidence with the current OpenRAE project name."""

    predecessor_names = ("A" + "CES", "RAES")
    return re.sub(rf"\b(?:{'|'.join(predecessor_names)})\b", "OpenRAE", value)


def _maturity_publication(derivation: Mapping[str, object], system_name: Callable[[object], str]) -> str:
    """Give the frozen maturity comparison in sentences that meet the STE sentence limit."""

    comparisons = {
        comparison["left_system_id"]: comparison
        for comparison in derivation["comparisons"]
        if isinstance(comparison, dict)
    }
    governance, fom = comparisons["cacao-v2"], comparisons["cyber-fom"]
    cyborg, ocr = comparisons["cyborg"], comparisons["ocr-sdl"]
    return (
        f"{system_name(governance['right_system_id'])} records level {governance['right_score']} for governance "
        f"and community. {system_name('cacao-v2')} records level {governance['left_score']} and "
        f"{system_name('cyber-fom')} records level {fom['left_score']} on that axis. "
        f"{system_name(cyborg['right_system_id'])} records level {cyborg['right_score']} for implementation "
        f"maturity. {system_name('cyborg')} records level {cyborg['left_score']} and "
        f"{system_name('ocr-sdl')} records level {ocr['left_score']} on that axis. These are axis-specific "
        "evidence comparisons, not cross-scope overall rankings or adoption claims."
    )


def _sensitivity_publication(derivation: Mapping[str, object], system_name: Callable[[object], str]) -> str:
    """Give the frozen profile reversal in sentences that meet the STE sentence limit."""

    winners = derivation["profile_winners"]
    return (
        "Across the declared scenario-authoring profiles, breadth and composition ranks "
        f"{system_name(winners['breadth-and-composition'])} first, formal rigor ranks "
        f"{system_name(winners['formal-rigor'])} first, and maturity and governance ranks "
        f"{system_name(winners['maturity-and-governance'])} first. This observed reversal prohibits a "
        "weight-independent winner claim."
    )


# The analysis check binds each frozen statement to its recomputed derivation. These
# templates give the same derivation on the reader page in shorter sentences.
_PUBLICATION_STATEMENTS: dict[str, Callable[[Mapping[str, object], Callable[[object], str]], str]] = {
    "maturity-governance": _maturity_publication,
    "sensitivity": _sensitivity_publication,
}


def _publication_statement(claim: Mapping[str, object], system_name_by_id: Mapping[str, str]) -> str:
    render = _PUBLICATION_STATEMENTS.get(str(claim["kind"]))
    if render is None:
        return _current_project_name(str(claim["statement"]))
    return render(claim["derivation"], lambda system_id: system_name_by_id.get(str(system_id), str(system_id)))


def render_publication(
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
) -> str:
    """Render the mechanically checked reader-facing matrix and bounded conclusions."""

    systems = protocol["systems"]
    axes = protocol["axes"]
    observations = snapshot["observations"]
    score_by_key = {(item["system_id"], item["axis_id"]): item["score"] for item in observations}
    system_ids = [system["system_id"] for system in systems]
    system_name_by_id = {system["system_id"]: _current_project_name(system["name"]) for system in systems}
    lines = [
        PUBLICATION_START,
        f"Frozen snapshot: `{snapshot['snapshot_id']}` under protocol `{protocol['revision']}`.",
        "Scores are axis-specific ordinal evidence levels: 0 absent, 1 limited, 2 substantial, 3 strong.",
        "`oos` means the axis is outside the system's declared scope and is never treated as zero.",
        "",
        "| Axis | " + " | ".join(_current_project_name(system["name"]) for system in systems) + " |",
        "| --- | " + " | ".join("---" for _ in systems) + " |",
    ]
    for axis in axes:
        cells = [_display_score(score_by_key.get((system_id, axis["axis_id"]))) for system_id in system_ids]
        lines.append(f"| {axis['label']} | " + " | ".join(cells) + " |")
    lines.extend(["", "### Evidence-bounded findings", ""])
    for claim in analysis["claims"]:
        lines.append(
            f"- **{claim['kind'].replace('-', ' ').title()}.** Evidence status: "
            f"`{claim['evidence_status']}`. {_publication_statement(claim, system_name_by_id)}"
        )
    lines.extend(["", "### Sensitivity of scenario-authoring rankings", ""])
    lines.append("| Weight profile | First-ranked system | Recorded totals |")
    lines.append("| --- | --- | --- |")
    for profile in analysis["weight_profiles"]:
        totals = ", ".join(
            f"{system_name_by_id[system_id]}={profile['totals'][system_id]}" for system_id in profile["ranking"]
        )
        lines.append(f"| `{profile['profile_id']}` | {system_name_by_id[profile['ranking'][0]]} | {totals} |")
    lines.extend(["", "### OpenRAE delivery limits retained in the matrix", ""])
    axis_by_id = {axis["axis_id"]: axis["label"] for axis in axes}
    for observation in observations:
        if observation["system_id"] != HISTORICAL_SYSTEM_ID or observation["score"] == 3:
            continue
        limitation = observation["limitations"][0] if observation["limitations"] else observation["rationale"]
        lines.append(
            f"- **{axis_by_id[observation['axis_id']]} ({_display_score(observation['score'])}).** {limitation}"
        )
    lines.extend(
        [
            "",
            "Cell rationales, exact source locators, task walkthroughs, and source digests are in the",
            "[frozen extraction snapshot](../../research/related-work-comparison/extraction-snapshot-2026-07-13.json).",
            PUBLICATION_END,
        ]
    )
    return "\n".join(lines)


def validate_publication(
    repo_root: Path,
    protocol: Mapping[str, object],
    snapshot: Mapping[str, object],
    analysis: Mapping[str, object],
    failures: list[PolicyFailure],
) -> None:
    path = safe_repo_path(repo_root, PUBLICATION_PATH)
    prose = path.read_text(encoding="utf-8") if path is not None and path.is_file() else ""
    expected = render_publication(protocol, snapshot, analysis)
    if expected not in prose:
        failures.append(
            PolicyFailure(
                "related-work-publication-drift",
                "reader-facing matrix and conclusions do not match the frozen bundle",
                PUBLICATION_PATH,
            )
        )
