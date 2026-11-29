#!/usr/bin/env python3
"""Structural gate for the ASR-517 normative-artifact authority boundary.

ADR-009 ("Normative Artifact Authority and Repository Structure") decides
where ecosystem authority lives: normative prose under ``specs/``, published
JSON Schemas under ``contracts/schemas/``, conformance fixtures under
``contracts/fixtures/``, capability profiles under ``contracts/profiles/``,
and concept-authority artifacts under ``contracts/concept-authority/``.
Reference implementations consume those artifacts; they do not define them.

ASR-517 says the ecosystem **shall** define this authority boundary
explicitly. The canonical machine-readable surface lives in
``specs/authority/authority-boundary.yaml`` (per ADR-009, normative prose
lives under ``specs/``); this checker pins the YAML's structural invariants
and guards against drift between the YAML, ADR-009, ``contracts/README.md``,
and ``specs/README.md``. Failures use ``tools.policy.common.PolicyFailure``
and the CLI honours ``--json`` and the shared
``tools/policy/exceptions.yaml`` waiver mechanism, matching the other
policy gates (``check_repo_policy.py``, ``check_requirement_governance.py``,
``check_semantic_coverage.py``, ``check_assurance_policy.py``).
"""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
from collections.abc import Iterable
from pathlib import Path

