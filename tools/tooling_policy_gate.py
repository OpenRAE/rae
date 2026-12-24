"""Dependency-free launcher for the frozen development artifact policy gate."""

from __future__ import annotations

import json
import os
import platform
import re
import shutil
import stat
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path, PurePosixPath

from tools import REPO_ROOT
from tools.tooling_installed_tree import (
    SHA256_PATTERN,
    ArtifactPolicyError,
    LockedInstalledTree,
    locked_installed_tree,
)
from tools.tooling_oci_selection import LockedOciGraph, locked_oci_graph

# Evidence producers bind the validator that this launcher executes, including
# its shared policy readers and schema authorities, rather than only this file.
VALIDATION_SOURCE_PATHS = tuple(
    sorted(
        {
            *(path.relative_to(REPO_ROOT).as_posix() for path in (REPO_ROOT / "tools").glob("tooling_*.py")),
            *(
                path.relative_to(REPO_ROOT).as_posix()
                for path in (REPO_ROOT / "implementations/tooling/schemas").glob("*.json")
                # Selection validates artifact locks and profiles, not license evaluation.
                if path.name not in {"license-inventory.schema.json", "license-policy.schema.json"}
            ),
            "tools/__init__.py",
            "tools/check_tooling_artifact_policy.py",
            "tools/direct_launch.py",
            "tools/policy/checker_cli.py",
            "tools/policy/common.py",
            "tools/generate_python_closures.py",
            "tools/generate_python_closures_locks.py",
            "tools/python_closure_profiles.py",
            "implementations/tooling/python/pyproject.toml",
            "implementations/tooling/python/uv.lock",
        }
    )
)
_VALIDATOR_TIMEOUT_SECONDS = 180
_INVALID_SELECTION_RESPONSE = "development artifact policy failed before acquisition: invalid selection response"
_INVALID_HOST_RESPONSE = "development artifact policy failed before acquisition: invalid host selection response"
_SELECTION_REJECTED = "development artifact policy failed before acquisition: selection rejected"
# Every reviewed lock and host-profile identity is one token of these characters.
_SELECTION_IDENTITY = re.compile(r"[A-Za-z0-9][A-Za-z0-9._+-]*")
_VALIDATOR_INCOMPLETE = (
    "development artifact policy failed before acquisition: the frozen project validator could not complete"
)
_VALIDATOR_UNAVAILABLE = (
    "development artifact policy failed before acquisition: the frozen tool validator is unavailable"
)


@dataclass(frozen=True)
class LockedManifestEntry:
    path: str
    sha256: str
    size: int
    executable: bool = False


@dataclass(frozen=True)
class LockedArtifactSelection:
    artifact_id: str
    version: str
    platform_id: str
    profile_id: str
    repository: str
    release: str
    source_urls: tuple[str, ...]
    raw_manifest: tuple[LockedManifestEntry, ...]
    installed_manifest: tuple[LockedManifestEntry, ...]
    artifact_class: str = "generic-cli"
    policy_refs: tuple[str, ...] = ("artifact-integrity-v1",)
    installed_identity: tuple[tuple[str, str], ...] = ()
    locator_refs: tuple[str, ...] = ()
    installed_tree: LockedInstalledTree | None = None
    oci_graph: LockedOciGraph | None = None
    # The logical asset the reviewed release digest lives in. For an OCI image
    # that is the registry repository; `repository` stays the project's own URL.
    asset: str = ""


def _is_portable_manifest_path(path: str) -> bool:
    relative = PurePosixPath(path)
    return not (
        path != relative.as_posix()
        or relative.is_absolute()
        or "\\" in path
        or re.match(r"^[A-Za-z]:", path)
        or any(part in {"", ".", ".."} for part in relative.parts)
    )


