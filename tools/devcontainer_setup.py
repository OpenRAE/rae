#!/usr/bin/env python3
"""Prepare a development container checkout in one idempotent, fail-closed step.

The dev-container lifecycle runs this once the checkout is mounted, so a
contributor opens the repository and starts work. It composes the reviewed
routes and adds no acquisition of its own: the locked uv, CPython, and Go payloads
come from `tools.bootstrap_profile`, the project environments from the frozen
`uv.lock` files, and the generic CLI tools from their verified installers.

The cache volume is disposable and never trusted. Every run re-verifies each
cached archive against the lock, fetches only what is missing or wrong, and
rebuilds the installed clients in a staging directory that atomically replaces
the previous kit, so a tampered or interrupted cache cannot leak into use.
"""

from __future__ import annotations

import argparse
import fcntl
import os
import shutil
import subprocess
import sys
import tempfile
from collections.abc import Callable, Iterator, Mapping, Sequence
from contextlib import contextmanager, suppress
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[1]
RAES_PACKAGES_ROOT = REPO_ROOT / "implementations" / "python" / "packages"
for _source_root in (REPO_ROOT, RAES_PACKAGES_ROOT):
    if str(_source_root) not in sys.path:
        sys.path.insert(0, str(_source_root))

from raes_contracts.errors import InvalidInputError, OperationalError  # noqa: E402
from raes_contracts.operational_logging import run_application  # noqa: E402

CURRENT_LINK_NAME = "current"
_TOOLING_PROJECT = "implementations/tooling/python"
_PROJECTS = (
    ("implementations/python", ("--all-extras", "--frozen")),
    (_TOOLING_PROJECT, ("--frozen", "--no-default-groups")),
)
_SUBPROCESS_TIMEOUT_SECONDS = 1800
_SHEBANG_READ_LIMIT = 512
_VENV_INTERPRETER_SUFFIX = "/.venv/bin/python"


class DevcontainerSetupError(OperationalError):
    """A setup step failed; the message is safe to show to the contributor."""


def default_kit_root() -> Path:
    cache_home = os.environ.get("XDG_CACHE_HOME")
    if not cache_home:
        try:
            home = Path.home()
        except RuntimeError as exc:
            # Path.home() raises RuntimeError when neither HOME nor the user database names a home directory.
            raise DevcontainerSetupError("the user cache directory could not be determined") from exc
        cache_home = str(home / ".cache")
    return Path(cache_home) / "raes-bootstrap"


def container_host_profile_id(repo_root: Path, platform_id: str) -> str:
    """Return the one reviewed container host profile qualified for this platform."""

    from tools.tooling_artifact_policy_common import (
        PROFILES_PATH,
        normalize_platform_id,
        read_tooling_document,
    )

    profiles = read_tooling_document(repo_root, PROFILES_PATH)
    matches = [
        str(host["host_profile_id"])
        for host in profiles.get("host_profiles", [])
        if isinstance(host, Mapping)
        and isinstance(host.get("base_image_artifact_ref"), str)
        and normalize_platform_id(str(host.get("platform_id", ""))) == normalize_platform_id(platform_id)
    ]
    if len(matches) != 1:
        raise DevcontainerSetupError(f"no reviewed development container profile is qualified for {platform_id}")
    return matches[0]


_PAYLOAD_IMPLEMENTATIONS = ("CPython", "uv", "go")


def _payload_ids(artifacts: Sequence[Mapping[str, Any]]) -> tuple[str, str, str]:
    """Identify the locked CPython, uv, and Go payloads by their installed identity, not by name."""

    by_implementation: dict[str, list[str]] = {name: [] for name in _PAYLOAD_IMPLEMENTATIONS}
    for artifact in artifacts:
        identity = artifact.get("platform", {}).get("installed_identity", {})
        if isinstance(identity, Mapping) and identity.get("implementation") in by_implementation:
            by_implementation[str(identity["implementation"])].append(str(artifact["artifact_id"]))
    if any(len(ids) != 1 for ids in by_implementation.values()):
        raise DevcontainerSetupError(
            "the container host profile must select exactly one CPython, one uv, and one Go payload"
        )
    return by_implementation["CPython"][0], by_implementation["uv"][0], by_implementation["go"][0]


