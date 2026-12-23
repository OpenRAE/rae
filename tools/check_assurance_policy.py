#!/usr/bin/env python3
"""Structural gate for the ASR-505 classification-based assurance policy.

ADR-007 ("Lightweight Formal Methods Policy") and the contributor-facing
``docs/explain/reference/coding-standards.md`` define the FM0/FM1/FM2/FM3
ladder. ASR-505 says the ecosystem shall *define* a classification-based
assurance policy that maps structural, semantic, graph, and stateful changes to
proportionate verification artifacts. The canonical mapping lives in
``specs/formal/assurance-policy.yaml`` -- one machine-readable artifact under
the normative ``specs/`` tree (per ADR-009) that every downstream doc and tool
references.

This checker pins the YAML's structural invariants and guards against drift
between the YAML and the three docs that name the levels (the immutable
ADR-007, the contributor-facing coding standards, and the formal-specs
overview). Failures use ``tools.policy.common.PolicyFailure`` and the CLI honours
``--json`` and the shared ``tools/policy/exceptions.yaml`` waiver mechanism,
matching the other policy gates (``check_repo_policy.py``,
``check_requirement_governance.py``, ``check_semantic_coverage.py``).
"""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
from collections.abc import Iterable
from pathlib import Path
from typing import Any

import yaml
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.assurance_policy.classification import (
    check_adr_template_classification,
    check_fm_classification_ledger,
    check_new_adr_classifications,
)
from tools.assurance_policy.documents import check_artifact_keyword_drift, check_doc_drift
from tools.assurance_policy.fulfillment import check_assurance_fulfillment
from tools.assurance_policy.levels import (
    ADR_CLASSIFICATION_REQUIRED_FROM,
    ADR_POLICY_RELATIVE_PATH,
    ADR_REF,
    ADR_REFS,
    ADR_TEMPLATE_RELATIVE_PATH,
    ASSURANCE_FULFILLMENT_RELATIVE_PATH,
    ASSURANCE_POLICY_RELATIVE_PATH,
    CANONICAL_LEVEL_IDS,
    CODING_STANDARDS_RELATIVE_PATH,
    FM_CLASSIFICATION_LEDGER_RELATIVE_PATH,
    FORMAL_OVERVIEW_RELATIVE_PATH,
    REQUIRED_CHANGE_CATEGORIES,
    REQUIREMENT_REF,
    baseline_drift_targets,
    check_levels,
    check_refs,
    check_top_level_fields,
    drift_targets,
    fail,
    policy_level_ids,
    required_artifact_union,
)
from tools.policy.checker_cli import (
    add_json_option,
    add_repo_root_option,
    apply_repository_waivers,
    parse,
    run_failure_check,
)
from tools.policy.common import (
    YAML_CONTENT_FAILURES,
    PolicyFailure,
)

__all__ = (
    "ADR_CLASSIFICATION_REQUIRED_FROM",
    "ADR_POLICY_RELATIVE_PATH",
    "ADR_REF",
    "ADR_REFS",
    "ADR_TEMPLATE_RELATIVE_PATH",
    "ASSURANCE_FULFILLMENT_RELATIVE_PATH",
    "ASSURANCE_POLICY_RELATIVE_PATH",
    "CANONICAL_LEVEL_IDS",
    "CODING_STANDARDS_RELATIVE_PATH",
    "FM_CLASSIFICATION_LEDGER_RELATIVE_PATH",
    "FORMAL_OVERVIEW_RELATIVE_PATH",
    "REQUIRED_CHANGE_CATEGORIES",
    "REQUIREMENT_REF",
    "evaluate_assurance_policy",
    "main",
    "parse_args",
)


