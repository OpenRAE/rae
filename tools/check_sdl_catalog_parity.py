#!/usr/bin/env python3
# ruff: noqa: E402, I001
"""Prove that the normative SDL catalogs cover the live language surface.

The published schema and normative prose remain independently governed
authorities. This read-only check compares both with the reference
implementation registries so drift is reported instead of silently generated
away. The comparison tables and check implementations live in the
``tools/sdl_catalog_parity`` support package; this entry point wires them to
the repository authorities and keeps the import surface the test suite and
nox lanes rely on.
"""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import json
from pathlib import Path

import yaml

from raes_contracts.errors import InvalidInputError
from raes_contracts.operational_logging import run_application

from tools.policy.checker_cli import add_json_option, add_repo_root_option, parse, run_failure_check
from tools.policy.common import (
    PolicyFailure,
    apply_exceptions,
    load_exceptions,
)
from tools.sdl_catalog_parity import (
    check_phase_members,
    check_references,
    check_runtime,
    check_top_level,
)
from tools.sdl_catalog_parity import (
    check_diagnostic_normative_layer,
    check_internal_links,
)
from tools.sdl_catalog_parity import failure
from tools.sdl_catalog_parity import (
    DIAGNOSTICS_PATH,
    DOCUMENT_MODEL_PATH,
    PHASES_PATH,
    REFERENCES_PATH,
    RUNTIME_PATH,
    SCHEMA_PATH,
    SECTIONS_PATH,
    VARIABLES_PATH,
)
from tools.sdl_catalog_parity import (
    CatalogParseError,
    parse_reference_catalog,
    parse_top_level_catalog,
)
from tools import REPO_ROOT

__all__ = [
    "CatalogParseError",
    "evaluate_sdl_catalog_parity",
    "main",
    "parse_args",
    "parse_reference_catalog",
    "parse_top_level_catalog",
]


def evaluate_sdl_catalog_parity(repo_root: Path) -> list[PolicyFailure]:
    """Return deterministic parity failures for the normative SDL catalogs."""
    prose_paths = (
        SECTIONS_PATH,
        REFERENCES_PATH,
        RUNTIME_PATH,
        DOCUMENT_MODEL_PATH,
        VARIABLES_PATH,
        DIAGNOSTICS_PATH,
        PHASES_PATH,
    )
    required_paths = (*prose_paths, SCHEMA_PATH)
    missing = [relative for relative in required_paths if not (repo_root / relative).is_file()]
    if missing:
        return [
            failure(
                "sdl-catalog-missing",
                f"required catalog authority is missing: {relative}",
                relative,
            )
            for relative in missing
        ]
    try:
        schema = json.loads((repo_root / SCHEMA_PATH).read_text(encoding="utf-8"))
    except (OSError, ValueError, RecursionError) as exc:
        # Another ValueError means the schema is not UTF-8 or has an integer beyond the interpreter digit
        # limit; RecursionError means it nests beyond the decoder. Neither message names the location.
        reported = isinstance(exc, (OSError, json.JSONDecodeError))
        detail = str(exc) if reported else "schema is not UTF-8 JSON within the decoder limits"
        return [failure("sdl-catalog-schema-parse", detail, SCHEMA_PATH)]
    sections_text = (repo_root / SECTIONS_PATH).read_text(encoding="utf-8")
    top_failures, top_rows = check_top_level(sections_text, schema)
    failures = list(top_failures)
    failures.extend(
        check_references(
            (repo_root / REFERENCES_PATH).read_text(encoding="utf-8"),
            top_rows,
            repo_root,
        )
    )
    failures.extend(check_runtime((repo_root / RUNTIME_PATH).read_text(encoding="utf-8")))
    failures.extend(check_phase_members((repo_root / PHASES_PATH).read_text(encoding="utf-8")))
    failures.extend(check_diagnostic_normative_layer((repo_root / DIAGNOSTICS_PATH).read_text(encoding="utf-8")))
    failures.extend(check_internal_links(repo_root, prose_paths))
    return failures


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Validate normative SDL catalog parity.")
    add_repo_root_option(parser, REPO_ROOT, help=None)
    add_json_option(parser)
    return parse(parser, argv)


def _evaluate(repo_root: Path) -> list[PolicyFailure]:
    failures = evaluate_sdl_catalog_parity(repo_root)
    exceptions_path = repo_root / "tools" / "policy" / "exceptions.yaml"
    if exceptions_path.is_file():
        failures = apply_exceptions(failures, load_exceptions(repo_root))
    return failures


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    return run_failure_check(
        lambda: _evaluate(args.repo_root),
        label="sdl-catalog-parity",
        as_json=args.json,
        expected_errors=(OSError, UnicodeDecodeError, yaml.YAMLError, InvalidInputError),
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