def _locked_manifest_entry(value: object) -> LockedManifestEntry:
    if not isinstance(value, dict):
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid manifest entry")
    path = value.get("path")
    digest = value.get("sha256")
    size = value.get("size")
    executable = value.get("executable", False)
    if not isinstance(path, str) or not _is_portable_manifest_path(path):
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid manifest path")
    if not isinstance(digest, str) or SHA256_PATTERN.fullmatch(digest) is None:
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid manifest digest")
    if not isinstance(size, int) or isinstance(size, bool) or size < 1:
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid manifest size")
    if not isinstance(executable, bool):
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid executable intent")
    return LockedManifestEntry(path, digest, size, executable)


def _locked_installed_identity(value: object) -> tuple[tuple[str, str], ...]:
    """Return the closed installed identity of an image-class selection."""

    if not isinstance(value, dict):
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid installed identity")
    fields = ("implementation", "version", "abi", "target")
    entries = tuple((name, value.get(name)) for name in fields)
    if any(not isinstance(item, str) or not item for _, item in entries):
        raise ArtifactPolicyError("development artifact policy failed before acquisition: invalid installed identity")
    return tuple((name, str(item)) for name, item in entries)


def safe_tooling_cache_parent(repo_root: Path, target: Path, *, artifact_id: str) -> Path:
    """Create a fixed repository cache chain without following symlinks."""

    canonical_root = repo_root.resolve()
    try:
        parts = target.parent.relative_to(repo_root).parts
    except ValueError as exc:
        raise ArtifactPolicyError(f"{artifact_id} cache path escapes the repository") from exc
    current = canonical_root
    for part in parts:
        current /= part
        try:
            mode = current.lstat().st_mode
        except FileNotFoundError:
            try:
                current.mkdir()
                continue
            except FileExistsError:
                mode = current.lstat().st_mode
        if stat.S_ISLNK(mode) or not stat.S_ISDIR(mode):
            raise ArtifactPolicyError(f"unsafe {artifact_id} cache directory")
    return current


def host_platform_id() -> str:
    system = {"Linux": "linux", "Darwin": "macos"}.get(platform.system())
    machine = {
        "aarch64": "arm64",
        "amd64": "x86_64",
        "arm64": "arm64",
        "x86_64": "x86_64",
    }.get(platform.machine().lower())
    if system is None or machine is None:
        raise ArtifactPolicyError("development artifact policy does not support this host platform")
    return f"{system}-{machine}"


def _frozen_validator_command(policy_root: Path, *, offline: bool = False) -> list[str]:
    project_root = policy_root / "implementations" / "tooling" / "python"
    validator_python = project_root / ".venv" / "bin" / "python"
    validator = policy_root / "tools" / "check_tooling_artifact_policy.py"
    if not validator.is_file():
        raise ArtifactPolicyError(_VALIDATOR_UNAVAILABLE)
    if validator_python.is_file():
        return [str(validator_python), str(validator)]
    if offline:
        raise ArtifactPolicyError(_VALIDATOR_UNAVAILABLE)
    uv_executable = shutil.which("uv")
    if (
        uv_executable is None
        or not (project_root / "pyproject.toml").is_file()
        or not (project_root / "uv.lock").is_file()
    ):
        raise ArtifactPolicyError(_VALIDATOR_UNAVAILABLE)
    return [
        uv_executable,
        "run",
        "--project",
        str(project_root),
        "--frozen",
        "--no-default-groups",
        "python",
        str(validator),
    ]


def _current_interpreter_validator_command(policy_root: Path) -> list[str]:
    validator_python = Path(sys.executable)
    validator = policy_root / "tools" / "check_tooling_artifact_policy.py"
    if not validator_python.is_absolute() or not validator_python.is_file() or not validator.is_file():
        raise ArtifactPolicyError(
            "development artifact policy failed before acquisition: the active tool validator is unavailable"
        )
    return [str(validator_python), str(validator)]


