"""Semantic policy for reviewed Python tool, build, and smoke closures."""

from __future__ import annotations

import re
import tomllib
from collections.abc import Iterable, Mapping, Sequence
from pathlib import Path
from typing import Any, cast

from packaging.requirements import InvalidRequirement, Requirement
from raes_contracts.errors import InvalidInputError

from tools import REPO_ROOT
from tools.generate_python_closures import generate as generate_python_closures
from tools.generate_python_closures import reviewed_python_full_version
from tools.generate_python_closures_locks import locked_closure, target_environment
from tools.policy.common import PolicyFailure
from tools.tooling_artifact_policy_common import (
    PROFILES_PATH,
    as_list,
    as_mapping,
    failure,
    is_regular_repo_file,
)
from tools.tooling_artifact_policy_python_profiles import profile_semantic_failures

PYTHON_PROJECT_PATH = "implementations/python/pyproject.toml"
PYTHON_PROJECT_LOCK_PATH = "implementations/python/uv.lock"
PYTHON_TOOL_PROJECT_PATH = "implementations/tooling/python/pyproject.toml"
PYTHON_TOOL_LOCK_PATH = "implementations/tooling/python/uv.lock"
PYTHON_BUILD_CONSTRAINTS_PATH = "implementations/tooling/python/build-constraints.txt"
PYTHON_AUTHORITY_PATHS = (
    PYTHON_PROJECT_PATH,
    PYTHON_PROJECT_LOCK_PATH,
    PYTHON_TOOL_PROJECT_PATH,
    PYTHON_TOOL_LOCK_PATH,
    PYTHON_BUILD_CONSTRAINTS_PATH,
)
_HASH_RE = re.compile(r"--hash=sha256:([0-9a-f]{64})")
_TOML_SIZE_LIMIT = 4 * 1024 * 1024


def _bounded_repo_bytes(
    repo_root: Path, relative_path: str, *, limit: int
) -> bytes | None:
    """Read a tracked regular file, refusing anything missing or oversized."""

    if not is_regular_repo_file(repo_root, relative_path):
        return None
    try:
        payload = (repo_root / relative_path).read_bytes()
    except OSError:
        return None
    return None if len(payload) > limit else payload


def _toml(repo_root: Path, relative_path: str) -> Mapping[str, Any] | None:
    """Parse one tracked TOML authority, or None when it cannot be trusted."""

    payload = _bounded_repo_bytes(repo_root, relative_path, limit=_TOML_SIZE_LIMIT)
    if payload is None:
        return None
    try:
        document = tomllib.loads(payload.decode("utf-8"))
    except (ValueError, RecursionError):
        # UnicodeDecodeError and TOMLDecodeError are ValueErrors. tomllib also converts an integer
        # literal with int(), which raises a plain ValueError beyond the interpreter digit limit, and
        # its recursive parser stops at the interpreter recursion limit for deep nesting.
        return None
    return document


def _exact_pin(value: object, seen: Mapping[str, str]) -> tuple[str, str]:
    """Return one exact name/version pin, rejecting anything inexact or duplicated."""

    if not isinstance(value, str):
        raise InvalidRequirement("direct dependency must be a requirement string")
    requirement = Requirement(value)
    specifiers = list(requirement.specifier)
    name = requirement.name.lower()
    if len(specifiers) != 1 or specifiers[0].operator != "==" or name in seen:
        raise InvalidRequirement("direct dependency must carry one unique exact pin")
    return name, specifiers[0].version


def _direct_pins(requirements: object) -> dict[str, str] | None:
    """Index exact ``==`` direct pins, or None when any requirement is not exact."""

    if not isinstance(requirements, list):
        return None
    pins: dict[str, str] = {}
    try:
        for value in requirements:
            name, version = _exact_pin(value, pins)
            pins[name] = version
    except InvalidRequirement:
        return None
    return pins


def _lock_versions(lock: Mapping[str, Any]) -> dict[str, set[str]]:
    versions: dict[str, set[str]] = {}
    for package in as_list(lock.get("package")):
        if not isinstance(package, Mapping) or not isinstance(package.get("name"), str):
            continue
        versions.setdefault(package["name"].lower(), set()).add(
            str(package.get("version", ""))
        )
    return versions


def _constraint_record(
    line: str, seen: Mapping[str, tuple[str, set[str]]]
) -> tuple[str, tuple[str, set[str]]]:
    """Return one exact hash-complete constraint, rejecting anything else."""

    requirement = Requirement(line.split("--hash", 1)[0].strip())
    specifiers = list(requirement.specifier)
    hashes = set(_HASH_RE.findall(line))
    name = requirement.name.lower()
    if (
        len(specifiers) != 1
        or specifiers[0].operator != "=="
        or not hashes
        or name in seen
    ):
        raise InvalidRequirement(
            "build constraint must carry one unique exact hash-pinned version"
        )
    return name, (specifiers[0].version, hashes)


