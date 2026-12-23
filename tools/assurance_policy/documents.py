"""Checks that the coding standards and the formal overview stay consistent with the policy."""

from __future__ import annotations

from pathlib import Path

from tools.assurance_policy.levels import ARTIFACT_DOC_KEYWORDS, fail
from tools.policy.common import PolicyFailure


def check_artifact_keyword_drift(
    repo_root: Path,
    doc_rel: str,
    drift_rule_id: str,
    required_artifacts: set[str],
) -> list[PolicyFailure]:
    """Verify each YAML-required artifact has at least one keyword variant in the doc.

    Applied only to MUTABLE downstream docs. ADR-007 is exempt because it is
    immutable; that boundary is the same one `baseline_drift_targets` enforces.
    A slug without keywords passes: the keyword map is the contributor-facing
    surface, and new slugs are added alongside the YAML edit. The match is
    case-insensitive, so the keyword "invariant" matches "Invariants" and
    "INVARIANT LIST".
    """
    doc_path = repo_root / doc_rel
    # `check_doc_drift` already reports a missing document.
    if not doc_path.is_file():
        return []
    text = doc_path.read_text(encoding="utf-8").lower()
    missing_slugs = [
        slug
        for slug in sorted(required_artifacts)
        if ARTIFACT_DOC_KEYWORDS.get(slug)
        and not any(keyword.lower() in text for keyword in ARTIFACT_DOC_KEYWORDS[slug])
    ]
    if not missing_slugs:
        return []
    return [
        fail(
            drift_rule_id,
            f"{doc_rel} no longer mentions every required artifact; missing keywords for: {missing_slugs}",
            doc_rel,
        )
    ]


def check_doc_drift(
    repo_root: Path,
    doc_rel: str,
    missing_rule_id: str,
    drift_rule_id: str,
    targets: list[tuple[str, str]],
) -> list[PolicyFailure]:
    doc_path = repo_root / doc_rel
    if not doc_path.is_file():
        return [fail(missing_rule_id, f"{doc_rel} is missing — the policy references it", doc_rel)]
    text = doc_path.read_text(encoding="utf-8")
    normalized = " ".join(text.split())
    missing_ids = [level_id for level_id, _name in targets if level_id not in text]
    missing_names = [name for _id, name in targets if name and " ".join(name.split()) not in normalized]
    unpaired = [(level_id, name) for level_id, name in targets if _unpaired(text, normalized, level_id, name)]
    failures: list[PolicyFailure] = []
    if missing_ids:
        failures.append(
            fail(
                drift_rule_id,
                f"{doc_rel} no longer mentions every canonical level id; missing: {missing_ids}",
                doc_rel,
            )
        )
    if missing_names:
        failures.append(
            fail(
                drift_rule_id,
                f"{doc_rel} no longer mentions every canonical level name; missing: {missing_names}",
                doc_rel,
            )
        )
    if unpaired:
        rendered = ", ".join(f"{lid}↔{name!r}" for lid, name in unpaired)
        failures.append(
            fail(
                drift_rule_id,
                f"{doc_rel} mentions every canonical id and name, but at least one (id, name) pair is "
                f"not co-located within a 200-character window — likely id/name drift: {rendered}",
                doc_rel,
            )
        )
    return failures


def _unpaired(text: str, normalized: str, level_id: str, level_name: str) -> bool:
    """Return whether a mentioned id and its mentioned name never sit together.

    The id and its canonical name must co-occur within a narrow window somewhere
    in the doc, so it is not enough that the doc mentions every id AND every name
    -- they must be bound together. This catches the exact "FM2 | Dynamic Semantic
    Rules" drift mode where the wrong name is paired with the right id.
    Well-formed bindings sit within ~10 chars ("### FM2 Semantic Graph /
    Constraint", "FM2 (Semantic Graph / Constraint)"); a Markdown table that
    mis-pairs across adjacent rows leaves ~50+ chars between the id and the
    wrong-row name.
    """
    canonical_name = " ".join(level_name.split()) if level_name else ""
    return bool(
        canonical_name
        and level_id in text
        and canonical_name in normalized
        and not _id_name_paired(normalized, level_id, canonical_name)
    )


def _id_name_paired(normalized_text: str, level_id: str, level_name: str, window: int = 40) -> bool:
    """Return True if `level_id` and `level_name` co-occur within `window` chars in `normalized_text`."""
    start = 0
    while True:
        idx = normalized_text.find(level_id, start)
        if idx == -1:
            return False
        window_start = max(0, idx - window)
        window_end = idx + len(level_id) + window
        if level_name in normalized_text[window_start:window_end]:
            return True
        start = idx + 1