def _validator_environment() -> dict[str, str]:
    """Pass process essentials, never ambient credentials or Python overrides."""
    environment = {key: os.environ[key] for key in ("HOME", "PATH", "TMPDIR", "UV_CACHE_DIR") if key in os.environ}
    environment.update(
        LC_ALL="C",
        LANG="C",
        UV_PYTHON_DOWNLOADS="never",
        UV_DEFAULT_INDEX="https://pypi.org/simple",
    )
    return environment


def _validator_response(validator_command: list[str], selection: dict[str, str]) -> str:
    """Run the frozen validator once for one selection and return its selection response."""

    # Only an identity that a reviewed lock can contain reaches the process boundary.
    if not all(_SELECTION_IDENTITY.fullmatch(identity) for identity in selection.values()):
        raise ArtifactPolicyError(_SELECTION_REJECTED)
    # The option=value form keeps each identity in its own validator option.
    options = [f"--{option}={identity}" for option, identity in selection.items()]
    try:
        proc = subprocess.run(
            [*validator_command, *options],
            cwd=REPO_ROOT,
            env=_validator_environment(),
            stdin=subprocess.DEVNULL,
            text=True,
            capture_output=True,
            check=False,
            timeout=_VALIDATOR_TIMEOUT_SECONDS,
        )
    except (OSError, UnicodeDecodeError, subprocess.SubprocessError) as exc:
        # UnicodeDecodeError: the validator response is not text in the locale encoding.
        raise ArtifactPolicyError(_VALIDATOR_INCOMPLETE) from exc
    if proc.returncode != 0:
        raise ArtifactPolicyError(_SELECTION_REJECTED)
    return proc.stdout


def _validator_stdout(
    validator_command: list[str],
    *,
    artifact_id: str,
    version: str,
    platform_id: str,
    profile_id: str,
) -> str:
    return _validator_response(
        validator_command,
        {
            "select-artifact": artifact_id,
            "version": version,
            "platform-id": platform_id,
            "profile-id": profile_id,
        },
    )


def _validator_host_stdout(validator_command: list[str], *, host_profile_id: str) -> str:
    return _validator_response(validator_command, {"select-host-profile": host_profile_id})


def _selection_document(payload: str, invalid_response: str = _INVALID_SELECTION_RESPONSE) -> dict[str, object]:
    try:
        selection = json.loads(payload)
    except (json.JSONDecodeError, UnicodeError) as exc:
        raise ArtifactPolicyError(invalid_response) from exc
    if not isinstance(selection, dict):
        raise ArtifactPolicyError(invalid_response)
    return selection


