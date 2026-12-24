"""Verified, concurrent-safe local installation for reviewed development tools."""

from __future__ import annotations

import errno
import grp
import io
import os
import platform
import pwd
import re
import shutil
import stat
import subprocess
import tarfile
import tempfile
import uuid
import zipfile
from collections.abc import Callable, Iterable, Iterator, Mapping
from contextlib import contextmanager, suppress
from dataclasses import dataclass
from pathlib import Path, PurePosixPath
from typing import Protocol

from raes_contracts.digests import sha256_hasher, sha256_hex
from raes_contracts.errors import OperationalError
from raes_contracts.json_serialization import sorted_json_text

from tools import tooling_policy_gate

INSTALLATION_POLICY_ID = "install-v1"
_UNSAFE_ARCHIVE_MEMBER = "tool-installation: unsafe-archive-member"
_ARCHIVE_SIZE_LIMIT = "tool-installation: archive-size-limit"
MAX_ARCHIVE_MEMBERS = 1024
MAX_ARCHIVE_PATH_BYTES = 1024
MAX_ARCHIVE_PATH_DEPTH = 16
MAX_ARCHIVE_MEMBER_BYTES = 256 * 1024 * 1024
MAX_ARCHIVE_EXPANDED_BYTES = 512 * 1024 * 1024
LOCK_TIMEOUT_SECONDS = 120


class ToolInstallationError(OperationalError):
    """A reviewed tool could not be admitted, installed or reverified in its private tree.

    The message is one stable ``tool-installation: <reason>`` code without
    filesystem details.
    """


class ManifestEntry(Protocol):
    path: str
    sha256: str
    size: int
    executable: bool


class ArtifactSelection(Protocol):
    artifact_id: str
    platform_id: str
    policy_refs: tuple[str, ...]
    raw_manifest: tuple[ManifestEntry, ...]
    installed_manifest: tuple[ManifestEntry, ...]


def has_bounded_utf8_form(value: str, limit: int) -> bool:
    """Return whether a name has a UTF-8 form of at most ``limit`` bytes.

    A string with an unpaired surrogate has no UTF-8 form, so it is never a portable name.
    """

    try:
        return len(value.encode("utf-8")) <= limit
    except UnicodeEncodeError:
        return False


def _portable_path(value: str) -> PurePosixPath:
    path = PurePosixPath(value)
    if (
        not value
        or not path.parts
        or value != path.as_posix()
        or path.is_absolute()
        or "\\" in value
        or re.match(r"^[A-Za-z]:", value)
        or not has_bounded_utf8_form(value, MAX_ARCHIVE_PATH_BYTES)
        or len(path.parts) > MAX_ARCHIVE_PATH_DEPTH
        or any(part in {"", ".", ".."} for part in path.parts)
    ):
        raise ToolInstallationError(_UNSAFE_ARCHIVE_MEMBER)
    return path


def installed_manifest_identity(entries: Iterable[ManifestEntry]) -> str:
    """Return the canonical installed-tree identity selected by the lock."""

    payload = sorted(
        (
            {
                "executable": entry.executable,
                "path": _portable_path(entry.path).as_posix(),
                "sha256": entry.sha256,
                "size": entry.size,
            }
            for entry in entries
        ),
        key=lambda entry: entry["path"],
    )
    encoded = sorted_json_text(payload).encode()
    return sha256_hex(encoded)


_TOOLING_CACHE = Path(".cache", "raes-sdl", "tooling")


def legacy_binary_path(repo_root: Path, artifact_id: str, version: str) -> Path:
    """Return the legacy per-version cache path of a single-binary tool; installation moves a binary found there."""

    return repo_root / _TOOLING_CACHE / artifact_id / version / artifact_id


def default_installation_root(repo_root: Path) -> Path:
    """Return the explicit per-checkout private installation namespace."""

    return repo_root / _TOOLING_CACHE / "installations"


def _safe_component(value: str) -> str:
    if re.fullmatch(r"[a-z0-9][a-z0-9._-]*", value) is None:
        raise ToolInstallationError("tool-installation: invalid-selection")
    return value


def installation_policy_identity(installation_policy: str, policy_refs: Iterable[str]) -> str:
    """Return the digest that binds an installation tree to its installation policy and lock policy refs."""

    encoded = sorted_json_text(
        {
            "installation_policy": installation_policy,
            "policy_refs": list(policy_refs),
        }
    ).encode()
    return sha256_hex(encoded)


def _policy_identity(selection: ArtifactSelection) -> str:
    return installation_policy_identity(INSTALLATION_POLICY_ID, selection.policy_refs)


