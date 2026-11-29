# ruff: noqa: E402, I001
"""Repository nox sessions.

Configuration constants, the session reporter/runner, lane implementations,
and graph composition live in ``tools/nox_support``; this file is the public
session registry.
"""

from __future__ import annotations

import os
import runpy
import tempfile
from pathlib import Path

import nox

nox.options.default_venv_backend = "none"
nox.options.reuse_existing_virtualenvs = True
nox.options.sessions = ["verify-fast-feedback"]

# Nox loads this file by path and puts only its own bin directory on sys.path.
# The tools launch module makes this checkout importable (ADR-123).
runpy.run_path(str(Path(__file__).resolve().parent / "tools" / "direct_launch.py"))

from raes_contracts.errors import InvalidInputError


from tools.nox_support.compatibility_lanes import run_python_compatibility
from tools.nox_support.machine_check_lane import run_machine_check
from tools.nox_support.config import (
    CONTRACT_TRIGGER_PREFIXES,
    COVERAGE_REDUCE_DIR_ENV,
    FULL_TEST_TRIGGER_PREFIXES,
    SHARD_COUNT_ENV,
    SHARD_INDEX_ENV,
    SHARD_MANIFEST_ENV,
    SHARD_SOURCE_SHA_ENV,
    TARGETED_POLICY_TESTS,
    TOOLING_TEST_TRIGGER_PREFIXES,
    VERIFY_COVERAGE_FILE_ENV,
)
from tools.nox_support.policy_lanes import (
    run_changed_lint,
    run_contracts,
    run_hygiene,
    run_lint,
    run_participant_opacity_proof,
    run_policy,
)
from tools.nox_support.graph import (
    run_changed_verification,
    run_fast_feedback,
    run_parallel_verification,
)
from tools.nox_support.runner import (
    SessionReporter,
    paths_trigger,
    requirement_aware_policy_args,
    run_changed_test_modules,
    run_pytest,
    sync_project,
)
from tools.nox_support.test_lanes import (
    run_installation_qualification,
    run_coverage_reduce,
    run_docs,
    run_docs_linkcheck,
    run_docs_prose,
    run_fuzz,
    run_integration_tests,
    run_osv_scan,
    run_shard_tests,
    run_tests,
)

from tools.verification_plan import (
    select_changed_python_tests,
)


@nox.session
def hygiene(session: nox.Session) -> None:
    reporter = SessionReporter(session, "hygiene")
    try:
        run_hygiene(session, reporter, posargs=session.posargs, default_all_files=True)
    finally:
        reporter.summary()


@nox.session
def policy(session: nox.Session) -> None:
    reporter = SessionReporter(session, "policy")
    try:
        run_policy(session, reporter, *session.posargs)
    finally:
        reporter.summary()


@nox.session
def lint(session: nox.Session) -> None:
    reporter = SessionReporter(session, "lint")
    try:
        run_lint(session, reporter)
    finally:
        reporter.summary()


@nox.session
def contracts(session: nox.Session) -> None:
    reporter = SessionReporter(session, "contracts")
    try:
        run_contracts(session, reporter, *session.posargs)
    finally:
        reporter.summary()


@nox.session(name="participant-opacity-proof")
def participant_opacity_proof(session: nox.Session) -> None:
    """Replay the pinned, network-isolated SEM-231 mathematical proof."""

    reporter = SessionReporter(session, "participant-opacity-proof")
    try:
        run_participant_opacity_proof(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="participant-crossing-machine-check")
def participant_crossing_machine_check(session: nox.Session) -> None:
    """Build and check the complete finite decision without synchronization or acquisition."""
    reporter = SessionReporter(session, "participant-crossing-machine-check")
    try:
        if session.posargs:
            session.error("The participant-crossing machine check takes no arguments.")
        run_machine_check(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="local-installation-qualification")
def local_installation_qualification(session: nox.Session) -> None:
    """Qualify generic-tool installation slices; pass `-- --output PATH` to retain evidence."""

    reporter = SessionReporter(session, "local-installation-qualification")
    try:
        run_installation_qualification(session, reporter, "local-installation-qualification", list(session.posargs))
    finally:
        reporter.summary()


@nox.session(name="proof-input-qualification")
def proof_input_qualification(session: nox.Session) -> None:
    """Qualify proof-input installation slices; pass `-- --output PATH` to retain evidence."""

    reporter = SessionReporter(session, "proof-input-qualification")
    try:
        run_installation_qualification(session, reporter, "proof-input-qualification", list(session.posargs))
    finally:
        reporter.summary()


@nox.session
def tests(session: nox.Session) -> None:
    reporter = SessionReporter(session, "tests")
    try:
        with tempfile.TemporaryDirectory(prefix="raes-coverage-") as coverage_dir:
            run_tests(
                session,
                reporter,
                Path(coverage_dir) / ".coverage",
                list(session.posargs),
            )
    finally:
        reporter.summary()