def _selection_from_document(  # NOSONAR -- closed-schema validation is intentionally explicit.
    selection: dict[str, object],
    profile_id: str,
) -> tuple[LockedArtifactSelection, object]:
    try:
        source = selection["source"]
        platform = selection["platform"]
        if not isinstance(source, dict) or not isinstance(platform, dict):
            raise ArtifactPolicyError(_INVALID_SELECTION_RESPONSE)
        raw_values = platform["raw_manifest"]
        source_urls = platform["source_urls"]
        locator_refs = source["locator_refs"]
        policy_refs = selection["policy_refs"]
        artifact_class = selection["artifact_class"]
        if (
            not isinstance(raw_values, list)
            or not isinstance(source_urls, list)
            or not all(isinstance(value, str) and value for value in source_urls)
            or not isinstance(locator_refs, list)
            or not all(isinstance(value, str) and value for value in locator_refs)
            or len(locator_refs) != len(source_urls)
            or not isinstance(policy_refs, list)
            or not all(isinstance(value, str) and value for value in policy_refs)
            or not isinstance(artifact_class, str)
            or not artifact_class
        ):
            raise ArtifactPolicyError(_INVALID_SELECTION_RESPONSE)
        raw_manifest = tuple(_locked_manifest_entry(item) for item in raw_values)
        # Only an OCI image is admitted by its immutable manifest digest and a
        # closed installed identity; every other class must keep an extracted
        # per-file installed manifest for its consumer to verify.
        if artifact_class == "oci-image":
            installed_identity = _locked_installed_identity(platform["installed_identity"])
            installed_manifest: tuple[LockedManifestEntry, ...] = ()
            oci_graph = locked_oci_graph(platform.get("oci_graph"))
        else:
            installed_identity = ()
            oci_graph = None
            installed_values = platform["installed_manifest"]
            if not isinstance(installed_values, list):
                raise ArtifactPolicyError(_INVALID_SELECTION_RESPONSE)
            installed_manifest = tuple(_locked_manifest_entry(item) for item in installed_values)
        result = LockedArtifactSelection(
            artifact_id=selection["artifact_id"],
            version=selection["version"],
            platform_id=platform["platform_id"],
            profile_id=profile_id,
            repository=source["repository"],
            release=source["release"],
            source_urls=tuple(source_urls),
            raw_manifest=raw_manifest,
            installed_manifest=installed_manifest,
            artifact_class=artifact_class,
            policy_refs=tuple(policy_refs),
            installed_identity=installed_identity,
            locator_refs=tuple(locator_refs),
            installed_tree=locked_installed_tree(platform.get("installed_tree")),
            oci_graph=oci_graph,
            asset=source["asset"],
        )
        selected_profile_ids = platform["profile_ids"]
    except KeyError as exc:
        raise ArtifactPolicyError(_INVALID_SELECTION_RESPONSE) from exc
    return result, selected_profile_ids


def _selection_is_valid(
    selection: LockedArtifactSelection,
    selected_profile_ids: object,
    *,
    artifact_id: str,
    version: str,
    platform_id: str,
    profile_id: str,
) -> bool:
    identity = (
        selection.artifact_id,
        selection.version,
        selection.platform_id,
        selection.profile_id,
    )
    expected_identity = (artifact_id, version, platform_id, profile_id)
    scalar_values = (
        selection.platform_id,
        selection.repository,
        selection.release,
        selection.asset,
        selection.artifact_class,
        *selection.source_urls,
        *selection.policy_refs,
    )
    required_collections = (
        selection.source_urls,
        selection.raw_manifest,
        # Exactly one installed shape is admitted: an extracted per-file manifest,
        # or the closed installed identity an OCI image is verified by.
        selection.installed_manifest or selection.installed_identity,
    )
    return all(
        (
            identity == expected_identity,
            isinstance(selected_profile_ids, list),
            isinstance(selected_profile_ids, list) and profile_id in selected_profile_ids,
            all(required_collections),
            bool(selection.policy_refs),
            all(isinstance(value, str) and value for value in scalar_values),
        )
    )


def load_tooling_artifact_selection(
    *,
    artifact_id: str,
    version: str,
    platform_id: str,
    profile_id: str,
    offline: bool = False,
) -> LockedArtifactSelection:
    """Load one reviewed lock selection before cache lookup or acquisition."""

    validator_command = (
        _frozen_validator_command(REPO_ROOT, offline=True) if offline else _frozen_validator_command(REPO_ROOT)
    )
    payload = _validator_stdout(
        validator_command,
        artifact_id=artifact_id,
        version=version,
        platform_id=platform_id,
        profile_id=profile_id,
    )
    result, selected_profile_ids = _selection_from_document(_selection_document(payload), profile_id)
    if not _selection_is_valid(
        result,
        selected_profile_ids,
        artifact_id=artifact_id,
        version=version,
        platform_id=platform_id,
        profile_id=profile_id,
    ):
        raise ArtifactPolicyError(_INVALID_SELECTION_RESPONSE)
    return result