def installation_tree_path(installation_root: Path, selection: ArtifactSelection) -> Path:  # NOSONAR
    """Return the content-addressed tree path for a validated selection."""

    manifests = (*selection.raw_manifest, *selection.installed_manifest)
    installed_paths = [entry.path for entry in selection.installed_manifest]
    if (
        len(selection.raw_manifest) != 1
        or not selection.installed_manifest
        or len(installed_paths) != len(set(installed_paths))
        or sum(entry.executable is True for entry in selection.installed_manifest) != 1
        or not selection.policy_refs
        or not all(isinstance(reference, str) and reference for reference in selection.policy_refs)
        or any(
            not isinstance(entry.path, str)
            or not isinstance(entry.sha256, str)
            or re.fullmatch(r"[0-9a-f]{64}", entry.sha256) is None
            or not isinstance(entry.size, int)
            or isinstance(entry.size, bool)
            or entry.size < 1
            or entry.size > MAX_ARCHIVE_EXPANDED_BYTES
            or not isinstance(entry.executable, bool)
            for entry in manifests
        )
    ):
        raise ToolInstallationError("tool-installation: invalid-selection")
    for entry in manifests:
        _portable_path(entry.path)
    return (
        installation_root
        / _safe_component(selection.artifact_id)
        / _safe_component(selection.platform_id)
        / selection.raw_manifest[0].sha256
        / INSTALLATION_POLICY_ID
        / _policy_identity(selection)
        / installed_manifest_identity(selection.installed_manifest)
    )


def _executable_entry(selection: ArtifactSelection) -> ManifestEntry:
    return next(entry for entry in selection.installed_manifest if entry.executable)


def _archive_member_path(member: tarfile.TarInfo, seen: set[PurePosixPath], files: set[PurePosixPath]) -> PurePosixPath:
    path = _portable_path(member.name)
    if path in seen:
        raise ToolInstallationError("tool-installation: duplicate-archive-member")
    if any(parent in files for parent in path.parents) or any(path in existing.parents for existing in seen):
        raise ToolInstallationError("tool-installation: conflicting-archive-member")
    return path


def _validate_archive_shape(
    members: list[tarfile.TarInfo],
) -> None:  # NOSONAR -- explicit archive limits fail closed.
    if len(members) > MAX_ARCHIVE_MEMBERS:
        raise ToolInstallationError("tool-installation: archive-member-limit")
    seen: set[PurePosixPath] = set()
    files: set[PurePosixPath] = set()
    total = 0
    for member in members:
        path = _archive_member_path(member, seen, files)
        if not (member.isfile() or member.isdir()) or getattr(member, "sparse", None):
            raise ToolInstallationError(_UNSAFE_ARCHIVE_MEMBER)
        total = _bounded_expanded_total(total, member.size)
        if member.isfile():
            files.add(path)
        seen.add(path)


def _validate_materialized(
    materialized: Mapping[str, bytes],
    installed_manifest: tuple[ManifestEntry, ...],
) -> dict[str, bytes]:
    expected_paths = {entry.path for entry in installed_manifest}
    if set(materialized) != expected_paths or len(expected_paths) != len(installed_manifest):
        raise ToolInstallationError("tool-installation: installed-manifest-mismatch")  # NOSONAR -- stable reason code.
    result: dict[str, bytes] = {}
    for entry in installed_manifest:
        payload = materialized[entry.path]
        if len(payload) != entry.size or sha256_hex(payload) != entry.sha256:
            raise ToolInstallationError("tool-installation: installed-manifest-mismatch")
        result[entry.path] = payload
    return result


def materialize_tar_gz(raw_bytes: bytes, selection: ArtifactSelection) -> dict[str, bytes]:
    """Admit a bounded tar.gz carrier and return exactly the installed manifest."""

    try:
        with tarfile.open(fileobj=io.BytesIO(raw_bytes), mode="r:gz") as archive:
            members = archive.getmembers()
            _validate_archive_shape(members)
            by_path = {member.name: member for member in members}
            materialized: dict[str, bytes] = {}
            for entry in selection.installed_manifest:
                member = by_path.get(entry.path)
                if member is None or not member.isfile():
                    raise ToolInstallationError("tool-installation: installed-manifest-mismatch")
                stream = archive.extractfile(member)
                if stream is None:
                    raise ToolInstallationError("tool-installation: installed-manifest-mismatch")
                materialized[entry.path] = stream.read(entry.size + 1)
    except ToolInstallationError:
        raise
    except (OSError, tarfile.TarError, UnicodeError) as exc:
        raise ToolInstallationError("tool-installation: unsafe-archive") from exc
    return _validate_materialized(materialized, selection.installed_manifest)