@nox.session(name="python-compatibility")
def python_compatibility(session: nox.Session) -> None:
    """Test one exact supported interpreter and its installed distribution."""

    reporter = SessionReporter(session, "python-compatibility")
    try:
        run_python_compatibility(session, reporter)
    finally:
        reporter.summary()


@nox.session
def fuzz(session: nox.Session) -> None:
    reporter = SessionReporter(session, "fuzz")
    try:
        run_fuzz(session, reporter)
    finally:
        reporter.summary()


@nox.session
def integration(session: nox.Session) -> None:
    """Run pytest with the `integration` marker only.

    The default test session excludes subprocess, build, installed-distribution,
    and whole-system tests. This session opts them in. `verify` wires this session
    in after the parallel test sweep so CI keeps both layers covered.
    """
    reporter = SessionReporter(session, "integration")
    try:
        sync_project(session)
        run_integration_tests(session, reporter)
    finally:
        reporter.summary()


@nox.session
def docs(session: nox.Session) -> None:
    reporter = SessionReporter(session, "docs")
    try:
        run_docs(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="docs-local")
def docs_local(session: nox.Session) -> None:
    """Run deterministic documentation checks without external HTTP requests."""

    reporter = SessionReporter(session, "docs-local")
    try:
        run_docs(session, reporter, include_external_links=False)
    finally:
        reporter.summary()


@nox.session(name="docs-prose")
def docs_prose(session: nox.Session) -> None:
    """Run the existing style linter on selected maintained prose only."""
    reporter = SessionReporter(session, "docs-prose")
    try:
        sync_project(session)
        run_docs_prose(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="docs-links")
def docs_links(session: nox.Session) -> None:
    """Check external documentation links; intended for the dedicated CI job."""

    reporter = SessionReporter(session, "docs-links")
    try:
        run_docs_linkcheck(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="osv_scan")
def osv_scan(session: nox.Session) -> None:
    """Required OSV-Scanner sweep over the Python dependency lockfile (#1098).

    This remains outside `verify` / `hook-pre-push` because acquiring and running
    OSV-Scanner requires network access. The standalone CI job is gating: both
    findings and scanner/setup errors fail, with distinct diagnostics, while CI
    still publishes the JSON report artifact.
    """
    reporter = SessionReporter(session, "osv_scan")
    try:
        run_osv_scan(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="hook-pre-commit")
def hook_pre_commit(session: nox.Session) -> None:
    reporter = SessionReporter(session, "hook-pre-commit")
    changed = [Path(arg).as_posix() for arg in session.posargs if not arg.startswith("-")]
    changed_tests = select_changed_python_tests(changed)
    try:
        run_hygiene(session, reporter, posargs=changed, default_all_files=False)
        run_policy(session, reporter, *requirement_aware_policy_args("--staged"))
        run_changed_lint(session, reporter, changed)
        if paths_trigger(changed, CONTRACT_TRIGGER_PREFIXES):
            run_contracts(session, reporter)
        else:
            reporter.skip("contracts / generated schema drift", "no contract-bearing changes")
            reporter.skip("contracts / json artifact validation", "no contract-bearing changes")
        if changed_tests:
            reporter.run(
                "tests / directly changed pytest modules",
                lambda: run_changed_test_modules(session, changed_tests),
                detail=" ".join(changed_tests),
            )
        elif paths_trigger(changed, FULL_TEST_TRIGGER_PREFIXES):
            reporter.skip(
                "tests / pytest",
                "no directly changed test module; select relevant tests explicitly; full regression runs in CI/CD",
            )
        elif paths_trigger(changed, TOOLING_TEST_TRIGGER_PREFIXES):
            reporter.run(
                "tests / targeted tooling tests",
                lambda: run_pytest(session, *TARGETED_POLICY_TESTS, "-q"),
                detail=" ".join(TARGETED_POLICY_TESTS),
            )
        else:
            reporter.skip(
                "tests / pytest",
                "no implementation or tooling test trigger paths changed",
            )
    finally:
        reporter.summary()


@nox.session(name="hook-pre-push")
def hook_pre_push(session: nox.Session) -> None:
    reporter = SessionReporter(session, "hook-pre-push")
    try:
        run_changed_verification(session, reporter, list(session.posargs))
    finally:
        reporter.summary()


@nox.session(name="verify-fast-feedback")
def verify_fast_feedback(session: nox.Session) -> None:
    """Advisory early-feedback lane (#935): static/lint/policy plus directly
    changed pytest modules. Never the merge gate; the full-suite shards are."""

    reporter = SessionReporter(session, "verify-fast-feedback")
    try:
        run_fast_feedback(session, reporter, list(session.posargs))
    finally:
        reporter.summary()