def _load_tooling_host_profile_selection(  # NOSONAR -- closed response validation is deliberately explicit.
    host_profile_id: str,
    validator_command: list[str],
) -> dict[str, object]:
    payload = _validator_host_stdout(validator_command, host_profile_id=host_profile_id)
    selection = _selection_document(payload, _INVALID_HOST_RESPONSE)
    host = selection.get("host_profile")
    artifacts = selection.get("artifacts")
    policy_sha256 = selection.get("policy_sha256")
    if (
        not isinstance(host, dict)
        or host.get("host_profile_id") != host_profile_id
        or not isinstance(artifacts, list)
        or not artifacts
        or not all(isinstance(item, dict) for item in artifacts)
        or not isinstance(policy_sha256, str)
        or SHA256_PATTERN.fullmatch(policy_sha256) is None
    ):
        raise ArtifactPolicyError(_INVALID_HOST_RESPONSE)
    expected_ids = host.get("bootstrap_payload_ids")
    selected_ids = [item.get("artifact_id") for item in artifacts]
    if (
        not isinstance(expected_ids, list)
        or not all(isinstance(value, str) and value for value in expected_ids)
        or not all(isinstance(value, str) and value for value in selected_ids)
        or sorted(expected_ids) != sorted(selected_ids)
        or len(set(selected_ids)) != len(selected_ids)
    ):
        raise ArtifactPolicyError(_INVALID_HOST_RESPONSE)
    try:
        for artifact in artifacts:
            source = artifact["source"]
            platform_data = artifact["platform"]
            if not isinstance(source, dict) or not isinstance(platform_data, dict):
                raise ArtifactPolicyError(_INVALID_HOST_RESPONSE)
            raw_values = platform_data["raw_manifest"]
            installed_values = platform_data.get("installed_manifest", [])
            source_urls = platform_data["source_urls"]
            host_profile_ids = platform_data.get("host_profile_ids", [])
            policy_refs = artifact["policy_refs"]
            if (
                not isinstance(raw_values, list)
                or not isinstance(installed_values, list)
                or not isinstance(source_urls, list)
                or not source_urls
                or not all(isinstance(value, str) and value for value in source_urls)
                or not isinstance(host_profile_ids, list)
                or not all(isinstance(value, str) and value for value in host_profile_ids)
                or not isinstance(policy_refs, list)
                or not policy_refs
                or not all(isinstance(value, str) and value for value in policy_refs)
            ):
                raise ArtifactPolicyError(_INVALID_HOST_RESPONSE)
            raw_manifest = tuple(_locked_manifest_entry(item) for item in raw_values)
            installed_manifest = tuple(_locked_manifest_entry(item) for item in installed_values)
            installed_identity = platform_data.get("installed_identity")
            scalar_values = (
                artifact["artifact_id"],
                artifact["artifact_class"],
                artifact["version"],
                source["repository"],
                source["release"],
                platform_data["platform_id"],
                *source_urls,
                *policy_refs,
            )
            if (
                platform_data["platform_id"] != host.get("platform_id")
                or (host_profile_ids and host_profile_id not in host_profile_ids)
                or not raw_manifest
                or not (
                    installed_manifest
                    or isinstance(installed_identity, dict)
                    and installed_identity.get("version") == artifact["version"]
                )
                or not all(isinstance(value, str) and value for value in scalar_values)
            ):
                raise ArtifactPolicyError(_INVALID_HOST_RESPONSE)
    except (KeyError, ArtifactPolicyError):
        raise ArtifactPolicyError(_INVALID_HOST_RESPONSE) from None
    return selection


def load_tooling_host_profile_selection(host_profile_id: str) -> dict[str, object]:
    """Load one validated host selection through the frozen tooling project."""

    return _load_tooling_host_profile_selection(host_profile_id, _frozen_validator_command(REPO_ROOT))


def load_tooling_host_profile_selection_with_current_interpreter(
    host_profile_id: str,
) -> dict[str, object]:
    """Load one validated host selection through the active reviewed tool environment."""

    return _load_tooling_host_profile_selection(
        host_profile_id,
        _current_interpreter_validator_command(REPO_ROOT),
    )
