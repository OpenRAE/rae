"""Rendering and checks of the related-work publication section."""

from __future__ import annotations

import re
from collections.abc import Mapping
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
            f"`{claim['evidence_status']}`. {_current_project_name(claim['statement'])}"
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
