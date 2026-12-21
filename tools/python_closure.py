#!/usr/bin/env python3
"""Execute reviewed Python tool, build, and installed-smoke closure profiles."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import os
import subprocess
import sys
import tempfile
from collections.abc import Iterable, Iterator, Mapping, Sequence
from contextlib import contextmanager
from pathlib import Path
from typing import TypedDict, Unpack

from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.python_closure_profiles import (
    PythonClosureProfile,
    assert_runtime_matches_profile,
    closure_environment,
    load_python_closure_profile,
    load_wheelhouse_manifest,
)
from tools.python_closure_wheelhouse import (
    candidate_digest,
    operator_path,
    require_empty_destination,
    verify_wheelhouse,
)

_PUBLIC_CONTEXT = "python-public"
_REQUIRE_HASHES_OPTION = "--require-hashes"
_PYTHON_OPTION = "--python"
_OUT_DIR_OPTION = "--out-dir"


_CLIENT_FAILURE_CATEGORIES = (
    ("artifact integrity", ("hash", "digest")),
    ("authentication", ("auth", "credential", "unauthorized")),
    ("artifact availability", ("offline", "not found", "no matching")),
)


def _client_failure_category(diagnostic: str) -> str:
    for category, markers in _CLIENT_FAILURE_CATEGORIES:
        if any(marker in diagnostic for marker in markers):
            return category
    return "client execution"


@contextmanager
def _private_workspace(prefix: str) -> Iterator[Path]:
    """Hold one private temporary workspace; a host failure refuses as operational."""

    try:
        workspace = tempfile.TemporaryDirectory(prefix=prefix)
    except OSError as exc:
        raise OperationalError("Python closure private workspace could not be created") from exc
    try:
        yield Path(workspace.name)
    finally:
        try:
            workspace.cleanup()
        except OSError as exc:
            raise OperationalError("Python closure private workspace could not be removed") from exc


def _run(command: Sequence[str], *, cwd: Path, environment: Mapping[str, str]) -> None:
    try:
        completed = subprocess.run(
            list(command),
            cwd=cwd,
            env=dict(environment),
            text=True,
            capture_output=True,
            timeout=900,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise OperationalError("Python closure client could not execute") from exc
    except UnicodeDecodeError as exc:
        # Text mode decodes the client output strictly, so output that is not text cannot be classified.
        raise OperationalError("Python closure client output is not text") from exc
    if completed.returncode:
        category = _client_failure_category((completed.stderr or completed.stdout).lower())
        raise OperationalError(f"Python closure {category} failure (client exit code {completed.returncode})")


def _build(profile: PythonClosureProfile, source: Path, out_dir: Path, *, context_id: str) -> None:
    assert_runtime_matches_profile(profile)
    repo_root = profile.project_lock.parents[2].resolve()
    source = operator_path(source, purpose="candidate build source")
    out_dir = operator_path(out_dir, purpose="candidate build output")
    project_source = repo_root / "implementations" / "python"
    if source != project_source.resolve():
        raise InvalidInputError("candidate build source must be the reviewed Python project")
    if out_dir.is_relative_to(repo_root):
        raise InvalidInputError("candidate build output must be outside the checkout")
    require_empty_destination(out_dir, "candidate build output")
    try:
        out_dir.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        raise OperationalError("candidate build output could not be created") from exc
    with _private_workspace("raes-python-build-") as root:
        environment = closure_environment(
            profile,
            context_id=context_id,
            home=root / "home",
            cache_dir=root / "cache",
        )
        base = [
            "uv",
            "build",
            _PYTHON_OPTION,
            sys.executable,
            "--build-constraints",
            str(profile.build_constraints),
            _REQUIRE_HASHES_OPTION,
        ]
        _run(
            [*base, "--wheel", _OUT_DIR_OPTION, str(out_dir), str(source)],
            cwd=root,
            environment=environment,
        )
        _run(
            [*base, "--sdist", _OUT_DIR_OPTION, str(out_dir), str(source)],
            cwd=root,
            environment=environment,
        )
        sdists = sorted(out_dir.glob("openrae_sdl-*.tar.gz"))
        if len(sdists) != 1:
            raise OperationalError("constrained build did not produce exactly one source distribution")
        _run(
            [
                *base,
                "--wheel",
                _OUT_DIR_OPTION,
                str(out_dir / "from-sdist"),
                str(sdists[0]),
            ],
            cwd=root,
            environment=environment,
        )


def _admitted_smoke_paths(
    repo_root: Path,
    candidate: Path,
    environment_dir: Path,
    wheelhouse: Path | None,
) -> tuple[Path, Path, Path | None]:
    """Admit every operator-supplied smoke path before any artifact is read."""

    candidate = operator_path(candidate, purpose="smoke candidate")
    environment_dir = operator_path(environment_dir, purpose="smoke environment")
    wheelhouse = None if wheelhouse is None else operator_path(wheelhouse, purpose="smoke wheelhouse")
    if candidate.is_relative_to(repo_root):
        raise InvalidInputError("smoke candidate must be outside the checkout")
    if environment_dir.is_relative_to(repo_root):
        raise InvalidInputError("smoke environment must be outside the checkout")
    candidate_digest(candidate)
    require_empty_destination(environment_dir, "smoke environment")
    return candidate, environment_dir, wheelhouse


def consumer_requirements(profile: PythonClosureProfile, candidate: Path, configuration: str) -> str:
    """Select hash-pinned runtime lines for one consumer configuration."""
    import tomllib

    from packaging.utils import canonicalize_name

    from tools.generate_python_closures import reviewed_python_full_version
    from tools.generate_python_closures_locks import target_environment
    from tools.release_evidence_sbom import (
        declared_roots,
        resolve_closure,
        wheel_metadata,
    )

    if configuration not in {"base", "distributed"}:
        raise InvalidInputError("unknown consumer configuration")
    root = profile.project_lock.parents[2]
    markers = target_environment(
        profile.python_version,
        profile.platform,
        full_version=reviewed_python_full_version(profile.python_version, repo_root=root),
    )
    lock = tomllib.loads(profile.project_lock.read_text())
    roots = declared_roots(
        wheel_metadata(candidate),
        markers,
        () if configuration == "base" else ("distributed",),
    )
    selected = resolve_closure(lock, markers, [r for requirements in roots.values() for r in requirements])
    lines = [
        line
        for line in profile.smoke_requirements.read_text().splitlines()
        if canonicalize_name(line.split("==", 1)[0]) in selected
    ]
    if len(lines) != len(selected):
        raise InvalidInputError("consumer requirements are absent from reviewed hashes")
    return "\n".join(lines) + "\n"


class SmokeResultPaths(TypedDict, total=False):
    result_path: Path | None
    subject: Path | None


def _smoke(
    profile: PythonClosureProfile,
    candidate: Path,
    environment_dir: Path,
    *,
    wheelhouse: Path | None,
    offline: bool,
    configuration: str = "distributed",
    **result_paths: Unpack[SmokeResultPaths],
) -> None:
    result_path = result_paths.get("result_path")
    subject = result_paths.get("subject")
    assert_runtime_matches_profile(profile)
    repo_root = profile.project_lock.parents[2].resolve()
    candidate, environment_dir, wheelhouse = _admitted_smoke_paths(
        repo_root,
        candidate,
        environment_dir,
        wheelhouse,
    )
    context_id = _PUBLIC_CONTEXT
    dependency_legal_evidence = _smoke_dependency_evidence(
        profile, candidate, wheelhouse, offline, configuration, repo_root
    )
    with _private_workspace("raes-python-smoke-") as root:
        environment = closure_environment(
            profile,
            context_id=context_id,
            home=root / "home",
            cache_dir=root / "cache",
        )
        if offline:
            environment["UV_OFFLINE"] = "1"
        _run(
            [
                "uv",
                "venv",
                "--no-project",
                _PYTHON_OPTION,
                sys.executable,
                str(environment_dir),
            ],
            cwd=root,
            environment=environment,
        )
        scripts = environment_dir / ("Scripts" if os.name == "nt" else "bin")
        python = scripts / ("python.exe" if os.name == "nt" else "python")
        requirements = root / "consumer-requirements.txt"
        requirements.write_text(consumer_requirements(profile, candidate, configuration))
        _install_smoke_candidate(python, requirements, candidate, wheelhouse, offline, root, environment)

        import tomllib

        from tools.generate_python_closures import reviewed_python_full_version
        from tools.generate_python_closures_locks import target_environment
        from tools.release_evidence_sbom import (
            observed_installation,
            reconcile_runtime_closure,
            wheel_metadata,
        )

        reconcile_runtime_closure(
            wheel_metadata(candidate),
            lock=tomllib.loads(profile.project_lock.read_text()),
            installed_versions=observed_installation(environment_dir),
            environment=target_environment(
                profile.python_version,
                profile.platform,
                full_version=reviewed_python_full_version(profile.python_version, repo_root=repo_root),
            ),
            extras=() if configuration == "base" else ("distributed",),
        )

        if offline:
            import json

            from tools.consumer_verification import (
                RESULT_FILENAME,
                passing_result,
                run_consumer_probes,
            )

            run_consumer_probes(python, scripts, cwd=root, environment=environment)
            from tools.license_inventory import read_inventory
            from tools.license_runtime import validate_dependency_legal_evidence

            validate_dependency_legal_evidence(
                read_inventory(repo_root),
                observed_installation(environment_dir),
                dependency_legal_evidence,
                profile=profile.profile_id,
            )
            result = passing_result(
                subject or candidate,
                candidate,
                profile.profile_id,
                configuration,
                observed_installation(environment_dir),
                dependency_legal_evidence=dependency_legal_evidence,
            )
            destination = result_path or environment_dir / RESULT_FILENAME
            destination.write_text(json.dumps(result, sort_keys=True) + "\n", encoding="utf-8")


def _materialize(profile: PythonClosureProfile, wheelhouse: Path) -> None:
    """Materialize exact exported wheels without granting resolver authority."""

    from tools.generate_python_closures import platform_tags

    wheelhouse = operator_path(wheelhouse, purpose="wheelhouse destination")
    require_empty_destination(wheelhouse, "wheelhouse destination")
    try:
        wheelhouse.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        raise OperationalError("wheelhouse destination could not be created") from exc
    command = [
        sys.executable,
        "-m",
        "pip",
        "download",
        "--disable-pip-version-check",
        "--no-deps",
        "--only-binary",
        ":all:",
        _REQUIRE_HASHES_OPTION,
        "--requirement",
        str(profile.smoke_requirements),
        "--dest",
        str(wheelhouse),
        "--python-version",
        profile.python_version.replace(".", ""),
        "--implementation",
        "cp",
        "--abi",
        profile.abi,
    ]
    for platform_tag in platform_tags(profile.platform):
        command.extend(["--platform", platform_tag])
    with _private_workspace("raes-python-materialize-") as root:
        environment = closure_environment(
            profile,
            context_id=_PUBLIC_CONTEXT,
            home=root / "home",
            cache_dir=root / "cache",
        )
        environment.update(
            {
                "PIP_CONFIG_FILE": os.devnull,
                "PIP_DISABLE_PIP_VERSION_CHECK": "1",
                "PIP_INDEX_URL": "https://pypi.org/simple",
                "PIP_NO_CACHE_DIR": "1",
                "PIP_NO_INPUT": "1",
            }
        )
        _run(command, cwd=root, environment=environment)
    verify_wheelhouse(wheelhouse, load_wheelhouse_manifest(profile))


def parse_args(argv: Iterable[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="operation", required=True)
    for operation in (
        "build",
        "manifest-show",
        "materialize",
        "smoke",
        "wheelhouse-verify",
    ):
        child = subparsers.add_parser(operation)
        child.add_argument("--profile", required=True)
        if operation == "build":
            child.add_argument("--source", type=Path, default=REPO_ROOT / "implementations" / "python")
            child.add_argument(_OUT_DIR_OPTION, type=Path, required=True)
            child.add_argument("--context", default=_PUBLIC_CONTEXT)
        elif operation == "smoke":
            child.add_argument("--candidate", type=Path, required=True)
            child.add_argument("--environment", type=Path, required=True)
            child.add_argument("--wheelhouse", type=Path)
            child.add_argument("--offline", action="store_true")
            child.add_argument("--result", type=Path)
            child.add_argument("--subject", type=Path)
            child.add_argument(
                "--configuration",
                choices=("base", "distributed"),
                default="distributed",
            )
        elif operation in {"materialize", "wheelhouse-verify"}:
            child.add_argument("--wheelhouse", type=Path, required=True)
    return parser.parse_args(list(argv) if argv is not None else None)


def _dispatch(args: argparse.Namespace) -> None:
    profile = load_python_closure_profile(REPO_ROOT, args.profile)
    if args.operation == "build":
        _build(profile, args.source, args.out_dir, context_id=args.context)
    elif args.operation == "smoke":
        _smoke(
            profile,
            args.candidate,
            args.environment,
            wheelhouse=args.wheelhouse,
            offline=args.offline,
            configuration=args.configuration,
            result_path=args.result,
            subject=args.subject,
        )
    elif args.operation == "materialize":
        _materialize(profile, args.wheelhouse)
    elif args.operation == "manifest-show":
        try:
            manifest = profile.wheelhouse_manifest.read_bytes()
        except OSError as exc:
            raise OperationalError("the reviewed wheelhouse manifest could not be read") from exc
        sys.stdout.buffer.write(manifest)
    else:
        admitted = operator_path(args.wheelhouse, purpose="wheelhouse")
        verify_wheelhouse(admitted, load_wheelhouse_manifest(profile))


def main(argv: Iterable[str] | None = None) -> int:
    args = parse_args(argv)
    try:
        _dispatch(args)
    except (InvalidInputError, OperationalError) as exc:
        print(f"python-closure: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(run_application(main))


def _smoke_dependency_evidence(
    profile: PythonClosureProfile,
    candidate: Path,
    wheelhouse: Path | None,
    offline: bool,
    configuration: str,
    repo_root: Path,
) -> dict[str, object]:
    dependency_legal_evidence = {}
    if offline:
        if wheelhouse is None:
            raise InvalidInputError("offline smoke requires a verified wheelhouse")
        verify_wheelhouse(wheelhouse, load_wheelhouse_manifest(profile))
        from tools.license_inventory import read_inventory
        from tools.license_runtime import reconcile_dependency_wheels

        names = {
            line.split("==", 1)[0] for line in consumer_requirements(profile, candidate, configuration).splitlines()
        }
        from packaging.utils import parse_wheel_filename

        selected_wheels = [p for p in wheelhouse.glob("*.whl") if str(parse_wheel_filename(p.name)[0]) in names]
        dependency_legal_evidence = reconcile_dependency_wheels(read_inventory(repo_root), selected_wheels)
    return dependency_legal_evidence


def _install_smoke_candidate(
    python: Path,
    requirements: Path,
    candidate: Path,
    wheelhouse: Path | None,
    offline: bool,
    root: Path,
    environment: Mapping[str, str],
) -> None:
    install = [
        "uv",
        "pip",
        "install",
        _PYTHON_OPTION,
        str(python),
        "--requirements",
        str(requirements),
        _REQUIRE_HASHES_OPTION,
        "--only-binary",
        ":all:",
    ]
    if offline and wheelhouse is not None:
        install.extend(["--offline", "--no-index", "--find-links", str(wheelhouse)])
    _run(install, cwd=root, environment=environment)
    _run(
        [
            "uv",
            "pip",
            "install",
            _PYTHON_OPTION,
            str(python),
            "--no-deps",
            str(candidate),
        ],
        cwd=root,
        environment=environment,
    )