import yaml
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.authority_boundary.drift import check_adr_drift, check_readme_drift
from tools.authority_boundary.manifest import (
    ADR_AUTHORITY_RELATIVE_PATH,
    ADR_REFS,
    ADR_SEAM_REF,
    ADR_SOURCE_REF,
    AUTHORITY_BOUNDARY_RELATIVE_PATH,
    CANONICAL_ARTIFACT_FAMILY_BINDING,
    CANONICAL_AUTHORITY_ROOT_IDS,
    CANONICAL_LEGACY_TOP_LEVEL_DIRS,
    CANONICAL_NON_NORMATIVE_ROOT_IDS,
    CONTRACTS_README_RELATIVE_PATH,
    POLICY_VALUE,
    REQUIREMENT_REF,
    SPECS_README_RELATIVE_PATH,
    check_authority_roots,
    check_non_normative_roots,
    check_normative_artifact_families,
    check_refs,
    check_schema_authority_block,
    check_top_level_fields,
)
from tools.authority_boundary.tree import (
    check_legacy_dirs_absent,
    check_publication_manifest_present,
    check_root_categorisation_overlap,
    check_root_exists,
    check_schemas_outside_normative_root,
    check_unclassified_top_level,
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
from tools.policy.record_shape import string_list

__all__ = (
    "ADR_AUTHORITY_RELATIVE_PATH",
    "ADR_REFS",
    "ADR_SEAM_REF",
    "ADR_SOURCE_REF",
    "AUTHORITY_BOUNDARY_RELATIVE_PATH",
    "CANONICAL_ARTIFACT_FAMILY_BINDING",
    "CANONICAL_AUTHORITY_ROOT_IDS",
    "CANONICAL_LEGACY_TOP_LEVEL_DIRS",
    "CANONICAL_NON_NORMATIVE_ROOT_IDS",
    "CONTRACTS_README_RELATIVE_PATH",
    "POLICY_VALUE",
    "REQUIREMENT_REF",
    "SPECS_README_RELATIVE_PATH",
    "evaluate_authority_boundary",
    "main",
    "parse_args",
)


def evaluate_authority_boundary(repo_root: Path) -> list[PolicyFailure]:
    """Return the list of structural failures for the ASR-517 authority boundary
    (empty list = OK)."""
    policy_path = repo_root / AUTHORITY_BOUNDARY_RELATIVE_PATH
    if not policy_path.is_file():
        return [
            PolicyFailure(
                "authority-boundary-missing",
                f"authority boundary policy not found: {AUTHORITY_BOUNDARY_RELATIVE_PATH}",
                AUTHORITY_BOUNDARY_RELATIVE_PATH,
            )
        ]

    try:
        raw = yaml.safe_load(policy_path.read_text(encoding="utf-8"))
    except yaml.YAMLError as exc:
        return [
            PolicyFailure(
                "authority-boundary-parse",
                f"failed to parse {AUTHORITY_BOUNDARY_RELATIVE_PATH}: {exc}",
                AUTHORITY_BOUNDARY_RELATIVE_PATH,
            )
        ]
    except YAML_CONTENT_FAILURES:
        return [
            PolicyFailure(
                "authority-boundary-parse",
                f"failed to parse {AUTHORITY_BOUNDARY_RELATIVE_PATH}",
                AUTHORITY_BOUNDARY_RELATIVE_PATH,
            )
        ]

    if not isinstance(raw, dict):
        return [
            PolicyFailure(
                "authority-boundary-shape",
                f"{AUTHORITY_BOUNDARY_RELATIVE_PATH} must be a YAML mapping at the top level",
                AUTHORITY_BOUNDARY_RELATIVE_PATH,
            )
        ]

    failures: list[PolicyFailure] = []
    failures.extend(check_top_level_fields(raw, AUTHORITY_BOUNDARY_RELATIVE_PATH))
    failures.extend(check_refs(raw, AUTHORITY_BOUNDARY_RELATIVE_PATH))

    authority_roots, authority_failures = check_authority_roots(raw, AUTHORITY_BOUNDARY_RELATIVE_PATH)
    failures.extend(authority_failures)
    non_normative_roots, non_normative_failures = check_non_normative_roots(raw, AUTHORITY_BOUNDARY_RELATIVE_PATH)
    failures.extend(non_normative_failures)
    failures.extend(check_schema_authority_block(raw, AUTHORITY_BOUNDARY_RELATIVE_PATH))
    failures.extend(
        check_normative_artifact_families(
            repo_root,
            raw,
            authority_roots,
            non_normative_roots,
            AUTHORITY_BOUNDARY_RELATIVE_PATH,
        )
    )

    legacy_dirs = string_list(raw.get("legacy_top_level_dirs")) or []
    # The YAML's legacy list must be a superset of the canonical floor that
    # ADR-009 transitioned out. Without this check, a contributor could
    # silently drop `schemas` from `legacy_top_level_dirs` to allow it back
    # as a non-normative bucket and slip past the gate.
    missing_legacy = set(CANONICAL_LEGACY_TOP_LEVEL_DIRS) - set(legacy_dirs)
    if missing_legacy:
        failures.append(
            PolicyFailure(
                "authority-boundary-legacy-floor",
                (
                    f"legacy_top_level_dirs must include the ADR-009 floor "
                    f"{list(CANONICAL_LEGACY_TOP_LEVEL_DIRS)}; missing {sorted(missing_legacy)}"
                ),
                AUTHORITY_BOUNDARY_RELATIVE_PATH,
            )
        )

    # Reject any root that is classified into more than one category before
    # the existence and unclassified-top-level checks run — overlapping
    # classification is a YAML-level error, independent of disk state.
    failures.extend(check_root_categorisation_overlap(authority_roots, non_normative_roots, legacy_dirs))

    failures.extend(check_root_exists(repo_root, authority_roots, non_normative_roots))
    failures.extend(check_legacy_dirs_absent(repo_root, legacy_dirs))
    failures.extend(check_unclassified_top_level(repo_root, authority_roots, non_normative_roots, legacy_dirs))

    schema_block = raw.get("schema_authority")
    suffixes = (
        string_list(schema_block.get("forbidden_schema_filename_suffixes")) if isinstance(schema_block, dict) else None
    )
    forbidden_roots = (
        string_list(schema_block.get("forbidden_authority_roots")) if isinstance(schema_block, dict) else None
    )
    if suffixes and forbidden_roots:
        failures.extend(check_schemas_outside_normative_root(repo_root, suffixes, forbidden_roots))

    failures.extend(check_publication_manifest_present(repo_root))

    failures.extend(check_adr_drift(repo_root, authority_roots))
    failures.extend(
        check_readme_drift(
            repo_root,
            CONTRACTS_README_RELATIVE_PATH,
            "authority-boundary-contracts-readme-missing",
            "authority-boundary-contracts-readme-drift",
        )
    )
    failures.extend(
        check_readme_drift(
            repo_root,
            SPECS_README_RELATIVE_PATH,
            "authority-boundary-specs-readme-missing",
            "authority-boundary-specs-readme-drift",
        )
    )

    return failures


def parse_args(argv: Iterable[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Validate the ASR-517 normative-artifact authority boundary (ADR-009 / ADR-019)."
    )
    add_repo_root_option(parser, REPO_ROOT)
    add_json_option(parser)
    return parse(parser, argv)


def main(argv: Iterable[str] | None = None) -> int:
    args = parse_args(argv)
    failures = evaluate_authority_boundary(args.repo_root)
    return run_failure_check(
        lambda: apply_repository_waivers(failures, args.repo_root, optional=True),
        label="authority-boundary",
        as_json=args.json,
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
