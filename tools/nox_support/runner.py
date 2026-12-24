"""Session reporting and low-level command execution for nox lanes."""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
from collections.abc import Callable, Iterable, Sequence
from dataclasses import dataclass
from pathlib import Path
from time import perf_counter

import nox
from raes_contracts.errors import InvalidInputError, OperationalError

from tools import REPO_ROOT
from tools.gitleaks_tool import ensure_gitleaks
from tools.nox_support.config import (
    CHANGED_MODULE_PYTEST_CODES,
    COVERAGE_JSON_PATH,
    COVERAGE_XML_PATH,
    EXCLUDED_PREFIXES,
    MINIMUM_LINE_COVERAGE_PERCENT,
    PROJECT_ROOT,
    RUFF_CONFIG,
    VERIFY_PROJECT_SYNCED_ENV,
)
from tools.nox_support.hygiene_files import hygiene_snapshot, open_hygiene_file, read_hygiene_file
from tools.policy.common import git_paths
from tools.policy.requirement_scope import RequirementScopeError
from tools.python_closure_profiles import frozen_tool_command
from tools.requirement_context import (
    current_requirement_branch,
    resolve_requirement_context,
)


@dataclass(frozen=True)
class StageResult:
    name: str
    status: str
    detail: str = ""
    duration_s: float | None = None


@dataclass(frozen=True)
class HygieneSelection:
    paths: list[str]
    source: str


class SessionReporter:
    def __init__(self, session: nox.Session, session_name: str) -> None:
        self.session = session
        self.session_name = session_name
        self.results: list[StageResult] = []

    def run(self, name: str, func: Callable[[], None], *, detail: str = "") -> None:
        self._log("START", name, detail)
        started = perf_counter()
        status = "FAIL"
        try:
            func()
            status = "PASS"
        finally:
            # Record the stage outcome; a failure keeps propagating unchanged to nox.
            duration_s = perf_counter() - started
            self.results.append(StageResult(name=name, status=status, detail=detail, duration_s=duration_s))
            self._log(status, name, detail, duration_s)

    def skip(self, name: str, reason: str) -> None:
        self.results.append(StageResult(name=name, status="SKIP", detail=reason))
        self._log("SKIP", name, reason)

    def summary(self) -> None:
        self.session.log(f"[{self.session_name}] stage summary:")
        if not self.results:
            self.session.log(f"[{self.session_name}]   SKIP no stages executed")
            return
        for result in self.results:
            duration = f" ({result.duration_s:.2f}s)" if result.duration_s is not None else ""
            detail = f" :: {result.detail}" if result.detail else ""
            self.session.log(f"[{self.session_name}]   {result.status:<4} {result.name}{duration}{detail}")

    def _log(self, status: str, name: str, detail: str, duration_s: float | None = None) -> None:
        duration = f" ({duration_s:.2f}s)" if duration_s is not None else ""
        suffix = f" :: {detail}" if detail else ""
        self.session.log(f"[{self.session_name}] {status}: {name}{duration}{suffix}")


def run_external(
    session: nox.Session,
    *args: str,
    silent: bool = False,
    env: dict[str, str] | None = None,
    success_codes: Sequence[int] | None = None,
) -> None:
    session.run(*args, external=True, silent=silent, env=env, success_codes=success_codes)


def _git_paths(command: str, *options: str) -> list[str]:
    return git_paths(command, *options, repo_root=REPO_ROOT)


_EXCLUDE_DELETED_FILTER = "--diff-filter=d"


def _changed_paths(*, staged: bool = False, base_rev: str | None = None) -> list[str]:
    if staged:
        return _normalize_paths(_git_paths("diff", "--name-only", _EXCLUDE_DELETED_FILTER, "--cached"))
    if base_rev:
        return _normalize_paths(_git_paths("diff", "--name-only", _EXCLUDE_DELETED_FILTER, base_rev, "HEAD"))
    return _normalize_paths(_git_paths("diff", "--name-only", _EXCLUDE_DELETED_FILTER, "HEAD"))


def sync_project(session: nox.Session) -> None:
    if os.environ.get(VERIFY_PROJECT_SYNCED_ENV) == str(os.getppid()):
        return
    run_external(
        session,
        "uv",
        "sync",
        "--project",
        str(PROJECT_ROOT),
        "--group",
        "dev",
        "--group",
        "docs",
        "--extra",
        "distributed",
        "--frozen",
    )