def _bounded_expanded_total(total: int, size: int) -> int:
    """Add one member size, refusing a member or archive over its expansion bound."""

    if size < 0 or size > MAX_ARCHIVE_MEMBER_BYTES:
        raise ToolInstallationError(_ARCHIVE_SIZE_LIMIT)
    total += size
    if total > MAX_ARCHIVE_EXPANDED_BYTES:
        raise ToolInstallationError(_ARCHIVE_SIZE_LIMIT)
    return total


def _zip_member_path(member: zipfile.ZipInfo, paths: Mapping[PurePosixPath, bool]) -> tuple[str, PurePosixPath]:
    directory = member.is_dir()
    name = member.filename[:-1] if directory else member.filename
    path = _portable_path(name)
    kind = stat.S_IFMT(member.external_attr >> 16)
    if (
        path in paths
        or member.flag_bits & 1
        or member.compress_type not in {zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED}
        or kind not in {0, stat.S_IFDIR if directory else stat.S_IFREG}
    ):
        raise ToolInstallationError(_UNSAFE_ARCHIVE_MEMBER)
    return name, path


def _zip_members(archive: zipfile.ZipFile) -> dict[str, zipfile.ZipInfo]:
    members = archive.infolist()
    if len(members) > MAX_ARCHIVE_MEMBERS:
        raise ToolInstallationError("tool-installation: archive-member-limit")
    paths: dict[PurePosixPath, bool] = {}
    by_path: dict[str, zipfile.ZipInfo] = {}
    total = 0
    for member in members:
        name, path = _zip_member_path(member, paths)
        total = _bounded_expanded_total(total, member.file_size)
        paths[path] = member.is_dir()
        by_path[name] = member
    for path in paths:
        if any(parent in paths and not paths[parent] for parent in path.parents):
            raise ToolInstallationError(_UNSAFE_ARCHIVE_MEMBER)
    return by_path


def materialize_zip(raw_bytes: bytes, selection: ArtifactSelection) -> dict[str, bytes]:
    """Admit ZIP metadata before reading only the bounded installed manifest."""

    try:
        with zipfile.ZipFile(io.BytesIO(raw_bytes)) as archive:
            by_path = _zip_members(archive)
            materialized: dict[str, bytes] = {}
            for entry in selection.installed_manifest:
                member = by_path.get(entry.path)
                if member is None or member.is_dir() or member.file_size != entry.size:
                    raise ToolInstallationError("tool-installation: installed-manifest-mismatch")
                with archive.open(member) as stream:
                    materialized[entry.path] = stream.read(entry.size + 1)
    except ToolInstallationError:
        raise
    except (OSError, ValueError, zipfile.BadZipFile) as exc:
        raise ToolInstallationError("tool-installation: unsafe-archive") from exc
    return _validate_materialized(materialized, selection.installed_manifest)


def materialize_direct(raw_bytes: bytes, selection: ArtifactSelection) -> dict[str, bytes]:
    """Admit a direct-file carrier against the installed manifest."""

    if len(selection.installed_manifest) != 1:
        raise ToolInstallationError("tool-installation: installed-manifest-mismatch")
    entry = selection.installed_manifest[0]
    return _validate_materialized({entry.path: raw_bytes}, selection.installed_manifest)


def _validate_raw_bytes(raw_bytes: object, selection: ArtifactSelection) -> bytes:
    if len(selection.raw_manifest) != 1 or not isinstance(raw_bytes, bytes):
        raise ToolInstallationError("tool-installation: raw-manifest-mismatch")
    entry = selection.raw_manifest[0]
    if len(raw_bytes) != entry.size or sha256_hex(raw_bytes) != entry.sha256:
        raise ToolInstallationError("tool-installation: raw-manifest-mismatch")
    return raw_bytes


def _lstat(path: Path) -> os.stat_result | None:
    try:
        return path.lstat()
    except FileNotFoundError:
        return None


def _group_has_other_principal(group_id: int) -> bool:
    """Return whether a writable group grants access to another OS principal."""

    try:
        current_uid = os.geteuid()
        current_name = pwd.getpwuid(current_uid).pw_name
        explicit_members = set(grp.getgrgid(group_id).gr_mem)
        primary_members = {entry.pw_name for entry in pwd.getpwall() if entry.pw_gid == group_id}
    except (KeyError, OSError):
        return True
    return bool((explicit_members | primary_members) - {current_name})


def _cross_principal_writable(state: os.stat_result) -> bool:
    return bool(state.st_mode & 0o002) or bool(state.st_mode & 0o020 and _group_has_other_principal(state.st_gid))


