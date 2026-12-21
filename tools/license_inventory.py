"""Typed license authorities and bounded, non-executing distribution inspection."""

from __future__ import annotations

import io
import re
import stat
import tarfile
import zipfile
from collections.abc import Callable, Iterable
from dataclasses import dataclass
from email.parser import BytesParser
from pathlib import Path

from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError
from raes_contracts.operational_logging import get_logger

from tools.release_managed_source import release_managed_source_bytes
from tools.tooling_artifact_policy_common import (
    is_regular_repo_file,
    read_tooling_document,
    validate_tooling_record,
)
from tools.verified_tool_installation import ToolInstallationError
from tools.verified_tree_archive import TreeLimits, tree_path

INVENTORY_PATH = "implementations/tooling/license-inventory.json"
POLICY_PATH = "implementations/tooling/license-policy.json"
_LOG = get_logger(__name__)


@dataclass(frozen=True)
class Evidence:
    path: str
    sha256: str
    kind: str


@dataclass(frozen=True)
class Component:
    component_id: str
    name: str
    version: str
    kind: str
    expression: str
    selected: str
    obligations: tuple[str, ...]
    notices: tuple[Evidence, ...]
    paths: tuple[str, ...]
    native_inputs: tuple[str, ...]
    origin: str = ""
    sha256: str = ""
    scope: str = "consumer"
    rationale: str = ""
    provenance: tuple[Evidence, ...] = ()
    native: bool = False
    execution_boundary: str = ""
    outputs: tuple[str, ...] = ()
    attribution: str = ""
    upstream_sha256: str = ""
    unmodified: bool = False
    source_url: str = ""


@dataclass(frozen=True)
class Edge:
    parent: str
    child: str
    profile: str
    configuration: str
    relationship: str
    marker: str = ""
    extra: str = ""
    evidence_sha256: str = ""


@dataclass(frozen=True)
class Inventory:
    repo_root: Path
    policy_sha256: str
    profiles: tuple[str, ...]
    configurations: tuple[str, ...]
    roots: tuple[tuple[str, str, tuple[str, ...]], ...]
    components: tuple[Component, ...]
    edges: tuple[Edge, ...]
    files: tuple[tuple[str, str, str], ...]
    delivery: tuple[tuple[str, bool, str], ...]


@dataclass(frozen=True)
class ObservedComponent:
    name: str
    version: str
    expression: str
    dependencies: tuple[str, ...]


@dataclass(frozen=True)
class Observed:
    files: tuple[tuple[str, str], ...]
    components: tuple[ObservedComponent, ...]
    notices: tuple[tuple[str, str], ...]
    provenance: tuple[tuple[str, str], ...]
    artifacts: tuple[tuple[str, str], ...] = ()


def portable_path(value: str) -> str:
    """Use the common archive path contract, translating its public error type."""
    try:
        tree_path(value)
    except ToolInstallationError:
        raise InvalidInputError("unsafe license evidence path") from None
    return value


def source_digest(repo_root: Path, path: str) -> str:
    """Bind reviewed source using the repository's release-managed convention."""
    return sha256_hex(release_managed_source_bytes(path, (repo_root / path).read_bytes()))


def read_inventory(repo_root: Path, path: str = INVENTORY_PATH) -> Inventory:
    """Validate the closed schema, exact policy binding and graph references."""
    data = read_tooling_document(repo_root, path)
    validate_tooling_record(repo_root, data, INVENTORY_PATH)
    if (
        not is_regular_repo_file(repo_root, POLICY_PATH)
        or sha256_hex((repo_root / POLICY_PATH).read_bytes()) != data["policy_sha256"]
    ):
        raise InvalidInputError("license inventory policy digest drift")
    records = _inventory_components(data)
    identities = _component_identities(records)
    edges = tuple(Edge(**edge) for edge in data["edges"])
    profiles, configurations = tuple(data["profiles"]), tuple(data["configurations"])
    roots = _validate_inventory_graph(records, identities, edges, profiles, configurations, data)
    files = _inventory_files(data, identities)
    delivery = tuple((d["format"], d["active"], d["reason"]) for d in data["delivery"])
    return Inventory(
        repo_root,
        data["policy_sha256"],
        profiles,
        configurations,
        roots,
        tuple(records),
        edges,
        files,
        delivery,
    )