@nox.session(name="verify-changed")
def verify_changed(session: nox.Session) -> None:
    """Run targeted local feedback from the branch diff; never fall back to the full suite."""

    reporter = SessionReporter(session, "verify-changed")
    try:
        run_changed_verification(session, reporter, list(session.posargs))
    finally:
        reporter.summary()


def _required_coverage_file() -> Path:
    value = os.environ.get(VERIFY_COVERAGE_FILE_ENV)
    if not value:
        raise InvalidInputError(f"{VERIFY_COVERAGE_FILE_ENV} is required for an orchestrated coverage lane")
    return Path(value)


def _required_env(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        raise InvalidInputError(f"{name} is required for this shard-orchestrated session")
    return value


def _required_env_int(name: str) -> int:
    value = _required_env(name)
    try:
        return int(value)
    except ValueError as exc:
        # The environment value stays out of the message (rule E7).
        raise InvalidInputError(f"{name} must be an integer") from exc


@nox.session(name="verify-static-lane")
def verify_static_lane(session: nox.Session) -> None:
    """Internal lane for full-tree hygiene, policy, and lint checks."""

    reporter = SessionReporter(session, "verify-static-lane")
    posargs = list(session.posargs)
    include_policy = "--include-policy" in posargs
    if include_policy:
        posargs.remove("--include-policy")
    try:
        run_hygiene(
            session,
            reporter,
            posargs=posargs or ["--all-files"],
            default_all_files=True,
        )
        if include_policy:
            run_policy(session, reporter, *posargs)
        run_lint(session, reporter)
    finally:
        reporter.summary()


@nox.session(name="verify-tests-lane")
def verify_tests_lane(session: nox.Session) -> None:
    """Internal unit-test lane that emits an independently combinable data file."""

    reporter = SessionReporter(session, "verify-tests-lane")
    try:
        run_tests(
            session,
            reporter,
            _required_coverage_file(),
            finalize_coverage=False,
        )
    finally:
        reporter.summary()


@nox.session(name="verify-integration-lane")
def verify_integration_lane(session: nox.Session) -> None:
    """Internal integration lane with coverage isolated from the unit workers."""

    reporter = SessionReporter(session, "verify-integration-lane")
    try:
        run_integration_tests(
            session,
            reporter,
            coverage_file=_required_coverage_file(),
            append_coverage=False,
            finalize_coverage=False,
        )
    finally:
        reporter.summary()


@nox.session(name="verify-shard")
def verify_shard(session: nox.Session) -> None:
    """Run one deterministic CI shard of the default-marker suite (#935).

    Requires RAES_SHARD_COUNT, RAES_SHARD_INDEX, RAES_VERIFY_COVERAGE_FILE, and
    RAES_SHARD_MANIFEST. Reproduce a failed CI shard locally by exporting the same
    four values the failing job logged and re-running this session.
    """

    reporter = SessionReporter(session, "verify-shard")
    try:
        run_shard_tests(
            session,
            reporter,
            _required_coverage_file(),
            shard_count=_required_env_int(SHARD_COUNT_ENV),
            shard_index=_required_env_int(SHARD_INDEX_ENV),
            manifest_path=Path(_required_env(SHARD_MANIFEST_ENV)),
            source_sha=os.environ.get(SHARD_SOURCE_SHA_ENV, ""),
        )
    finally:
        reporter.summary()


@nox.session(name="verify-coverage-reduce")
def verify_coverage_reduce(session: nox.Session) -> None:
    """Prove shard completeness and combine shard + integration coverage (#935).

    Requires RAES_COVERAGE_REDUCE_DIR (holding every producer's ``.coverage.*``
    data file and ``shard-*.json`` manifest) and RAES_SHARD_COUNT.
    """

    reporter = SessionReporter(session, "verify-coverage-reduce")
    try:
        run_coverage_reduce(
            session,
            reporter,
            Path(_required_env(COVERAGE_REDUCE_DIR_ENV)),
            shard_count=_required_env_int(SHARD_COUNT_ENV),
            source_sha=os.environ.get(SHARD_SOURCE_SHA_ENV, ""),
        )
    finally:
        reporter.summary()


@nox.session
def verify(session: nox.Session) -> None:
    """Full verification graph for CI/CD; local work uses targeted feedback."""
    reporter = SessionReporter(session, "verify")
    try:
        run_parallel_verification(session, reporter, include_policy=True)
    finally:
        reporter.summary()


@nox.session(name="verify-completion")
def verify_completion(session: nox.Session) -> None:
    """Run targeted local completion feedback; full completion verification belongs to CI/CD."""

    reporter = SessionReporter(session, "verify-completion")
    try:
        run_fast_feedback(session, reporter, list(session.posargs))
    finally:
        reporter.summary()