def _constraint_records(text: str) -> dict[str, tuple[str, set[str]]] | None:
    """Index exact hash-pinned build constraints, or None when any line is not."""

    records: dict[str, tuple[str, set[str]]] = {}
    try:
        for line in text.replace("\\\n", " ").splitlines():
            stripped = line.strip()
            if not stripped or stripped.startswith("#"):
                continue
            name, record = _constraint_record(stripped, records)
            records[name] = record
    except InvalidRequirement:
        return None
    return records


def _legacy_surface_failures(
    repo_root: Path, tracked_paths: Sequence[str]
) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    excluded_prefixes = ("docs/decisions/adrs/", "docs/decisions/issue-")
    excluded_paths = {
        "implementations/python/tests/test_public_project_readiness.py",
        "implementations/python/tests/test_tooling_artifact_policy.py",
        "tools/tooling_artifact_policy_python.py",
    }
    for relative_path in tracked_paths:
        if relative_path in excluded_paths or relative_path.startswith(
            excluded_prefixes
        ):
            continue
        if Path(relative_path).suffix not in {
            ".md",
            ".py",
            ".toml",
            ".yaml",
            ".yml",
        } and Path(relative_path).name not in {
            "Makefile",
        }:
            continue
        path = repo_root / relative_path
        try:
            if (
                path.is_symlink()
                or not path.is_file()
                or path.stat().st_size > 2 * 1024 * 1024
            ):
                continue
            text = path.read_text(encoding="utf-8")
        except (OSError, UnicodeError):
            continue
        if "uv tool run" in text:
            failures.append(
                failure(
                    "tooling-python-ad-hoc-tool",
                    "tracked consumer still creates an ad hoc isolated Python tool environment",
                    relative_path,
                )
            )
    return failures


def _python_authorities(
    repo_root: Path,
) -> tuple[tuple[Mapping[str, Any], ...] | None, list[PolicyFailure]]:
    """Parse the reviewed Python authorities, or report why they cannot be read."""

    missing = [
        path
        for path in PYTHON_AUTHORITY_PATHS
        if not is_regular_repo_file(repo_root, path)
    ]
    if missing:
        return None, [
            failure(
                "tooling-python-authority",
                "Python closure authority must be a repository regular file",
                path,
            )
            for path in missing
        ]
    parsed = tuple(
        _toml(repo_root, path)
        for path in (
            PYTHON_PROJECT_PATH,
            PYTHON_PROJECT_LOCK_PATH,
            PYTHON_TOOL_PROJECT_PATH,
            PYTHON_TOOL_LOCK_PATH,
        )
    )
    if any(value is None for value in parsed):
        return None, [
            failure(
                "tooling-python-toml",
                "Python closure TOML authority could not be parsed safely",
            )
        ]
    return cast("tuple[Mapping[str, Any], ...]", parsed), []


def _dependency_pin_failures(
    project: Mapping[str, Any],
    tool_project: Mapping[str, Any],
    tool_lock: Mapping[str, Any],
) -> list[PolicyFailure]:
    """Require exact native project pins and agreement with the frozen lock."""

    failures: list[PolicyFailure] = []
    # A table that is not a table, such as `project = "x"`, declares no pins.
    tool_pins = _direct_pins(
        as_mapping(tool_project.get("project")).get("dependencies")
    )
    build_pins = _direct_pins(
        as_mapping(tool_project.get("dependency-groups")).get("build")
    )
    acquisition_pins = _direct_pins(
        as_mapping(tool_project.get("dependency-groups")).get("acquisition-tests")
    )
    if not tool_pins or not build_pins or not acquisition_pins:
        failures.append(
            failure(
                "tooling-python-direct-pins",
                "Python tool and build direct dependencies must use unique exact pins",
                PYTHON_TOOL_PROJECT_PATH,
            )
        )
    versions = _lock_versions(tool_lock)
    failures.extend(
        failure(
            "tooling-python-lock",
            "reviewed Python direct dependency is absent or drifted in the tool lock",
            PYTHON_TOOL_LOCK_PATH,
        )
        for name, version in {
            **(tool_pins or {}),
            **(build_pins or {}),
            **(acquisition_pins or {}),
        }.items()
        if versions.get(name) != {version}
    )
    if (
        _direct_pins(as_mapping(project.get("build-system")).get("requires"))
        != build_pins
    ):
        failures.append(
            failure(
                "tooling-python-build-system",
                "project build-system requirements must match the reviewed build group",
                PYTHON_PROJECT_PATH,
            )
        )
    return failures


