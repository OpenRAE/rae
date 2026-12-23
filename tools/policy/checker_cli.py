"""Command-line parts that the repository policy checkers share (ADR-123).

Each checker keeps its own description, option text, expected errors and
message label. This module supplies the repeated options, the waiver step and
the failure report. The report keeps the stream and the empty JSON behavior
that each checker had: JSON goes to stdout, rendered failures go to stderr
unless the caller selects stdout.
"""

from __future__ import annotations

import argparse
import sys
from collections.abc import Callable, Iterable
from pathlib import Path
from typing import TextIO

from raes_contracts.errors import InvalidInputError

from tools.policy.common import PolicyFailure, apply_exceptions, failures_to_json, load_exceptions

REPO_ROOT_HELP = "Repository root (defaults to the repo containing this file)."
JSON_HELP = "Emit JSON failures."
EXCEPTIONS_PATH = Path("tools") / "policy" / "exceptions.yaml"


def add_repo_root_option(parser: argparse.ArgumentParser, default: Path, *, help: str | None = REPO_ROOT_HELP) -> None:
    """Add ``--repo-root``, which selects the data to check and never an import root."""

    parser.add_argument("--repo-root", type=Path, default=default, help=help)


def add_json_option(parser: argparse.ArgumentParser, *, help: str = JSON_HELP) -> None:
    parser.add_argument("--json", action="store_true", help=help)


def parse(parser: argparse.ArgumentParser, argv: Iterable[str] | None) -> argparse.Namespace:
    """Parse ``argv``, or the process arguments when ``argv`` is ``None``."""

    return parser.parse_args(list(argv) if argv is not None else None)


def apply_repository_waivers(
    failures: list[PolicyFailure], repo_root: Path, *, optional: bool = False
) -> list[PolicyFailure]:
    """Apply ``tools/policy/exceptions.yaml``; an ``optional`` file may be absent."""

    if optional and not (repo_root / EXCEPTIONS_PATH).is_file():
        return failures
    return apply_exceptions(failures, load_exceptions(repo_root))


def report_failures(
    failures: list[PolicyFailure],
    *,
    as_json: bool,
    stream: TextIO | None = None,
    empty_json: bool = False,
) -> int:
    """Print the failures and return the exit code: 1 when any failure remains, else 0.

    JSON goes to stdout; ``empty_json`` also prints an empty list. Rendered
    failures go to ``stream``, which defaults to the current stderr.
    """

    if as_json:
        if failures or empty_json:
            print(failures_to_json(failures))
    else:
        for failure in failures:
            print(failure.render(), file=sys.stderr if stream is None else stream)
    return 1 if failures else 0


def run_failure_check(
    evaluate: Callable[[], list[PolicyFailure]],
    *,
    label: str,
    as_json: bool,
    expected_errors: tuple[type[Exception], ...] = (InvalidInputError,),
    stream: TextIO | None = None,
    empty_json: bool = False,
) -> int:
    """Evaluate and report the failures; print ``<label>: <error>`` for an expected error.

    An unexpected error reaches ``run_application``, which owns defects (ADR-116).
    """

    try:
        failures = evaluate()
    except expected_errors as exc:
        print(f"{label}: {exc}", file=sys.stderr)
        return 1
    return report_failures(failures, as_json=as_json, stream=stream, empty_json=empty_json)