def run_project_python(session: nox.Session, script: str, *args: str) -> None:
    run_external(
        session,
        "uv",
        "run",
        "--project",
        str(PROJECT_ROOT),
        "--frozen",
        "python",
        script,
        *args,
    )


def _run_external_subprocess(*args: str, cwd: Path | None = None, env: dict[str, str] | None = None) -> None:
    proc = subprocess.run(
        args,
        cwd=cwd or REPO_ROOT,
        env=env,
        text=True,
        capture_output=True,
        check=False,
    )
    if proc.returncode == 0:
        return
    if proc.stdout:
        print(proc.stdout, end="")
    if proc.stderr:
        print(proc.stderr, end="", file=sys.stderr)
    raise OperationalError(f"{Path(args[0]).name} failed with exit code {proc.returncode}")


def run_ruff(session: nox.Session, *args: str, project_relative: bool = False) -> None:
    command = frozen_tool_command(REPO_ROOT, "ruff")
    if project_relative:
        with session.chdir(PROJECT_ROOT):
            run_external(session, *command, *args)
        return
    run_external(session, *command, "--config", str(RUFF_CONFIG), *args)


_PYTEST_COMMAND = ("uv", "run", "--frozen", "python", "-m", "pytest")


def _project_test_args(args: Sequence[str]) -> list[str]:
    """Make repository-relative test paths relative to the Python project."""

    return [
        str((REPO_ROOT / arg).relative_to(PROJECT_ROOT)) if arg.startswith("implementations/python/") else arg
        for arg in args
    ]


def run_changed_test_modules(session: nox.Session, modules: Sequence[str]) -> None:
    """Run directly changed test modules, accepting a module whose tests all belong to another lane."""

    sync_project(session)
    with session.chdir(PROJECT_ROOT):
        run_external(
            session,
            *_PYTEST_COMMAND,
            *_project_test_args(modules),
            "-q",
            success_codes=CHANGED_MODULE_PYTEST_CODES,
        )


def run_pytest(
    session: nox.Session,
    *args: str,
    coverage_file: Path | None = None,
    append_coverage: bool = False,
    finalize_coverage: bool = False,
    xdist: str | None = None,
    extra_env: dict[str, str] | None = None,
) -> None:
    """Run pytest in the project; `xdist` names the worker distribution, None runs one process."""

    sync_project(session)
    normalized_args = _project_test_args(args)
    command = list(_PYTEST_COMMAND)
    if xdist is not None:
        command.extend(["-n", "auto", "--maxprocesses=8", f"--dist={xdist}"])
    coverage_env: dict[str, str] | None = dict(extra_env) if extra_env else None
    if coverage_file is not None:
        coverage_env = {**(coverage_env or {}), "COVERAGE_FILE": str(coverage_file)}
        command.extend(["--cov", "--cov-config=pyproject.toml", "--cov-report="])
        if append_coverage:
            command.append("--cov-append")
    command.extend(normalized_args)
    with session.chdir(PROJECT_ROOT):
        run_external(session, *command, env=coverage_env)
        if finalize_coverage:
            write_and_check_coverage(session, coverage_env)


def _required_option_value(values: Sequence[str], index: int, option: str) -> str:
    value_index = index + 1
    if value_index >= len(values) or not values[value_index] or values[value_index].startswith("--"):
        raise InvalidInputError(f"{option} requires a value")
    return values[value_index]


def split_policy_session_args(posargs: list[str]) -> tuple[list[str], list[str], bool]:
    repo_args: list[str] = []
    requirement_args: list[str] = []
    skip_requirement = False
    index = 0
    while index < len(posargs):
        arg = posargs[index]
        if arg == "--skip-requirement":
            skip_requirement = True
            index += 1
            continue
        if arg == "--requirement-uid":
            requirement_args.extend([arg, _required_option_value(posargs, index, arg)])
            index += 2
            continue
        if arg == "--base-rev":
            value = _required_option_value(posargs, index, arg)
            repo_args.extend([arg, value])
            requirement_args.extend([arg, value])
            index += 2
            continue
        repo_args.append(arg)
        requirement_args.append(arg)
        index += 1
    return repo_args, requirement_args, skip_requirement