def _governed_pin_failures(
    repo_root: Path, project: Mapping[str, Any]
) -> list[PolicyFailure]:
    """Require the governed solver pin and hash-complete build constraints."""

    failures: list[PolicyFailure] = []
    dependencies = as_mapping(project.get("project")).get("dependencies", [])
    if not isinstance(dependencies, Iterable):
        # A scalar in place of the dependency array declares no dependency.
        dependencies = ()
    try:
        z3_requirements = [
            requirement
            for requirement in (
                Requirement(value) for value in dependencies if isinstance(value, str)
            )
            if requirement.name.lower() == "z3-solver"
        ]
    except InvalidRequirement:
        # A dependency that is not a requirement leaves the governed pin unverifiable.
        z3_requirements = []
    if len(z3_requirements) != 1 or str(z3_requirements[0].specifier) != "==4.16.0.0":
        failures.append(
            failure(
                "tooling-python-z3",
                "the governed Z3 dependency pin must remain exact",
                PYTHON_PROJECT_PATH,
            )
        )
    try:
        constraints_text = (repo_root / PYTHON_BUILD_CONSTRAINTS_PATH).read_text(
            encoding="utf-8"
        )
    except UnicodeDecodeError:
        constraints = None
    else:
        constraints = _constraint_records(constraints_text)
    recorded = {name: record[0] for name, record in (constraints or {}).items()}
    build_pins = _direct_pins(as_mapping(project.get("build-system")).get("requires"))
    hash_complete = (
        constraints is not None
        and bool(build_pins)
        and build_pins.items() <= recorded.items()
    )
    if not hash_complete:
        failures.append(
            failure(
                "tooling-python-build-constraints",
                "build constraints must be exact and hash-complete",
                PYTHON_BUILD_CONSTRAINTS_PATH,
            )
        )
    return failures


def _projection_generation_failures(repo_root: Path) -> list[PolicyFailure]:
    """Require the checked-in projections to match a fresh generation exactly."""

    try:
        projections_current = generate_python_closures(check=True, repo_root=repo_root)
    except (OSError, InvalidInputError):
        projections_current = False
    if projections_current:
        return []
    return [
        failure(
            "tooling-python-projection-generation",
            "Python closure projections must exactly match the reviewed lock authorities",
            "implementations/tooling/python/smoke",
        )
    ]


def consumer_dependency_failures(
    project: Mapping[str, Any], lock: Mapping[str, Any], *, repo_root: Path = REPO_ROOT
) -> list[PolicyFailure]:
    """Keep repository groups outside published extras and both runtime graphs."""
    failures: list[PolicyFailure] = []
    if set(
        as_mapping(as_mapping(project.get("project")).get("optional-dependencies"))
    ) != {"distributed"} or not {
        "dev",
        "docs",
    } <= set(as_mapping(project.get("dependency-groups"))):
        failures.append(
            failure(
                "tooling-python-project-groups",
                "only distributed may be published; dev and docs must be repository groups",
                PYTHON_PROJECT_PATH,
            )
        )
    forbidden = {"mcp", "httpx", "httpcore", "certifi"}
    try:
        full_version = reviewed_python_full_version("3.14", repo_root=repo_root)
        names = {
            str(package["name"])
            for platform in (
                "x86_64-unknown-linux-gnu",
                "aarch64-unknown-linux-gnu",
                "aarch64-apple-darwin",
            )
            for optional in (False, True)
            for package in locked_closure(
                lock,
                target_environment(
                    "3.14",
                    platform,
                    full_version=full_version,
                ),
                root_name="openrae-sdl",
                include_root_optional=optional,
            )
        }
    except (OSError, InvalidInputError):
        failures.append(
            failure(
                "tooling-python-consumer-dependencies",
                "consumer dependency graph could not be established",
                PYTHON_PROJECT_LOCK_PATH,
            )
        )
    else:
        if names & forbidden:
            failures.append(
                failure(
                    "tooling-python-consumer-dependencies",
                    "consumer graph contains a forbidden transport dependency",
                    PYTHON_PROJECT_LOCK_PATH,
                )
            )
    return failures


def python_closure_failures(
    repo_root: Path,
    documents: Mapping[str, Mapping[str, Any]],
    tracked_paths: Sequence[str],
) -> list[PolicyFailure]:
    """Validate the internal Python closure authorities without acquisition."""

    if not (repo_root / PYTHON_PROJECT_PATH).exists():
        return []
    authorities, blocking = _python_authorities(repo_root)
    if authorities is None:
        return blocking
    project, project_lock, tool_project, tool_lock = authorities
    profiles = documents.get(PROFILES_PATH)
    return [
        *_dependency_pin_failures(project, tool_project, tool_lock),
        *consumer_dependency_failures(project, project_lock, repo_root=repo_root),
        *_governed_pin_failures(repo_root, project),
        *(
            profile_semantic_failures(repo_root, profiles)
            if isinstance(profiles, Mapping)
            else []
        ),
        *_projection_generation_failures(repo_root),
        *_legacy_surface_failures(repo_root, tracked_paths),
    ]
