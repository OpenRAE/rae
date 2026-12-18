"""Bound hygiene reads and fixer writes to regular files beneath the checkout."""

from __future__ import annotations

import os
import stat
import tempfile
from collections.abc import Iterator, Sequence
from contextlib import ExitStack, contextmanager
from pathlib import Path
from typing import BinaryIO

from raes_contracts.errors import InvalidInputError

_FILE_LIMIT = 16 * 1024 * 1024
_TOTAL_LIMIT = 512 * 1024 * 1024
_PATH_LIMIT = 100000


@contextmanager
def open_hygiene_file(root: Path, name: str, *, writable: bool = False) -> Iterator[BinaryIO]:
    """Hold each parent without following links; refuse nonregular or excessive inputs."""
    path = Path(name)
    if path.is_absolute() or not path.parts or any(part in {"..", ".git", ".secrets"} for part in path.parts):
        raise InvalidInputError(f"unsafe hygiene path: {name!r}")
    if ".secrets" in root.parts:
        raise InvalidInputError("secret stores cannot be hygiene roots")
    directory_flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW | os.O_CLOEXEC
    try:
        with ExitStack() as held:
            descriptor = os.open(root, directory_flags)
            held.callback(os.close, descriptor)
            for part in path.parts[:-1]:
                descriptor = os.open(part, directory_flags, dir_fd=descriptor)
                held.callback(os.close, descriptor)
            flags = (os.O_RDWR if writable else os.O_RDONLY) | os.O_NOFOLLOW | os.O_NONBLOCK | os.O_CLOEXEC
            file_descriptor = os.open(path.name, flags, dir_fd=descriptor)
            handle = held.enter_context(os.fdopen(file_descriptor, "r+b" if writable else "rb"))
            info = os.fstat(handle.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_size > _FILE_LIMIT:
                raise InvalidInputError(f"hygiene input is nonregular or exceeds its byte limit: {name!r}")
            yield handle
    except FileNotFoundError:
        raise
    except OSError as exc:
        raise InvalidInputError(f"hygiene input is unsafe or unavailable: {name!r}") from exc


def read_hygiene_file(handle: BinaryIO) -> bytes:
    data = handle.read(_FILE_LIMIT + 1)
    if len(data) > _FILE_LIMIT:
        raise InvalidInputError("hygiene input exceeds its byte limit")
    return data


def _snapshot_names(paths: Sequence[str], *, attributes: bool) -> dict[str, bool]:
    if len(paths) > _PATH_LIMIT:
        raise InvalidInputError("hygiene file count exceeds its limit")
    names = dict.fromkeys(paths, True)
    if attributes:
        for name in paths:
            for parent in Path(name).parents:
                names.setdefault((parent / ".gitattributes").as_posix(), False)
                if len(names) > _PATH_LIMIT:
                    raise InvalidInputError("hygiene file count exceeds its limit")
    return names


def _enter_snapshot_file(
    current: ExitStack, root: Path, name: str, *, writable: bool, required: bool
) -> BinaryIO | None:
    try:
        return current.enter_context(open_hygiene_file(root, name, writable=writable))
    except FileNotFoundError:
        if required:
            raise
        return None


def _apply_hygiene_fixes(snapshot: Path, originals: Sequence[tuple[str, BinaryIO, bytes]]) -> None:
    for name, handle, original in originals:
        with open_hygiene_file(snapshot, name) as fixed:
            data = read_hygiene_file(fixed)
        if data == original:
            continue
        handle.seek(0)
        if read_hygiene_file(handle) != original:
            raise InvalidInputError("hygiene input changed during a fixer invocation")
        handle.seek(0)
        handle.write(data)
        handle.truncate()


@contextmanager
def hygiene_snapshot(
    root: Path, paths: Sequence[str], *, writable: bool = False, attributes: bool = False
) -> Iterator[Path]:
    """Run path-only tools on private copies and apply fixes through held descriptors."""
    names = _snapshot_names(paths, attributes=attributes)
    with ExitStack() as held, tempfile.TemporaryDirectory(prefix="raes-hygiene-") as temporary:
        snapshot = Path(temporary)
        originals: list[tuple[str, BinaryIO, bytes]] = []
        total = 0
        for name, selected in names.items():
            with ExitStack() as current:
                handle = _enter_snapshot_file(current, root, name, writable=writable and selected, required=selected)
                if handle is None:
                    continue
                data = read_hygiene_file(handle)
                total += len(data)
                if total > _TOTAL_LIMIT:
                    raise InvalidInputError("hygiene snapshot exceeds its byte limit")
                target = snapshot / name
                target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
                target.write_bytes(data)
                target.chmod(0o600)
                if writable and selected:
                    held.enter_context(current.pop_all())
                    originals.append((name, handle, data))
        try:
            yield snapshot
        finally:
            if writable:
                _apply_hygiene_fixes(snapshot, originals)
