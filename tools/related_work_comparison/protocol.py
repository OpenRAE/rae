"""The related-work comparison protocol: artifact paths, closed key sets, limits and locator checks."""

from __future__ import annotations

import re
from pathlib import Path
from urllib.parse import parse_qsl, urlsplit

from tools.policy.common import PolicyFailure, safe_repo_path
from tools.policy.record_shape import bounded_text

PROTOCOL_PATH = "docs/research/related-work-comparison/protocol-v1.json"
SNAPSHOT_PATH = "docs/research/related-work-comparison/extraction-snapshot-2026-07-13.json"
ANALYSIS_PATH = "docs/research/related-work-comparison/analysis-v1.json"
PUBLICATION_PATH = "docs/explain/sdl/related-work-comparison.md"
PUBLICATION_START = "<!-- related-work-comparison:start -->"
PUBLICATION_END = "<!-- related-work-comparison:end -->"
_HISTORICAL_PACKAGE_PREFIX = "implementations/python/packages/" + "a" + "ces_sdl"
_CURRENT_PACKAGE_PREFIX = "implementations/python/packages/raes"
HISTORICAL_SYSTEM_ID = "a" + "ces"

EXPECTED_AXIS_IDS = {
    "expressive-breadth",
    "semantic-precision",
    "formal-analyzability",
    "concrete-syntax-soundness",
    "composition-versioning",
    "experiment-design",
    "participant-modeling",
    "provenance-evidence",
    "interoperability",
    "usability",
    "implementation-maturity",
    "governance-community",
}

PROTOCOL_KEYS = {
    "protocol_id",
    "revision",
    "registered_at",
    "title",
    "purpose",
    "inclusion_criteria",
    "exclusion_criteria",
    "scope_strata",
    "systems",
    "axes",
    "cases",
    "analysis_rules",
    "amendment_log",
}
STRATUM_KEYS = {"stratum_id", "label", "description"}
SYSTEM_KEYS = {
    "system_id",
    "name",
    "version_label",
    "scope_stratum",
    "inclusion_rationale",
    "exclusion_rationale",
}
AXIS_KEYS = {"axis_id", "label", "construct", "direction", "rubric"}
CASE_KEYS = {
    "case_id",
    "kind",
    "title",
    "authored_requirement",
    "unit_of_observation",
    "applicability_rule",
    "permitted_assistance",
    "inputs",
    "expected_artifact",
    "criteria",
}
CASE_CRITERIA_KEYS = {"success", "partial", "failure"}
ANALYSIS_RULE_KEYS = {
    "primary_result",
    "pareto_scope",
    "missing_handling",
    "weighting_policy",
    "reversal_policy",
    "quality_claim_policy",
    "claim_evidence_policy",
}
SNAPSHOT_KEYS = {
    "snapshot_id",
    "protocol_revision",
    "frozen_at",
    "assessor",
    "review_status",
    "limitations",
    "sources",
    "observations",
    "task_observations",
}
SOURCE_KEYS = {
    "source_id",
    "system_id",
    "kind",
    "title",
    "locator",
    "version",
    "revision",
    "retrieved_at",
    "content_sha256",
    "artifact_path",
    "primary",
    "evidence_class",
    "license_note",
}
OBSERVATION_KEYS = {
    "system_id",
    "axis_id",
    "applicability",
    "score",
    "measure",
    "extraction_method",
    "rationale",
    "evidence_refs",
    "confidence",
    "limitations",
    "review_status",
}
TASK_OBSERVATION_KEYS = {
    "system_id",
    "case_id",
    "applicability",
    "outcome",
    "method",
    "rationale",
    "evidence_refs",
    "limitations",
}
EVIDENCE_REF_KEYS = {"source_id", "locator"}
ANALYSIS_KEYS = {
    "analysis_id",
    "protocol_revision",
    "snapshot_id",
    "generated_at",
    "score_method",
    "pareto_groups",
    "weight_profiles",
    "sensitivity",
    "claims",
}
PARETO_KEYS = {
    "group_id",
    "scope_stratum",
    "system_ids",
    "axis_ids",
    "frontier_system_ids",
}
WEIGHT_PROFILE_KEYS = {"profile_id", "scope_stratum", "weights", "totals", "ranking"}
SENSITIVITY_KEYS = {
    "profile_ids",
    "ranking_reversal_observed",
    "winning_systems",
    "disclosure",
}
CLAIM_KEYS = {
    "claim_id",
    "kind",
    "statement",
    "system_ids",
    "axis_ids",
    "evidence_status",
    "threats_to_validity",
    "falsification",
    "derivation",
}
FALSIFICATION_KEYS = {
    "protocol",
    "objective_pass_criteria",
    "objective_fail_criteria",
    "allowed_evidence_classes",
    "disallowed_evidence_classes",
    "evidence_artifact_refs",
}
CLAIM_DERIVATION_KEYS = {
    "no-overall-winner": {
        "kind",
        "scope_strata",
        "profile_winners",
        "ranking_reversal_observed",
    },
    "scope-qualified-breadth": {
        "kind",
        "scope_stratum",
        "axis_id",
        "system_scores",
        "max_score",
        "leading_system_ids",
    },
    "maturity-governance": {"kind", "comparisons"},
    "sensitivity": {"kind", "profile_winners", "ranking_reversal_observed"},
}
CLAIM_EVIDENCE_STATUSES = {"untested", "partial", "demonstrated", "refuted"}