def requirement_aware_policy_args(*args: str) -> list[str]:
    branch = current_requirement_branch(REPO_ROOT)
    explicit = next(
        (_required_option_value(args, index, arg) for index, arg in enumerate(args) if arg == "--requirement-uid"),
        None,
    )
    uid, scope = resolve_requirement_context(REPO_ROOT, branch, explicit)
    if scope is not None and "--skip-requirement" in args:
        raise RequirementScopeError("An issue-bound requirement scope cannot skip governance.")
    if uid or "--skip-requirement" in args:
        return list(args)
    return [*args, "--skip-requirement"]


def hygiene_flags(posargs: Sequence[str], *, default_all_files: bool) -> tuple[bool, str | None, bool, list[str]]:
    staged = False
    base_rev: str | None = None
    all_files = default_all_files
    explicit_paths: list[str] = []
    index = 0
    values = list(posargs)
    while index < len(values):
        arg = values[index]
        if arg == "--staged":
            staged = True
            all_files = False
            index += 1
            continue
        if arg == "--all-files":
            all_files = True
            staged = False
            base_rev = None
            index += 1
            continue
        if arg == "--base-rev":
            base_rev = _required_option_value(values, index, arg)
            all_files = False
            index += 2
            continue
        if arg == "--skip-requirement":
            index += 1
            continue
        if arg == "--requirement-uid":
            _required_option_value(values, index, arg)
            index += 2
            continue
        explicit_paths.append(arg)
        all_files = False
        index += 1
    return staged, base_rev, all_files, explicit_paths


def parse_hygiene_posargs(posargs: Sequence[str], *, default_all_files: bool) -> HygieneSelection:
    staged, base_rev, all_files, explicit_paths = hygiene_flags(posargs, default_all_files=default_all_files)
    if explicit_paths:
        selection = HygieneSelection(paths=_normalize_paths(explicit_paths), source="explicit path selection")
    elif staged:
        selection = HygieneSelection(paths=_changed_paths(staged=True), source="staged tracked files")
    elif base_rev:
        selection = HygieneSelection(paths=_changed_paths(base_rev=base_rev), source=f"changes since {base_rev}")
    elif all_files:
        selection = HygieneSelection(paths=_tracked_repo_paths(), source="tracked repository files")
    else:
        selection = HygieneSelection(paths=_changed_paths(), source="working tree changes")
    return selection


def _tracked_repo_paths() -> list[str]:
    return _normalize_paths(_git_paths("ls-files", "--cached", "--others", "--exclude-standard"))


def _normalize_paths(paths: Iterable[str]) -> list[str]:
    seen: set[str] = set()
    normalized: list[str] = []
    for raw in paths:
        if not raw:
            continue
        path = Path(raw).as_posix()
        if not path or path.startswith(EXCLUDED_PREFIXES):
            continue
        if path in seen:
            continue
        try:
            with open_hygiene_file(REPO_ROOT, path):
                seen.add(path)
                normalized.append(path)
        except FileNotFoundError:
            continue
    return normalized


def select_text_paths(paths: list[str]) -> list[str]:
    selected: list[str] = []
    for path in paths:
        try:
            with open_hygiene_file(REPO_ROOT, path) as handle:
                sample = handle.read(8192)
        except FileNotFoundError as exc:
            raise InvalidInputError("selected hygiene input disappeared") from exc
        if b"\x00" in sample:
            continue
        try:
            sample.decode("utf-8")
        except UnicodeDecodeError:
            continue
        selected.append(path)
    return selected


def suffix_paths(paths: list[str], suffixes: tuple[str, ...]) -> list[str]:
    suffix_set = {suffix.lower() for suffix in suffixes}
    return [path for path in paths if Path(path).suffix.lower() in suffix_set]


def chunked(paths: Sequence[str], *, size: int = 200) -> list[list[str]]:
    return [list(paths[index : index + size]) for index in range(0, len(paths), size)]


def paths_trigger(paths: Iterable[str], prefixes: tuple[str, ...]) -> bool:
    return any(path.startswith(prefixes) or path in prefixes for path in paths)