def prepare_kit(host_profile_id: str, kit_root: Path) -> dict[str, str]:
    """Rebuild the verified uv, CPython, and Go clients, reusing only archives that still verify."""

    from tools import bootstrap_profile
    from tools.tooling_policy_gate import (
        load_tooling_host_profile_selection_with_current_interpreter,
    )

    selection = load_tooling_host_profile_selection_with_current_interpreter(host_profile_id)
    artifacts = {str(item["artifact_id"]): item for item in selection["artifacts"]}
    python_id, uv_id, go_id = _payload_ids(list(artifacts.values()))
    try:
        kit_root.parent.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        raise DevcontainerSetupError("the bootstrap kit directory could not be created") from exc
    bootstrap_profile.require_private_kit(kit_root.parent)
    # The whole rebuild holds the kit lock; an interrupted swap is recovered before the cache lookup (#2080).
    with _kit_lock(kit_root):
        _recover_kit(kit_root)
        try:
            staging = Path(tempfile.mkdtemp(prefix=".raes-bootstrap-staging-", dir=kit_root.parent))
        except OSError as exc:
            raise DevcontainerSetupError("the bootstrap kit staging directory could not be created") from exc
        try:
            missing = _stage_cached_archives(kit_root, staging, artifacts, (python_id, uv_id, go_id))
            if missing:
                bootstrap_profile.fetch_bootstrap_payloads(host_profile_id, staging, missing)
            bootstrap_profile.install_uv_payload(host_profile_id, staging, uv_id)
            python = bootstrap_profile.install_python_payload(host_profile_id, staging, python_id)
            go = bootstrap_profile.install_go_payload(host_profile_id, staging, go_id)
            try:
                (staging / "python" / CURRENT_LINK_NAME).symlink_to(Path(python["path"]).name, target_is_directory=True)
                (staging / "go" / CURRENT_LINK_NAME).symlink_to(Path(go["path"]).name, target_is_directory=True)
            except OSError as exc:
                raise DevcontainerSetupError("the bootstrap kit toolchain links could not be created") from exc
            _replace_kit(staging, kit_root)
        except BaseException:
            shutil.rmtree(staging, ignore_errors=True)
            raise
    return {
        "host_profile_id": host_profile_id,
        "python": python_id,
        "uv": uv_id,
        "go": go_id,
        "fetched": ",".join(missing),
    }


def _stage_cached_archives(
    kit_root: Path, staging: Path, artifacts: Mapping[str, Any], artifact_ids: Sequence[str]
) -> list[str]:
    """Copy each cached archive that still verifies into staging from its verified stream; return the rest."""

    from tools import bootstrap_profile

    missing: list[str] = []
    for artifact_id in artifact_ids:
        raw = artifacts[artifact_id]["platform"]["raw_manifest"][0]
        relative = Path("archives") / artifact_id / raw["path"]
        try:
            # The cache volume is never trusted; an archive that cannot be read is fetched again.
            source = bootstrap_profile.open_verified_archive(kit_root / relative, raw)
        except OSError:
            source = None
        if source is None:
            missing.append(artifact_id)
            continue
        with source:
            try:
                (staging / relative).parent.mkdir(parents=True, exist_ok=True)
                flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC
                with os.fdopen(os.open(staging / relative, flags, 0o600), "wb") as target:
                    shutil.copyfileobj(source, target)
            except OSError as exc:
                raise DevcontainerSetupError("a cached bootstrap archive could not be copied into staging") from exc
    return missing