def _assert_private_directory_state(state: os.stat_result, *, exact_mode: int | None = None) -> None:
    if not stat.S_ISDIR(state.st_mode) or state.st_uid != os.geteuid() or _cross_principal_writable(state):
        raise ToolInstallationError("tool-installation: unsafe-private-root")  # NOSONAR -- stable reason code.
    if exact_mode is not None and state.st_mode & 0o777 != exact_mode:
        raise ToolInstallationError("tool-installation: unsafe-private-root")


def _assert_private_directory(path: Path, *, exact_mode: int | None = None) -> os.stat_result:
    state = path.lstat()
    if stat.S_ISLNK(state.st_mode):
        raise ToolInstallationError("tool-installation: unsafe-private-root")
    _assert_private_directory_state(state, exact_mode=exact_mode)
    return state


def _assert_trusted_anchor_chain(repo_root: Path) -> Path:
    anchor = repo_root.absolute()
    current = anchor
    while True:
        state = current.lstat()
        if stat.S_ISLNK(state.st_mode) or not stat.S_ISDIR(state.st_mode):
            raise ToolInstallationError("tool-installation: unsafe-private-root")
        writable_by_other_principal = _cross_principal_writable(state)
        sticky_parent = current != anchor and bool(state.st_mode & stat.S_ISVTX)
        if writable_by_other_principal and not sticky_parent:
            raise ToolInstallationError("tool-installation: unsafe-private-root")
        if current == current.parent:
            break
        current = current.parent
    _assert_private_directory(anchor)
    return anchor


_LEGACY_INTEGRITY_FAILURE = "tool-installation: legacy-integrity-failure"


def assert_private_directory_chain(path: Path) -> None:
    """Refuse unless the directory and its ancestors resist another OS principal.

    The check is the one the installation root uses (#2080).
    """

    try:
        _assert_trusted_anchor_chain(path)
    except OSError as exc:
        raise ToolInstallationError("tool-installation: unsafe-private-root") from exc


def _directory_open_flags() -> int:
    return os.O_RDONLY | getattr(os, "O_DIRECTORY", 0) | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_CLOEXEC", 0)


@contextmanager
def _private_root_guard(repo_root: Path, path: Path) -> Iterator[None]:  # NOSONAR
    """Hold no-follow descriptors for the trusted namespace during installation."""

    anchor = _assert_trusted_anchor_chain(repo_root)
    try:
        parts = path.relative_to(repo_root).parts
    except ValueError as exc:
        raise ToolInstallationError("tool-installation: unsafe-private-root") from exc
    descriptors: list[tuple[int, Path]] = []
    try:
        descriptor = os.open(anchor, _directory_open_flags())
        descriptors.append((descriptor, anchor))
        if not os.path.samestat(os.fstat(descriptor), anchor.lstat()):
            raise ToolInstallationError("tool-installation: unsafe-private-root")
        current = anchor
        for part in parts:
            with suppress(FileExistsError):
                os.mkdir(part, mode=0o700, dir_fd=descriptor)
            child = os.open(part, _directory_open_flags(), dir_fd=descriptor)
            current /= part
            child_state = os.fstat(child)
            _assert_private_directory_state(child_state, exact_mode=0o700 if current == path else None)
            if not os.path.samestat(child_state, current.lstat()):
                os.close(child)
                raise ToolInstallationError("tool-installation: unsafe-private-root")
            descriptors.append((child, current))
            descriptor = child
    except OSError as exc:
        for descriptor, _held_path in reversed(descriptors):
            os.close(descriptor)
        raise ToolInstallationError("tool-installation: unsafe-private-root") from exc
    except BaseException:
        for descriptor, _held_path in reversed(descriptors):
            os.close(descriptor)
        raise
    try:
        yield
        for held, held_path in descriptors:
            if not os.path.samestat(os.fstat(held), held_path.lstat()):
                raise ToolInstallationError("tool-installation: unsafe-private-root")
    finally:
        for descriptor, _held_path in reversed(descriptors):
            os.close(descriptor)


def _ensure_private_subdirectory(path: Path, root: Path) -> None:
    try:
        relative = path.relative_to(root)
    except ValueError as exc:
        raise ToolInstallationError("tool-installation: unsafe-private-root") from exc
    current = root
    _assert_private_directory(current, exact_mode=0o700)
    for part in relative.parts:
        current /= part
        with suppress(FileExistsError):
            current.mkdir(mode=0o700)
        _assert_private_directory(current, exact_mode=0o700)