def archive_members(path: Path, maximum: int, limits: TreeLimits) -> Iterable[tuple[str, bytes]]:
    seen: set[str] = set()
    directories = 0

    def admit(name: str, directory: bool) -> str:
        nonlocal directories
        name = portable_path(name.rstrip("/") if directory else name)
        if name in seen or len(seen) >= limits.file_count + limits.directory_count:
            raise InvalidInputError("duplicate or excessive license archive members")
        seen.add(name)
        directories += int(directory)
        if directories > limits.directory_count:
            raise InvalidInputError("license archive directory limit")
        return name

    if zipfile.is_zipfile(path):
        yield from _zip_members(path, maximum, admit)
    else:
        yield from _tar_members(path, maximum, admit)


def inspect_artifacts(paths: Iterable[Path], *, limits: TreeLimits | None = None) -> Observed:
    """Hash bounded wheel/sdist members without extraction or importing candidate code.

    Paths in a multi-artifact observation are archive-name/member-name. A single
    artifact uses its member names, allowing exact comparison to its reviewed map.
    Nested archives are rejected: their embedded software needs a separate inventory.
    """
    bounds = limits or TreeLimits(20000, 20000, 0, 256 * 1024 * 1024, False)
    paths = tuple(paths)
    if not paths or len(paths) > 256:
        raise InvalidInputError("invalid license artifact count")
    files, components, notices, provenance, artifacts = [], [], [], [], []
    seen: set[str] = set()
    total = 0
    try:
        for path in paths:
            if path.is_symlink() or not path.is_file() or path.stat().st_size > bounds.expanded_bytes:
                raise InvalidInputError("unsafe license artifact")
            artifacts.append((path.name, sha256_hex(path.read_bytes())))
            for name, payload in archive_members(path, min(bounds.expanded_bytes, 16 * 1024 * 1024), bounds):
                key = _artifact_key(path, name, len(paths))
                total, digest = _admit_artifact_member(files, seen, total, payload, bounds, key)
                _reject_nested_archive(name, payload)
                _classify_member(name, payload, key, digest, components, notices, provenance)
    except (OSError, EOFError, tarfile.TarError, zipfile.BadZipFile, UnicodeError):
        _LOG.debug("license archive inspection rejected malformed input")
        raise InvalidInputError("malformed license archive") from None
    return Observed(
        tuple(sorted(files)),
        tuple(sorted(components, key=lambda c: (c.name, c.version))),
        tuple(sorted(notices)),
        tuple(sorted(provenance)),
        tuple(sorted(artifacts)),
    )


_archive_members = archive_members


def _inventory_components(data: dict[str, object]) -> list[Component]:
    records = []
    for value in data["components"]:
        value = dict(value)
        for field in ("notices", "provenance"):
            value[field] = tuple(Evidence(**item) for item in value[field])
            for evidence in value[field]:
                portable_path(evidence.path)
        for field in ("obligations", "paths", "native_inputs", "outputs"):
            value[field] = tuple(value[field])
        for member in (*value["paths"], *value["outputs"]):
            portable_path(member)
        records.append(Component(**value))
    return records


def _validate_inventory_graph(
    records: list[Component],
    identities: set[str],
    edges: tuple[Edge, ...],
    profiles: tuple[str, ...],
    configurations: tuple[str, ...],
    data: dict[str, object],
) -> tuple[tuple[str, str, tuple[str, ...]], ...]:
    if len(set(edges)) != len(edges):
        raise InvalidInputError("duplicate license edge")
    for edge in edges:
        if (
            edge.parent not in identities
            or edge.child not in identities
            or edge.profile not in profiles
            or edge.configuration not in configurations
        ):
            raise InvalidInputError("dangling license graph edge")
    roots = tuple((r["profile"], r["configuration"], tuple(r["components"])) for r in data["roots"])
    _validate_roots(roots, profiles, configurations, identities)
    if any(set(record.native_inputs) - identities for record in records):
        raise InvalidInputError("dangling native provenance")
    return roots


def _validate_roots(
    roots: tuple[tuple[str, str, tuple[str, ...]], ...],
    profiles: tuple[str, ...],
    configurations: tuple[str, ...],
    identities: set[str],
) -> None:
    if {(p, c) for p, c, _ in roots} != {(p, c) for p in profiles for c in configurations} or len(roots) != len(
        profiles
    ) * len(configurations):
        raise InvalidInputError("incomplete license graph roots")
    if any(not ids or set(ids) - identities for _, _, ids in roots):
        raise InvalidInputError("dangling license graph root")