def evaluate_assurance_policy(repo_root: Path) -> list[PolicyFailure]:
    """Return the list of structural failures for the ASR-505 assurance policy (empty = OK)."""
    policy_path = repo_root / ASSURANCE_POLICY_RELATIVE_PATH
    if not policy_path.is_file():
        return [
            fail(
                "assurance-policy-missing",
                f"assurance policy not found: {ASSURANCE_POLICY_RELATIVE_PATH}",
                ASSURANCE_POLICY_RELATIVE_PATH,
            )
        ]

    try:
        raw = yaml.safe_load(policy_path.read_text(encoding="utf-8"))
    except yaml.YAMLError as exc:
        return [
            fail(
                "assurance-policy-parse",
                f"failed to parse {ASSURANCE_POLICY_RELATIVE_PATH}: {exc}",
                ASSURANCE_POLICY_RELATIVE_PATH,
            )
        ]
    except YAML_CONTENT_FAILURES:
        return [
            fail(
                "assurance-policy-parse",
                f"failed to parse {ASSURANCE_POLICY_RELATIVE_PATH}",
                ASSURANCE_POLICY_RELATIVE_PATH,
            )
        ]

    if not isinstance(raw, dict):
        return [
            fail(
                "assurance-policy-shape",
                f"{ASSURANCE_POLICY_RELATIVE_PATH} must be a YAML mapping at the top level",
                ASSURANCE_POLICY_RELATIVE_PATH,
            )
        ]

    failures: list[PolicyFailure] = []
    failures.extend(check_top_level_fields(raw, ASSURANCE_POLICY_RELATIVE_PATH))
    failures.extend(check_refs(raw, ASSURANCE_POLICY_RELATIVE_PATH))

    raw_levels = raw.get("levels")
    levels: list[Any] = raw_levels if isinstance(raw_levels, list) else []
    # _check_levels runs even when levels is empty or missing, so the
    # missing-canonical-level failures fire instead of getting silently
    # skipped.
    failures.extend(check_levels(levels, ASSURANCE_POLICY_RELATIVE_PATH))

    # ADR-007 is IMMUTABLE per the ADR README; it must mention the baseline
    # FM0..FM3 ladder it codifies, and nothing more. Future FM4+ levels flow
    # through to the mutable docs only.
    baseline_targets = baseline_drift_targets(levels)
    extended_targets = drift_targets(levels) if levels else baseline_targets
    if not extended_targets or not any(name for _id, name in extended_targets):
        extended_targets = baseline_targets

    failures.extend(
        check_doc_drift(
            repo_root,
            ADR_POLICY_RELATIVE_PATH,
            "assurance-policy-adr-missing",
            "assurance-policy-adr-drift",
            baseline_targets,
        )
    )
    failures.extend(
        check_doc_drift(
            repo_root,
            CODING_STANDARDS_RELATIVE_PATH,
            "assurance-policy-coding-standards-missing",
            "assurance-policy-coding-standards-drift",
            extended_targets,
        )
    )
    failures.extend(
        check_doc_drift(
            repo_root,
            FORMAL_OVERVIEW_RELATIVE_PATH,
            "assurance-policy-formal-overview-missing",
            "assurance-policy-formal-overview-drift",
            extended_targets,
        )
    )

    # Artifact-keyword drift -- applies only to MUTABLE docs. A doc that drops
    # mention of an artifact category that the YAML still requires fails the
    # gate; readers cannot be told a stale story.
    required_artifacts = required_artifact_union(levels)
    failures.extend(
        check_artifact_keyword_drift(
            repo_root,
            CODING_STANDARDS_RELATIVE_PATH,
            "assurance-policy-coding-standards-drift",
            required_artifacts,
        )
    )
    failures.extend(
        check_artifact_keyword_drift(
            repo_root,
            FORMAL_OVERVIEW_RELATIVE_PATH,
            "assurance-policy-formal-overview-drift",
            required_artifacts,
        )
    )

    failures.extend(check_adr_template_classification(repo_root))
    failures.extend(check_new_adr_classifications(repo_root, policy_level_ids(levels)))
    failures.extend(check_fm_classification_ledger(repo_root, levels))
    failures.extend(check_assurance_fulfillment(repo_root, levels))

    return failures


def parse_args(argv: Iterable[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Validate the ASR-505 classification-based assurance policy (ADR-007 / ADR-018)."
    )
    add_repo_root_option(parser, REPO_ROOT)
    add_json_option(parser)
    return parse(parser, argv)


def main(argv: Iterable[str] | None = None) -> int:
    args = parse_args(argv)
    failures = evaluate_assurance_policy(args.repo_root)
    return run_failure_check(
        lambda: apply_repository_waivers(failures, args.repo_root, optional=True),
        label="assurance-policy",
        as_json=args.json,
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