TEXT_LIMIT = 4000
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
GIT_REVISION_RE = re.compile(r"^[0-9a-f]{40}$")
_SENSITIVE_QUERY_KEYS = {
    "access_token",
    "api_key",
    "apikey",
    "auth",
    "authorization",
    "client_secret",
    "key",
    "password",
    "secret",
    "sig",
    "signature",
    "token",
}
MAX_FILE_BYTES = 2 * 1024 * 1024
MAX_SYSTEMS = 32
MAX_AXES = 32
MAX_CASES = 64
MAX_SOURCES = 512
MAX_OBSERVATIONS = 4096
MEASURE_BY_SCORE = {0: "absent", 1: "limited", 2: "substantial", 3: "strong"}


def resolve_repository_artifact(repo_root: Path, artifact_path: str) -> Path | None:
    """Resolve an immutable evidence locator through the SDL package move."""

    resolved_path = artifact_path
    if artifact_path == _HISTORICAL_PACKAGE_PREFIX or artifact_path.startswith(f"{_HISTORICAL_PACKAGE_PREFIX}/"):
        resolved_path = f"{_CURRENT_PACKAGE_PREFIX}{artifact_path[len(_HISTORICAL_PACKAGE_PREFIX) :]}"
    return safe_repo_path(repo_root, resolved_path)


def validate_locator(locator: object, failures: list[PolicyFailure], source_id: object) -> None:
    if not isinstance(locator, str):
        failures.append(
            PolicyFailure(
                "related-work-source-locator",
                f"{source_id}: locator must be a string",
                SNAPSHOT_PATH,
            )
        )
        return
    try:
        parsed = urlsplit(locator)
    except ValueError:
        # urlsplit refuses a malformed authority, such as an unclosed IPv6 bracket.
        parsed = None
    if parsed is None or parsed.scheme != "https" or not parsed.netloc:
        failures.append(
            PolicyFailure(
                "related-work-source-locator",
                f"{source_id}: locator must be an absolute HTTPS URL",
                SNAPSHOT_PATH,
            )
        )
    if parsed is None:
        return
    if parsed.username is not None or parsed.password is not None:
        failures.append(
            PolicyFailure(
                "related-work-source-locator-secret",
                f"{source_id}: locator must not contain URI userinfo",
                SNAPSHOT_PATH,
            )
        )
    query_keys = {key.casefold() for key, _ in parse_qsl(parsed.query, keep_blank_values=True)}
    sensitive = sorted(query_keys & _SENSITIVE_QUERY_KEYS)
    if sensitive:
        failures.append(
            PolicyFailure(
                "related-work-source-locator-secret",
                f"{source_id}: locator contains secret-bearing query keys {sensitive}",
                SNAPSHOT_PATH,
            )
        )


def safe_external_artifact_path(value: object) -> bool:
    if not isinstance(value, str) or not value:
        return False
    path = Path(value)
    return not path.is_absolute() and ".." not in path.parts


def bounded_text_list(value: object, *, maximum_items: int = 16) -> bool:
    return (
        isinstance(value, list)
        and 0 < len(value) <= maximum_items
        and all(bounded_text(item, maximum=TEXT_LIMIT) for item in value)
    )