def _fsync_directory(path: Path) -> None:
    if platform.system() == "Darwin":
        try:
            subprocess.run(
                ["/bin/sync"],
                check=True,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=10,
            )
        except (OSError, subprocess.SubprocessError) as exc:
            raise OSError(errno.EIO, "directory synchronization failed") from exc
        return
    flags = os.O_RDONLY | getattr(os, "O_DIRECTORY", 0) | getattr(os, "O_CLOEXEC", 0)
    descriptor = os.open(path, flags)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def _read_verified_file(  # NOSONAR -- paired before/open/after checks resist substitution races.
    path: Path,
    entry: ManifestEntry,
    *,
    mode: str,
) -> bytes:
    before = path.lstat()
    permissions = before.st_mode & 0o777
    expected_mode = 0o500 if entry.executable else 0o400
    owner_ok = before.st_uid == os.geteuid()
    if mode == "legacy":
        # Version-keyed caches were created under the user's umask; a group
        # write bit is a risk only when that group admits another principal.
        mode_ok = not _cross_principal_writable(before) and (not entry.executable or bool(permissions & 0o100))
    elif mode == "staged":
        mode_ok = permissions == 0o600
    else:
        mode_ok = permissions == expected_mode
    if (
        not owner_ok
        or not mode_ok
        or not stat.S_ISREG(before.st_mode)
        or before.st_nlink != 1
        or before.st_size != entry.size
    ):
        raise ToolInstallationError("tool-installation: file-integrity-failure")  # NOSONAR -- stable reason code.
    flags = os.O_RDONLY | getattr(os, "O_BINARY", 0) | getattr(os, "O_NOFOLLOW", 0)
    flags |= getattr(os, "O_CLOEXEC", 0) | getattr(os, "O_NOINHERIT", 0)
    descriptor = os.open(path, flags)
    digest = sha256_hasher()
    payload = bytearray()
    with os.fdopen(descriptor, "rb") as stream:
        opened = os.fstat(stream.fileno())
        if not stat.S_ISREG(opened.st_mode) or not os.path.samestat(before, opened):
            raise ToolInstallationError("tool-installation: file-integrity-failure")
        while chunk := stream.read(min(1024 * 1024, entry.size + 1 - len(payload))):
            payload.extend(chunk)
            digest.update(chunk)
            if len(payload) > entry.size:
                raise ToolInstallationError("tool-installation: file-integrity-failure")
    after = path.lstat()
    if (
        len(payload) != entry.size
        or digest.hexdigest() != entry.sha256
        or not os.path.samestat(opened, after)
        or not stat.S_ISREG(after.st_mode)
    ):
        raise ToolInstallationError("tool-installation: file-integrity-failure")
    return bytes(payload)


def _expected_directories(entries: tuple[ManifestEntry, ...]) -> set[str]:
    result = {"."}
    for entry in entries:
        path = _portable_path(entry.path)
        result.update(parent.as_posix() for parent in path.parents if parent.as_posix() != ".")
    return result


def _validate_tree(  # NOSONAR -- the full tree shape and every leaf are checked explicitly.
    tree: Path,
    entries: tuple[ManifestEntry, ...],
    *,
    mode: str,
) -> dict[str, bytes]:
    state = tree.lstat()
    if not stat.S_ISDIR(state.st_mode) or tree.is_symlink():
        raise ToolInstallationError("tool-installation: tree-integrity-failure")  # NOSONAR -- stable reason code.
    permissions = state.st_mode & 0o777
    valid_owners = {os.geteuid()}
    if state.st_uid not in valid_owners:
        raise ToolInstallationError("tool-installation: tree-integrity-failure")
    if mode == "installed" and permissions != 0o500:
        raise ToolInstallationError("tool-installation: tree-integrity-failure")
    if mode == "staged" and permissions != 0o700:
        raise ToolInstallationError("tool-installation: tree-integrity-failure")
    actual_files: set[str] = set()
    actual_directories = {"."}
    for current, directories, files in os.walk(tree, followlinks=False):
        current_path = Path(current)
        for name in directories:
            child = current_path / name
            child_state = child.lstat()
            if child.is_symlink() or not stat.S_ISDIR(child_state.st_mode):
                raise ToolInstallationError("tool-installation: tree-integrity-failure")
            child_permissions = child_state.st_mode & 0o777
            if child_state.st_uid not in valid_owners:
                raise ToolInstallationError("tool-installation: tree-integrity-failure")
            if mode == "installed" and child_permissions != 0o500:
                raise ToolInstallationError("tool-installation: tree-integrity-failure")
            if mode == "staged" and child_permissions != 0o700:
                raise ToolInstallationError("tool-installation: tree-integrity-failure")
            actual_directories.add(child.relative_to(tree).as_posix())
        actual_files.update((current_path / name).relative_to(tree).as_posix() for name in files)
    expected_files = {entry.path for entry in entries}
    if actual_files != expected_files or actual_directories != _expected_directories(entries):
        raise ToolInstallationError("tool-installation: tree-integrity-failure")
    return {entry.path: _read_verified_file(tree / entry.path, entry, mode=mode) for entry in entries}