def _previous_kit(kit_root: Path) -> Path:
    return kit_root.with_name(f".{kit_root.name}-previous")


def _recover_kit(kit_root: Path) -> None:
    """Restore a previous kit that an interrupted replacement left without a live kit, then drop any other."""

    previous = _previous_kit(kit_root)
    try:
        if not _present(kit_root) and _present(previous):
            previous.rename(kit_root)
    except OSError as exc:
        raise DevcontainerSetupError("the bootstrap kit could not be replaced") from exc
    shutil.rmtree(previous, ignore_errors=True)


def _replace_kit(staging: Path, kit_root: Path) -> None:
    """Swap the new kit into place; the caller holds the kit lock that the Go setup shares (#2080).

    A previous kit that an interrupted replacement left without a live kit is
    restored first; a failed swap restores the previous kit.
    """

    previous = _previous_kit(kit_root)
    _recover_kit(kit_root)
    had_kit = _present(kit_root)
    try:
        if had_kit:
            kit_root.rename(previous)
    except OSError as exc:
        raise DevcontainerSetupError("the bootstrap kit could not be replaced") from exc
    try:
        staging.rename(kit_root)
    except OSError as exc:
        if had_kit:
            with suppress(OSError):
                previous.rename(kit_root)
        raise DevcontainerSetupError("the bootstrap kit could not be replaced") from exc
    shutil.rmtree(previous, ignore_errors=True)


def _present(path: Path) -> bool:
    return path.exists() or path.is_symlink()


