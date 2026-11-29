#!/usr/bin/env python3
# ruff: noqa: E402, I001
from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import importlib.util
from pathlib import Path
import subprocess
import sys

from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import run_application

from tools.policy.checker_cli import add_json_option, apply_repository_waivers, run_failure_check
from tools.policy.common import (
    changed_paths,
)
from tools.policy.repo_policy import evaluate_repo_policy
from tools.policy.structural_baseline import validate_git_revision
from tools import REPO_ROOT

# The policy gate needs these modules from the locked tooling environment: filelock for the
# Conftest lock, and import-linter with grimp for the ADR-117 structural checks.
_TOOLING_MODULES = ("filelock", "importlinter", "grimp")


def _git_revision(value: str) -> str:
    try:
        return validate_git_revision(value)
    except InvalidInputError as exc:
        raise argparse.ArgumentTypeError(str(exc)) from exc


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Validate RAES SDL repo policy rules.")
    parser.add_argument(
        "--staged",
        action="store_true",
        help="Check staged changes instead of working tree changes.",
    )
    parser.add_argument("--base-rev", type=_git_revision, help="Compare against a specific git revision.")
    add_json_option(parser)
    parser.add_argument(
        "--check-set",
        choices=("full", "file-local", "structural"),
        default="full",
        help="Run the full policy set, only file-local edit guards, or only the ADR-117 structural checks.",
    )
    parser.add_argument("paths", nargs="*", help="Explicit repo-relative paths to check.")
    return parser.parse_args()


def main() -> int:
    args = parse_args()
    paths = (
        [Path(path).as_posix() for path in args.paths]
        if args.paths
        else changed_paths(REPO_ROOT, staged=args.staged, base_rev=args.base_rev)
    )
    # An unparseable ADR, a malformed policy exception, or a conftest or tool
    # provisioning failure is reported as a message, not a traceback.
    return run_failure_check(
        lambda: apply_repository_waivers(
            evaluate_repo_policy(REPO_ROOT, paths, check_set=args.check_set, base_rev=args.base_rev), REPO_ROOT
        ),
        label="repo-policy",
        as_json=args.json,
        expected_errors=(InvalidInputError, OperationalError),
    )


def _run_from_frozen_tooling_environment() -> int | None:
    if all(importlib.util.find_spec(name) is not None for name in _TOOLING_MODULES):
        return None
    tooling_python = REPO_ROOT / "implementations" / "tooling" / "python" / ".venv" / "bin" / "python"
    if not tooling_python.is_file():
        return None
    completed = subprocess.run(  # noqa: S603  # NOSONAR -- fixed interpreter/script; CLI args are forwarded intact.
        [str(tooling_python), str(Path(__file__).resolve()), *sys.argv[1:]],
        cwd=REPO_ROOT,
        check=False,
    )
    return completed.returncode


def _run() -> int:
    relaunched = _run_from_frozen_tooling_environment()
    return main() if relaunched is None else relaunched


if __name__ == "__main__":
    raise SystemExit(run_application(_run))