def _chmod_non_symlink_children(parent: Path, names: list[str], permissions: int) -> None:
    for name in names:
        child = parent / name
        if not child.is_symlink():
            child.chmod(permissions)


def _make_quarantine_non_executable(
    path: Path,
) -> None:  # NOSONAR -- every file type fails non-executable.
    state = _lstat(path)
    if state is None or path.is_symlink():
        return
    if path.is_dir():
        for current, directories, files in os.walk(path, topdown=False, followlinks=False):
            current_path = Path(current)
            _chmod_non_symlink_children(current_path, files, 0o600)
            _chmod_non_symlink_children(current_path, directories, 0o700)
            current_path.chmod(0o700)
    elif stat.S_ISREG(state.st_mode):
        path.chmod(0o600)


def _quarantine(path: Path, quarantine_root: Path, *, prefix: str) -> Path:
    _assert_private_directory(quarantine_root, exact_mode=0o700)
    destination = quarantine_root / f"{prefix}-{uuid.uuid4().hex}"
    state = path.lstat()
    if stat.S_ISDIR(state.st_mode) and not path.is_symlink() and state.st_uid == os.geteuid():
        path.chmod(0o700)
    os.replace(path, destination)
    _make_quarantine_non_executable(destination)
    _fsync_directory(path.parent)
    _fsync_directory(quarantine_root)
    return destination


def _private_lock_state(state: os.stat_result, *, exact_mode: bool) -> bool:
    permissions_private = state.st_mode & 0o777 == 0o600 if exact_mode else state.st_mode & 0o177 == 0
    return stat.S_ISREG(state.st_mode) and state.st_uid == os.geteuid() and state.st_nlink == 1 and permissions_private


@contextmanager
def _portable_lock(path: Path, timeout: float | None = None) -> Iterator[None]:
    try:
        from filelock import FileLock, Timeout
    except ImportError:
        raise ToolInstallationError("tool-installation: portable-lock-unavailable") from None
    existing = _lstat(path)
    if existing is not None and not _private_lock_state(existing, exact_mode=False):
        raise ToolInstallationError("tool-installation: unsafe-lock-file")
    wait_seconds = LOCK_TIMEOUT_SECONDS if timeout is None else timeout
    lock = FileLock(
        path,
        timeout=wait_seconds,
        mode=0o600,
        fallback_to_soft=False,
        preserve_lock_file=True,
    )
    try:
        with lock:
            if not _private_lock_state(path.lstat(), exact_mode=True):
                raise ToolInstallationError("tool-installation: unsafe-lock-file")
            yield
    except Timeout:
        raise ToolInstallationError("tool-installation: lock-timeout") from None


def _tree_present(path: Path) -> bool:
    return _lstat(path) is not None


def _validated_installed_executable(target: Path, selection: ArtifactSelection) -> Path:
    _validate_tree(target, selection.installed_manifest, mode="installed")
    _fsync_directory(target.parent)
    return target / _executable_entry(selection).path


def _clean_staging(parent: Path, tree_name: str) -> None:
    for child in parent.glob(f".stage-{tree_name}-*"):
        if child.is_symlink() or not child.is_dir():
            child.unlink(missing_ok=True)
        else:
            _make_quarantine_non_executable(child)
            shutil.rmtree(child)
    _fsync_directory(parent)


def _write_file(path: Path, payload: bytes) -> None:
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_CLOEXEC", 0)
    descriptor = os.open(path, flags, 0o600)
    try:
        view = memoryview(payload)
        while view:
            written = os.write(descriptor, view)
            if written < 1:
                raise OSError("short write")
            view = view[written:]
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def _publication_checkpoint(_name: str, _path: Path) -> None:
    """Test seam for crash injection at durable publication boundaries."""


def _directory_rename_requires_writable_source() -> bool:
    """Return whether the host refuses to rename a directory without owner write (APFS)."""

    return platform.system() == "Darwin"


def _seal_staged_root(stage: Path) -> None:
    """Seal the staged root before publication wherever the host can still rename it."""

    if not _directory_rename_requires_writable_source():
        stage.chmod(0o500)
    _fsync_directory(stage)


def _publish_staged_root(stage: Path, target: Path) -> None:
    """Atomically publish a staged root; only APFS must seal it after the rename."""

    os.rename(stage, target)
    if _directory_rename_requires_writable_source():
        _publication_checkpoint("renamed-unsealed", target)
        target.chmod(0o500)
    _fsync_directory(target)