@contextmanager
def _kit_lock(kit_root: Path) -> Iterator[None]:
    """Hold the exclusive replacement lock of one kit."""

    lock_path = kit_root.with_name(f".{kit_root.name}.lock")
    try:
        descriptor = os.open(lock_path, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
    except OSError as exc:
        raise DevcontainerSetupError("the bootstrap kit could not be replaced") from exc
    try:
        try:
            fcntl.flock(descriptor, fcntl.LOCK_EX)
        except OSError as exc:
            raise DevcontainerSetupError("the bootstrap kit could not be replaced") from exc
        yield
    finally:
        os.close(descriptor)


def _run(argv: Sequence[str], repo_root: Path, environment: Mapping[str, str]) -> None:
    try:
        completed = subprocess.run(  # noqa: S603 - fixed argv built from reviewed constants
            list(argv),
            cwd=repo_root,
            env=dict(environment),
            stdin=subprocess.DEVNULL,
            check=False,
            timeout=_SUBPROCESS_TIMEOUT_SECONDS,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        raise DevcontainerSetupError(f"`{' '.join(argv[:3])}` could not run") from exc
    if completed.returncode != 0:
        raise DevcontainerSetupError(f"`{' '.join(argv)}` failed with exit code {completed.returncode}")


def environment_is_relocated(venv: Path) -> bool:
    """Report whether a virtual environment's console scripts name another path.

    A checkout carries its environments, and their console scripts record the
    absolute path of the environment that built them. Mounting one checkout at a
    second path therefore leaves scripts that cannot start. `uv sync` reports such
    an environment as already satisfying the lock, so setup finds and discards it.
    """

    expected = f"#!{venv / 'bin' / 'python'}"
    try:
        entries = sorted((venv / "bin").iterdir())
    except OSError:
        return False
    for script in entries:
        if script.is_symlink() or not script.is_file():
            continue
        try:
            with script.open("rb") as handle:
                shebang = handle.readline(_SHEBANG_READ_LIMIT).decode("utf-8", "replace").strip()
        except OSError:
            continue
        if shebang.endswith(_VENV_INTERPRETER_SUFFIX) and shebang != expected:
            return True
    return False


def sync_projects(repo_root: Path, kit_root: Path) -> None:
    uv = kit_root / "bin" / "uv"
    environment = {
        **os.environ,
        "UV_PYTHON": str(kit_root / "python" / CURRENT_LINK_NAME / "bin" / "python3"),
        "UV_PYTHON_DOWNLOADS": "never",
    }
    for project, options in _PROJECTS:
        venv = repo_root / project / ".venv"
        if environment_is_relocated(venv):
            try:
                shutil.rmtree(venv)
            except OSError as exc:
                raise DevcontainerSetupError("a relocated project environment could not be removed") from exc
        _run([str(uv), "sync", "--project", project, *options], repo_root, environment)


def install_generic_tools(repo_root: Path, kit_root: Path) -> None:
    """Verify generic tools inside the frozen tooling environment that supplies filelock."""

    _run(
        [
            str(kit_root / "bin" / "uv"),
            "run",
            "--project",
            _TOOLING_PROJECT,
            "--frozen",
            "--no-default-groups",
            "python",
            "-m",
            "tools.bootstrap_profile",
            "generic-tools",
        ],
        repo_root,
        {**os.environ, "UV_PYTHON_DOWNLOADS": "never"},
    )


def install_git_hooks(repo_root: Path, kit_root: Path) -> str:
    """Install configured hooks unless the checkout cannot hold them."""

    try:
        git_dir = subprocess.run(  # noqa: S603 - fixed argv
            ["git", "rev-parse", "--path-format=absolute", "--git-common-dir"],
            cwd=repo_root,
            capture_output=True,
            text=True,
            stdin=subprocess.DEVNULL,
            check=False,
            timeout=60,
        )
    # Git that cannot start or exceeds its deadline, or a reported path that is not UTF-8 text
    # (text mode decodes strictly), leaves the git directory unknown.
    except (OSError, subprocess.SubprocessError, UnicodeDecodeError) as exc:
        raise DevcontainerSetupError("the checkout's git directory could not be resolved") from exc
    common_dir = Path(git_dir.stdout.strip()) if git_dir.returncode == 0 else None
    if common_dir is None or not common_dir.is_dir():
        return "skipped: the checkout's git directory is not inside the container"
    environment = {**os.environ, "UV_PYTHON_DOWNLOADS": "never"}
    _run(
        [
            str(kit_root / "bin" / "uv"),
            "run",
            "--project",
            _TOOLING_PROJECT,
            "--frozen",
            "--no-default-groups",
            "pre-commit",
            "install",
        ],
        repo_root,
        environment,
    )
    return "installed"


def setup(repo_root: Path = REPO_ROOT, *, kit_root: Path | None = None) -> None:
    from tools.tooling_policy_gate import host_platform_id

    kit_root = kit_root or default_kit_root()
    platform_id = host_platform_id()
    print(f"RAES development container setup ({platform_id})", flush=True)
    host_profile_id = _step(
        "Resolving the reviewed container profile",
        lambda: container_host_profile_id(repo_root, platform_id),
    )
    _step(
        "Verifying locked uv, CPython, and Go",
        lambda: prepare_kit(host_profile_id, kit_root),
    )
    _step(
        "Syncing the locked project environments",
        lambda: sync_projects(repo_root, kit_root),
    )
    _step(
        "Verifying locked Conftest, Gitleaks, OSV-Scanner, and Vale",
        lambda: install_generic_tools(repo_root, kit_root),
    )
    hooks = _step("Installing git hooks", lambda: install_git_hooks(repo_root, kit_root))
    print(
        f"Ready. Git hooks: {hooks}. Run `nox -l` for optional checks; full verification runs in CI/CD.",
        flush=True,
    )


def _step[Result](label: str, action: Callable[[], Result]) -> Result:
    print(f"==> {label}", flush=True)
    return action()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.parse_args(argv)
    try:
        setup()
    # Setup steps, the artifact policy gate and the tool installers raise OperationalError;
    # the reviewed profile and payload refusals raise InvalidInputError.
    except (InvalidInputError, OperationalError) as exc:
        print(f"devcontainer-setup: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(run_application(main))