def _zip_members(path: Path, maximum: int, admit: Callable[[str, bool], str]) -> Iterable[tuple[str, bytes]]:
    with zipfile.ZipFile(path) as archive:
        for member in archive.infolist():
            name = admit(member.filename, member.is_dir())
            if member.is_dir():
                continue
            if member.file_size > maximum or stat.S_ISLNK(member.external_attr >> 16) or member.flag_bits & 1:
                raise InvalidInputError("unsafe license archive member")
            with archive.open(member) as stream:
                payload = stream.read(maximum + 1)
            if len(payload) != member.file_size or len(payload) > maximum:
                raise InvalidInputError("license archive member size mismatch")
            yield name, payload


def _tar_members(path: Path, maximum: int, admit: Callable[[str, bool], str]) -> Iterable[tuple[str, bytes]]:
    with tarfile.open(path, mode="r|*") as archive:
        for member in archive:
            name = admit(member.name, member.isdir())
            if member.isdir():
                continue
            if not member.isfile() or member.size > maximum:
                raise InvalidInputError("unsafe license archive member")
            stream = archive.extractfile(member)
            if stream is None:
                raise InvalidInputError("missing license archive member")
            with stream:
                payload = stream.read(maximum + 1)
            if len(payload) != member.size or len(payload) > maximum:
                raise InvalidInputError("license archive member size mismatch")
            yield name, payload


def _classify_member(
    name: str,
    payload: bytes,
    key: str,
    digest: str,
    components: list[ObservedComponent],
    notices: list[tuple[str, str]],
    provenance: list[tuple[str, str]],
) -> None:
    if name.endswith(("/METADATA", "/PKG-INFO")):
        metadata = BytesParser().parse(io.BytesIO(payload))
        requires = tuple(
            sorted(
                re.split(r"[ ;(<>=!~\[]", item, maxsplit=1)[0].lower().replace("_", "-")
                for item in metadata.get_all("Requires-Dist", [])
            )
        )
        components.append(
            ObservedComponent(
                str(metadata.get("Name", "")),
                str(metadata.get("Version", "")),
                str(metadata.get("License-Expression", "")),
                requires,
            )
        )
    if any(term in Path(name).name.upper() for term in ("LICENSE", "COPYING", "NOTICE")):
        notices.append((key, digest))
    if name.endswith((".so", ".dylib", ".dll", ".a", ".pyd")) or ".so." in name:
        provenance.append((key, digest))


def _reject_nested_archive(name: str, payload: bytes) -> None:
    if name.lower().endswith((".whl", ".zip", ".tar.gz", ".tgz")) or payload.startswith((b"PK\x03\x04", b"\x1f\x8b")):
        raise InvalidInputError("unresolved nested license archive")


def _component_identities(records: list[Component]) -> set[str]:
    identities = {record.component_id for record in records}
    if len(identities) != len(records) or len({(r.name, r.version, r.scope) for r in records}) != len(records):
        raise InvalidInputError("duplicate license component identity")
    return identities


def _inventory_files(data: dict[str, object], identities: set[str]) -> tuple[tuple[str, str, str], ...]:
    files = tuple((portable_path(f["path"]), f["sha256"], f["owner"]) for f in data["files"])
    if len({f[0] for f in files}) != len(files) or any(owner not in identities for _, _, owner in files):
        raise InvalidInputError("invalid license file ownership")
    return files


def _admit_artifact_member(
    files: list[tuple[str, str]],
    seen: set[str],
    total: int,
    payload: bytes,
    bounds: TreeLimits,
    key: str,
) -> tuple[int, str]:
    total += len(payload)
    if total > bounds.expanded_bytes or len(files) >= bounds.file_count:
        raise InvalidInputError("license archive expansion limit")
    digest = sha256_hex(payload)
    files.append((key, digest))
    if key in seen:
        raise InvalidInputError("duplicate license archive member")
    seen.add(key)
    return total, digest


def _artifact_key(path: Path, name: str, count: int) -> str:
    return f"{path.name}/{name}" if count > 1 else name