def _complete_interrupted_seal(target: Path) -> None:
    """Finish an APFS publication interrupted between its rename and root seal.

    Callers hold the identity lock, so no live publisher can own this state;
    every other property of the tree is still validated afterward.
    """

    if not _directory_rename_requires_writable_source():
        return
    state = target.lstat()
    if stat.S_ISDIR(state.st_mode) and state.st_uid == os.geteuid() and state.st_mode & 0o777 == 0o700:
        target.chmod(0o500)
        _fsync_directory(target)


def _publish_tree(
    target: Path,
    entries: tuple[ManifestEntry, ...],
    materialized: Mapping[str, bytes],
) -> None:
    stage = Path(tempfile.mkdtemp(prefix=f".stage-{target.name}-", dir=target.parent))
    stage.chmod(0o700)
    try:
        for entry in entries:
            relative = _portable_path(entry.path)
            parent = stage.joinpath(*relative.parts[:-1])
            current = stage
            for part in relative.parts[:-1]:
                current /= part
                with suppress(FileExistsError):
                    current.mkdir(mode=0o700)
            _write_file(parent / relative.name, materialized[entry.path])
        _publication_checkpoint("staged-written", stage)
        _validate_tree(stage, entries, mode="staged")
        for entry in entries:
            file_path = stage / entry.path
            file_path.chmod(0o500 if entry.executable else 0o400)
            descriptor = os.open(file_path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
            try:
                os.fsync(descriptor)
            finally:
                os.close(descriptor)
        directories = sorted(
            [path for path in stage.rglob("*") if path.is_dir() and not path.is_symlink()],
            key=lambda value: len(value.parts),
            reverse=True,
        )
        for directory in directories:
            directory.chmod(0o500)
            _fsync_directory(directory)
        _seal_staged_root(stage)
        _publication_checkpoint("staged-durable", stage)
        _publish_staged_root(stage, target)
        _publication_checkpoint("published", target)
        _fsync_directory(target.parent)
        _publication_checkpoint("parent-durable", target)
        _validate_tree(target, entries, mode="installed")
    finally:
        if _tree_present(stage):
            _make_quarantine_non_executable(stage)
            shutil.rmtree(stage)


def _legacy_carrier(
    legacy_path: Path,
    selection: ArtifactSelection,
    quarantine_root: Path,
) -> dict[str, bytes] | None:
    if not _tree_present(legacy_path):
        return None
    if len(selection.installed_manifest) != 1:
        raise ToolInstallationError(_LEGACY_INTEGRITY_FAILURE)
    container = quarantine_root / f"legacy-{uuid.uuid4().hex}"
    container.mkdir(mode=0o700)
    moved = container / legacy_path.name
    os.replace(legacy_path, moved)
    _fsync_directory(legacy_path.parent)
    _fsync_directory(container)
    try:
        payload = _read_verified_file(moved, selection.installed_manifest[0], mode="legacy")
    except (OSError, ToolInstallationError):
        _make_quarantine_non_executable(container)
        raise ToolInstallationError(_LEGACY_INTEGRITY_FAILURE) from None
    _make_quarantine_non_executable(container)
    _fsync_directory(container)
    return {selection.installed_manifest[0].path: payload}


def _validated_existing_or_quarantine(
    target: Path,
    selection: ArtifactSelection,
    quarantine_root: Path,
) -> Path:
    try:
        _complete_interrupted_seal(target)
        return _validated_installed_executable(target, selection)
    except (OSError, ToolInstallationError):
        _quarantine(target, quarantine_root, prefix="cache")
        raise ToolInstallationError("tool-installation: cache-integrity-failure") from None


def _legacy_contained(repo_root: Path, legacy_path: Path, install_root: Path) -> bool:
    """Return whether a legacy carrier stays in the tooling cache and outside the installation root (#2080)."""

    base = Path(os.path.normpath(repo_root.absolute() / _TOOLING_CACHE))
    legacy = Path(os.path.normpath(legacy_path.absolute()))
    installations = Path(os.path.normpath(install_root.absolute()))
    return legacy != base and legacy.is_relative_to(base) and not legacy.is_relative_to(installations)


def _ensure_verified_installation(  # NOSONAR -- lock/recovery branches are explicit security states.
    repo_root: Path,
    selection: ArtifactSelection,
    *,
    acquire: Callable[[], bytes],
    materialize: Callable[[bytes, ArtifactSelection], Mapping[str, bytes]],
    legacy_path: Path | None = None,
    installation_root: Path | None = None,
) -> Path:
    """Return one fully admitted executable from a private installed tree."""

    install_root = installation_root or default_installation_root(repo_root)
    target = installation_tree_path(install_root, selection)
    artifact_root = install_root / selection.artifact_id
    lock_root = artifact_root / ".locks"
    quarantine_root = artifact_root / ".quarantine"
    _ensure_private_subdirectory(target.parent, install_root)
    _ensure_private_subdirectory(lock_root, install_root)
    _ensure_private_subdirectory(quarantine_root, install_root)
    identity = target.name
    identity_lock = lock_root / f"install-{identity}.lock"
    migration_lock = lock_root / f"migration-{selection.platform_id}.lock"

    if _tree_present(target):
        try:
            return _validated_installed_executable(target, selection)
        except (OSError, ToolInstallationError):
            with _portable_lock(identity_lock):
                if _tree_present(target):  # NOSONAR -- recheck under the lock closes the publication race.
                    return _validated_existing_or_quarantine(target, selection, quarantine_root)
            raise ToolInstallationError("tool-installation: cache-integrity-failure") from None

    legacy_materialized: Mapping[str, bytes] | None = None
    if legacy_path is not None:
        with _portable_lock(migration_lock):
            legacy_materialized = _legacy_carrier(legacy_path, selection, quarantine_root)

    with _portable_lock(identity_lock):
        _clean_staging(target.parent, target.name)
        if _tree_present(target):
            return _validated_existing_or_quarantine(target, selection, quarantine_root)

        if legacy_materialized is not None:
            materialized = legacy_materialized
        else:
            raw_bytes = _validate_raw_bytes(acquire(), selection)
            materialized = materialize(raw_bytes, selection)
        materialized = _validate_materialized(materialized, selection.installed_manifest)
        _publish_tree(target, selection.installed_manifest, materialized)
        return target / _executable_entry(selection).path


def ensure_verified_installation(
    repo_root: Path,
    selection: ArtifactSelection,
    *,
    acquire: Callable[[], bytes],
    materialize: Callable[[bytes, ArtifactSelection], Mapping[str, bytes]],
    legacy_path: Path | None = None,
    installation_root: Path | None = None,
) -> Path:
    """Return one fully admitted executable without leaking filesystem details."""

    try:
        install_root = installation_root or default_installation_root(repo_root)
        if legacy_path is not None and not _legacy_contained(repo_root, legacy_path, install_root):
            raise ToolInstallationError(_LEGACY_INTEGRITY_FAILURE)
        with _private_root_guard(repo_root, install_root):
            return _ensure_verified_installation(
                repo_root,
                selection,
                acquire=acquire,
                materialize=materialize,
                legacy_path=legacy_path,
                installation_root=install_root,
            )
    except ToolInstallationError:
        raise
    except OSError as exc:
        reason = (
            "storage-exhausted" if exc.errno in {errno.ENOSPC, getattr(errno, "EDQUOT", -1)} else "filesystem-failure"
        )
        raise ToolInstallationError(f"tool-installation: {reason}") from None


def ensure_locked_tool(
    repo_root: Path,
    tool: LockedTool,
    *,
    version: str,
    acquire: Callable[..., bytes],
    legacy_path: Path,
    local_input: Path | None = None,
    installation_root: Path | None = None,
) -> Path:
    """Install one locked single-binary tool for the host profile and return its admitted executable.

    The lock selection must name one source, one raw asset and one installed
    binary. ``acquire`` is the maintained-client acquirer that the caller
    supplies; it receives the locked source, the expected raw asset and the
    optional approved local input.
    """

    platform_id = tooling_policy_gate.host_platform_id()
    selection = tooling_policy_gate.load_tooling_artifact_selection(
        artifact_id=tool.artifact_id,
        version=version,
        platform_id=platform_id,
        profile_id=f"public-{platform_id}",
    )
    if len(selection.source_urls) != 1 or len(selection.raw_manifest) != 1 or len(selection.installed_manifest) != 1:
        raise tooling_policy_gate.ArtifactPolicyError(
            f"{tool.label} lock selection must contain one source, raw asset, and installed binary"
        )
    raw = selection.raw_manifest[0]
    return ensure_verified_installation(
        repo_root,
        selection,
        acquire=lambda: acquire(
            artifact_id=tool.artifact_id,
            source_url=selection.source_urls[0],
            expected=raw,
            local_input=local_input,
        ),
        materialize=tool.materialize,
        legacy_path=legacy_path,
        installation_root=installation_root,
    )


@dataclass(frozen=True)
class LockedTool:
    """One single-binary tool in the artifact lock: its id, its name in refusals and its carrier."""

    artifact_id: str
    label: str
    materialize: Callable[[bytes, ArtifactSelection], Mapping[str, bytes]]