def run_pre_commit_hook(_session: nox.Session, command: str, *args: str, paths: list[str]) -> None:
    git_directory = subprocess.run(
        ["git", "rev-parse", "--absolute-git-dir"],
        cwd=REPO_ROOT,
        check=True,
        capture_output=True,
        text=True,
    ).stdout.removesuffix("\n")
    for batch in chunked(paths):
        writable = command in {"trailing-whitespace-fixer", "end-of-file-fixer"}
        with hygiene_snapshot(REPO_ROOT, batch, writable=writable, attributes=True) as snapshot:
            environment = dict(os.environ, GIT_DIR=git_directory, GIT_WORK_TREE=str(snapshot))
            if environment.get("GIT_INDEX_FILE") and not Path(environment["GIT_INDEX_FILE"]).is_absolute():
                environment["GIT_INDEX_FILE"] = str(REPO_ROOT / environment["GIT_INDEX_FILE"])
            _run_external_subprocess(
                *frozen_tool_command(REPO_ROOT, command),
                *args,
                "--",
                *batch,
                cwd=snapshot,
                env=environment,
            )


def run_gitleaks_dir_scan(_session: nox.Session, paths: list[str]) -> None:
    with (
        hygiene_snapshot(REPO_ROOT, paths) as scan_root,
        tempfile.TemporaryDirectory(prefix="raes-gitleaks-config-") as temporary,
    ):
        with open_hygiene_file(REPO_ROOT, ".gitleaks.toml") as handle:
            config_data = read_hygiene_file(handle)
        config = Path(temporary) / "gitleaks.toml"
        config.write_bytes(config_data)
        config.chmod(0o600)
        binary = ensure_gitleaks(REPO_ROOT)
        _run_external_subprocess(
            str(binary),
            "dir",
            "--config",
            str(config),
            "--no-banner",
            "--redact",
            "--log-level",
            "warn",
            str(scan_root),
        )


def _is_count(value: object) -> bool:
    return isinstance(value, int) and not isinstance(value, bool) and value >= 0


def _line_coverage_totals(report_path: Path) -> tuple[int, int]:
    """Return the covered line and statement counts of a coverage JSON report."""
    try:
        report = json.loads(report_path.read_text(encoding="utf-8"))
    # The try holds only the read and the decoder. ValueError covers text that is not UTF-8, malformed
    # JSON and an integer beyond the interpreter digit limit; RecursionError covers excessive nesting.
    except (OSError, ValueError, RecursionError) as exc:
        raise OperationalError(f"could not read line coverage totals from {report_path}") from exc
    totals = report.get("totals") if isinstance(report, dict) else None
    if not isinstance(totals, dict) or "covered_lines" not in totals or "num_statements" not in totals:
        raise OperationalError(f"could not read line coverage totals from {report_path}")
    covered_lines, statements = totals["covered_lines"], totals["num_statements"]
    if not (_is_count(covered_lines) and _is_count(statements)) or covered_lines > statements:
        raise OperationalError(f"invalid line coverage totals in {report_path}")
    return covered_lines, statements


def _enforce_line_coverage(report_path: Path) -> float:
    covered_lines, statements = _line_coverage_totals(report_path)
    percent = 100.0 if statements == 0 else 100.0 * covered_lines / statements
    if percent + 1e-12 < MINIMUM_LINE_COVERAGE_PERCENT:
        raise InvalidInputError(f"line coverage {percent:.3f}% is below required {MINIMUM_LINE_COVERAGE_PERCENT:.3f}%")
    return percent


def write_and_check_coverage(session: nox.Session, coverage_env: dict[str, str]) -> None:
    run_external(
        session,
        "uv",
        "run",
        "--frozen",
        "coverage",
        "xml",
        "-o",
        str(COVERAGE_XML_PATH),
        env=coverage_env,
    )
    run_external(
        session,
        "uv",
        "run",
        "--frozen",
        "coverage",
        "json",
        "-o",
        str(COVERAGE_JSON_PATH),
        env=coverage_env,
    )
    run_external(
        session,
        "uv",
        "run",
        "--frozen",
        "coverage",
        "report",
        "--format=total",
        env=coverage_env,
    )
    _enforce_line_coverage(COVERAGE_JSON_PATH)
