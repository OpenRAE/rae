"""Bind resolved Python consumer graphs to the reviewed license inventory."""

from __future__ import annotations

import json
import tomllib
from collections.abc import Iterable, Mapping
from email.message import Message
from pathlib import Path
from typing import TYPE_CHECKING
from zipfile import ZipFile, ZipInfo

from raes_contracts.digests import sha256_hex

from tools.license_inventory import Component, Edge, Evidence, Inventory, portable_path
from tools.policy.common import PolicyFailure

if TYPE_CHECKING:
    from tools.license_policy import Policy

from packaging.markers import Marker
from packaging.metadata import Metadata
from packaging.requirements import Requirement
from packaging.utils import canonicalize_name
from raes_contracts.errors import InvalidInputError

from tools.generate_python_closures import reviewed_python_full_version
from tools.generate_python_closures_locks import (
    locked_closure,
    requirement_matches,
    root_dependencies,
    target_environment,
)
from tools.python_closure_profiles import load_python_closure_profile
from tools.release_evidence_sbom import (
    ReconciledClosure,
    declared_roots,
    edges,
    reconcile_runtime_closure,
    resolve_closure,
)

_DISTRIBUTED = "distributed"
_OPENRAE_SDL = "openrae-sdl"
_RUNTIME = "runtime"
_FILENAME = "filename"
_METADATA = "metadata"
_FILES = "files"
_WHEEL_ARTIFACT = "wheel_artifact"
_VERSION = "Version"
_SHA256 = "sha256"
_RECORD_MEMBER = "record_member"


def bind_runtime_roots(
    closure: ReconciledClosure,
    metadata: Metadata,
    environment: Mapping[str, str],
    configuration: str,
) -> ReconciledClosure:
    """Retain artifact-declared direct edges alongside the resolved transitive edges."""
    roots = declared_roots(metadata, environment, () if configuration == "base" else (_DISTRIBUTED,))
    closure.edges[_OPENRAE_SDL] = sorted({canonicalize_name(r.name) for group in roots.values() for r in group})
    return closure


def reviewed_runtime_closure(repo_root: Path, profile_id: str, configuration: str) -> ReconciledClosure:
    """Resolve pyproject declarations through the incumbent locked_closure walker."""
    metadata = _project_metadata(repo_root)
    profile = load_python_closure_profile(repo_root, profile_id)
    markers = target_environment(
        profile.python_version,
        profile.platform,
        full_version=reviewed_python_full_version(profile.python_version, repo_root=repo_root),
    )
    lock = tomllib.loads(profile.project_lock.read_text())
    extras = () if configuration == "base" else (_DISTRIBUTED,)
    roots = declared_roots(metadata, markers, extras)
    selected = resolve_closure(lock, markers, [r for group in roots.values() for r in group])
    closure = reconcile_runtime_closure(
        metadata,
        lock=lock,
        installed_versions={k: p["version"] for k, p in selected.items()},
        environment=markers,
        extras=extras,
    )
    bind_runtime_roots(closure, metadata, markers, configuration)
    _verify_locked_graph(lock, markers, configuration, closure)
    return closure


def runtime_graph_failures(
    inventory: Inventory, observed: ReconciledClosure, profile: str | None, configuration: str | None
) -> list[PolicyFailure]:
    """Compare exact versions and edges, excluding separately reviewed embedded code."""
    from tools.license_policy import license_failure

    expected, expected_edges = _expected_runtime_graph(inventory, profile, configuration)
    actual = {(canonicalize_name(c.name), c.version) for c in observed.components}
    failures = []
    if actual != expected:
        failures.append(license_failure("component-reconciliation", _RUNTIME))
    actual_edges = {
        (canonicalize_name(parent), canonicalize_name(child))
        for parent, children in observed.edges.items()
        for child in children
    }
    if actual_edges != expected_edges:
        failures.append(license_failure("edge-reconciliation", _RUNTIME))
    return failures


_LICENSE_FIELDS = ("License-Expression", "License", "Classifier", "License-File")


def _legal_metadata(payload: bytes) -> tuple[Message, dict[str, list[str]]]:
    from email.parser import BytesParser

    metadata = BytesParser().parsebytes(payload)
    return metadata, {field: metadata.get_all(field, []) for field in _LICENSE_FIELDS}


def locked_platform_dependencies(inventory: Inventory, profile: str) -> set[str]:
    """Derive native membership from the selected wheel lock, never inventory flags."""
    import re

    from packaging.utils import parse_wheel_filename

    from tools.tooling_artifact_policy_common import read_tooling_document

    match = re.fullmatch(r"public-(.+-cp314)-all-extras", profile)
    if match is None:
        return set()
    document = read_tooling_document(
        inventory.repo_root,
        f"implementations/tooling/python/smoke/{match[1]}.wheelhouse-manifest.json",
    )
    native = set()
    for artifact in document["artifacts"]:
        name, _version, _build, tags = parse_wheel_filename(artifact[_FILENAME])
        if not all(t.interpreter.startswith("py") and t.abi == "none" and t.platform == "any" for t in tags):
            native.add(name)
    return native


def supplier_grant_matches(policy: Policy, inventory: Inventory, record: Component) -> bool:
    """Bind inventory expressions to standard or evidence-reviewed supplier declarations."""
    from packaging.licenses import canonicalize_license_expression

    entry = next(e for e in record.provenance if e.kind == "supplier-metadata")
    metadata, _fields = _legal_metadata((inventory.repo_root / entry.path).read_bytes())
    declared = _supplier_declaration(policy, metadata)
    if declared is None:
        return False
    try:
        return canonicalize_license_expression(record.expression) == canonicalize_license_expression(declared)
    except ValueError:
        return False


def reviewed_legal_evidence(
    inventory: Inventory,
    record: Component,
    policy: Policy | None = None,
    *,
    wheel_filename: str | None = None,
    profile: str | None = None,
) -> dict[str, object]:
    """Require every supplier-declared legal file in the digest-pinned notice set."""

    entry, fields = _reviewed_supplier_metadata(inventory, record)
    if policy is None:
        from tools.license_policy import read_policy

        policy = read_policy(inventory.repo_root)
    if not supplier_grant_matches(policy, inventory, record):
        raise InvalidInputError("license-supplier-mismatch: dependency supplier grant differs")
    files = _reviewed_notice_files(inventory, record, entry, fields)
    metadata_digest = entry.sha256
    if wheel_filename is not None or profile is not None:
        matches = _target_metadata_matches(inventory, record, policy, fields, wheel_filename, profile)
        if record.native:
            if len(matches) != 1:
                raise InvalidInputError("missing exact target supplier metadata")
            metadata_digest = matches[0]
    return {_METADATA: fields, "metadata_sha256": metadata_digest, _FILES: files}


def reconcile_dependency_wheels(inventory: Inventory, paths: Iterable[Path]) -> dict[str, dict[str, object]]:
    """Read bounded wheel ZIP members without executing candidate code."""
    import zipfile

    records = {canonicalize_name(c.name): c for c in inventory.components if c.scope == "consumer"}
    evidence = {}
    for path in paths:
        try:
            if path.is_symlink() or path.stat().st_size > 256 * 1024 * 1024:
                raise InvalidInputError("unsafe dependency wheel")
            with zipfile.ZipFile(path) as archive:
                name, actual = _dependency_wheel_evidence(inventory, path, archive, records, evidence)
                evidence[name] = actual
        except (OSError, KeyError, ValueError, zipfile.BadZipFile, RuntimeError) as exc:
            raise InvalidInputError("dependency wheel legal evidence invalid") from exc
    return evidence


def validate_dependency_legal_evidence(
    inventory: Inventory,
    installed_versions: Mapping[str, str],
    evidence: Mapping[str, object],
    *,
    profile: str | None = None,
) -> None:
    """Replay wheel legal digests from authenticated consumer verification evidence."""
    records = {canonicalize_name(c.name): c for c in inventory.components if c.scope == "consumer"}
    expected = {}
    for name, version in installed_versions.items():
        if name == _OPENRAE_SDL:
            continue
        record = records.get(name)
        if record is None or record.version != version:
            raise InvalidInputError("unreviewed dependency legal identity")
        expected[name] = reviewed_legal_evidence(inventory, record, profile=profile)
    if evidence != expected:
        raise InvalidInputError("dependency wheel legal evidence differs from reviewed inventory")


def reconcile_native_wheel(
    inventory: Inventory, record: Component, path: Path, archive: ZipFile, policy: Policy
) -> None:
    """Compare observed binary ownership and bytes with the exact target manifest."""

    from packaging.utils import parse_wheel_filename

    observed = _native_members(archive)
    _name, _version, _build, tags = parse_wheel_filename(path.name)
    platform_specific = not all(
        t.interpreter.startswith("py") and t.abi == "none" and t.platform == "any" for t in tags
    )
    if not (observed or platform_specific or record.native):
        return
    if not record.native or not record.native_inputs:
        raise InvalidInputError("license-native-provenance: compiled dependency is not reviewed native code")
    manifest = _native_manifest(inventory, record, path, policy)
    _verify_native_binaries(path, record, archive, observed, manifest)


def _supplier_declaration(policy: Policy, metadata: Message) -> str | None:
    declarations = metadata.get_all("License-Expression", [])
    if declarations:
        if len(declarations) != 1:
            return None
        declared = declarations[0]
    else:
        legacy = metadata.get_all("License", [])
        if len(legacy) > 1:
            return None
        source = (legacy[0] if legacy else "") or "\n".join(
            c for c in metadata.get_all("Classifier", []) if c.startswith("License ::")
        )
        declared = dict(policy.aliases).get(source)
    return declared


def _reviewed_notice_files(
    inventory: Inventory, record: Component, entry: Evidence, fields: dict[str, list[str]]
) -> dict[str, str]:
    base = Path(entry.path).parent
    files = {}
    for notice in record.notices:
        path = Path(notice.path)
        if notice.kind != "supplier-license":
            continue
        if not path.is_relative_to(base):
            raise InvalidInputError("supplier notice outside reviewed metadata directory")
        member = path.relative_to(base).as_posix()
        portable_path(member)
        if member in files or sha256_hex((inventory.repo_root / path).read_bytes()) != notice.sha256:
            raise InvalidInputError("reviewed supplier notice digest differs")
        files[member] = notice.sha256
    for declared in fields["License-File"]:
        portable_path(declared)
        if len({declared, "licenses/" + declared} & files.keys()) != 1:
            raise InvalidInputError("declared supplier legal file missing from notices")
    return files


def _target_metadata_matches(
    inventory: Inventory,
    record: Component,
    policy: Policy,
    fields: dict[str, list[str]],
    wheel_filename: str | None,
    profile: str | None,
) -> list[str]:
    import json

    from tools.license_policy import native_manifest_matches

    matches = []
    for provenance in record.provenance:
        if provenance.kind != "native-build-manifest":
            continue
        payload = (inventory.repo_root / provenance.path).read_bytes()
        if sha256_hex(payload) != provenance.sha256:
            raise InvalidInputError("reviewed native manifest digest differs")
        manifest = json.loads(payload)
        target_profile = f"public-{manifest['target']}-all-extras"
        if wheel_filename is not None and manifest[_WHEEL_ARTIFACT][_FILENAME] != wheel_filename:
            continue
        if profile is not None and target_profile != profile:
            continue
        if not native_manifest_matches(policy, record, inventory, target_profile, _DISTRIBUTED, None):
            raise InvalidInputError("reviewed native manifest differs")
        matches.append(_target_supplier_digest(manifest, fields))
    return matches


def _read_legal_member(archive: ZipFile, member: ZipInfo) -> bytes:
    import stat

    if member.file_size > 4 * 1024 * 1024 or member.flag_bits & 1 or stat.S_ISLNK(member.external_attr >> 16):
        raise InvalidInputError("unsafe dependency legal member")
    with archive.open(member) as stream:
        payload = stream.read(4 * 1024 * 1024 + 1)
    if len(payload) != member.file_size:
        raise InvalidInputError("dependency legal member size differs")
    return payload


def _dependency_wheel_evidence(
    inventory: Inventory, path: Path, archive: ZipFile, records: Mapping[str, Component], evidence: Mapping[str, object]
) -> tuple[str, dict[str, object]]:
    metadata_member = _wheel_metadata_member(archive)
    metadata_bytes = _read_legal_member(archive, metadata_member)
    metadata, fields = _legal_metadata(metadata_bytes)
    from packaging.utils import parse_wheel_filename

    wheel_name, wheel_version, _build, _tags = parse_wheel_filename(path.name)
    name = canonicalize_name(metadata.get("Name", ""))
    if name != wheel_name or metadata.get(_VERSION) != str(wheel_version):
        raise InvalidInputError("dependency wheel filename identity differs")
    record = records.get(name)
    if name in evidence or record is None or metadata.get(_VERSION) != record.version:
        raise InvalidInputError("unreviewed dependency wheel identity")
    from tools.license_policy import read_policy

    policy = read_policy(inventory.repo_root)
    if not supplier_grant_matches(policy, inventory, record):
        raise InvalidInputError("license-supplier-mismatch: dependency supplier grant differs")
    reconcile_native_wheel(inventory, record, path, archive, policy)
    reviewed = reviewed_legal_evidence(inventory, record, policy, wheel_filename=path.name)
    if fields != reviewed[_METADATA]:
        raise InvalidInputError("dependency wheel license metadata differs")
    files = _wheel_notice_digests(archive, metadata_member, reviewed)
    actual = {
        _METADATA: fields,
        "metadata_sha256": sha256_hex(metadata_bytes),
        _FILES: files,
    }
    if actual != reviewed:
        raise InvalidInputError("dependency wheel legal files differ")
    return name, actual


def _native_members(archive: ZipFile) -> dict[str, ZipInfo]:
    def binary(name: str) -> bool:
        return name.endswith((".so", ".dylib", ".pyd", ".dll", ".a")) or ".so." in name

    observed = {}
    for member in archive.infolist():
        if member.is_dir():
            continue
        with archive.open(member) as stream:
            magic = stream.read(4)
        if (
            binary(member.filename)
            or magic
            in {
                b"\x7fELF",
                b"\xcf\xfa\xed\xfe",
                b"\xfe\xed\xfa\xcf",
                b"\xca\xfe\xba\xbe",
            }
            or magic.startswith(b"MZ")
        ):
            observed[member.filename] = member
    return observed


def _native_manifest(inventory: Inventory, record: Component, path: Path, policy: Policy) -> dict[str, object]:
    from tools.license_policy import native_manifest_matches

    candidates = []
    for entry in record.provenance:
        if entry.kind == "native-build-manifest":
            manifest = json.loads((inventory.repo_root / entry.path).read_text())
            if manifest.get(_WHEEL_ARTIFACT, {}).get(_FILENAME) == path.name:
                candidates.append(manifest)
    if len(candidates) != 1:
        raise InvalidInputError("license-native-provenance: missing exact native wheel manifest")
    manifest = candidates[0]
    profile = f"public-{manifest['target']}-all-extras"
    if sha256_hex(path.read_bytes()) != manifest[_WHEEL_ARTIFACT][_SHA256] or not native_manifest_matches(
        policy, record, inventory, profile, _DISTRIBUTED, None
    ):
        raise InvalidInputError("license-native-provenance: native wheel manifest differs")
    return manifest


def _wheel_metadata_member(archive: ZipFile) -> ZipInfo:
    members = archive.infolist()
    if len(members) > 20000 or len({m.filename for m in members}) != len(members):
        raise InvalidInputError("duplicate or excessive dependency wheel members")
    for member in members:
        portable_path(member.filename.rstrip("/"))
    metadata_members = [m for m in members if m.filename.endswith(".dist-info/METADATA")]
    if len(metadata_members) != 1:
        raise InvalidInputError("dependency wheel metadata missing")

    return metadata_members[0]


def _wheel_notice_digests(archive: ZipFile, metadata_member: ZipInfo, reviewed: dict[str, object]) -> dict[str, str]:
    prefix = metadata_member.filename.removesuffix("METADATA")
    files = {}
    total = 0
    for relative in reviewed[_FILES]:
        payload = _read_legal_member(archive, archive.getinfo(prefix + relative))
        total += len(payload)
        if total > 16 * 1024 * 1024:
            raise InvalidInputError("dependency legal evidence size limit")
        files[relative] = sha256_hex(payload)
    return files


def _verify_locked_graph(
    lock: dict[str, object], markers: Mapping[str, str], configuration: str, closure: ReconciledClosure
) -> None:
    root = next(p for p in lock["package"] if p["name"] == _OPENRAE_SDL)
    dependencies = [
        d
        for d in root_dependencies(root, include_root_optional=configuration == _DISTRIBUTED, root_groups=())
        if requirement_matches(d.get("marker"), markers)
    ]
    locked = locked_closure(
        lock,
        markers,
        root_name=_OPENRAE_SDL,
        include_root_optional=configuration == _DISTRIBUTED,
    )
    graph = _locked_runtime_edges(locked, markers, dependencies)
    if {(p["name"], p["version"]) for p in locked} != {
        (c.name, c.version) for c in closure.components
    } or graph != closure.edges:
        raise InvalidInputError("project and lock consumer dependency graphs disagree")


def _project_metadata(repo_root: Path) -> Metadata:
    project = tomllib.loads((repo_root / "implementations/python/pyproject.toml").read_text())["project"]
    text = "Metadata-Version: 2.4\nName: openrae-sdl\nVersion: 0\nProvides-Extra: distributed\n"
    text += "".join(f"Requires-Dist: {r}\n" for r in project["dependencies"])
    for value in project["optional-dependencies"][_DISTRIBUTED]:
        requirement = Requirement(value)
        requirement.marker = Marker(
            f'({requirement.marker}) and extra == "distributed"' if requirement.marker else 'extra == "distributed"'
        )
        text += f"Requires-Dist: {requirement}\n"
    metadata = Metadata.from_email(text, validate=False)
    return metadata


def _expected_runtime_graph(
    inventory: Inventory, profile: str | None, configuration: str | None
) -> tuple[set[tuple[str, str]], set[tuple[str, str]]]:
    records = {c.component_id: c for c in inventory.components}
    edges = [
        e
        for e in inventory.edges
        if e.profile == profile and e.configuration == configuration and e.relationship == _RUNTIME
    ]
    expected = _runtime_identities(records, edges)
    expected_edges = {
        (
            canonicalize_name(records[e.parent].name),
            canonicalize_name(records[e.child].name),
        )
        for e in edges
    }
    return expected, expected_edges


def _reviewed_supplier_metadata(inventory: Inventory, record: Component) -> tuple[Evidence, dict[str, list[str]]]:
    entries = [e for e in record.provenance if e.kind == "supplier-metadata"]
    if len(entries) != 1:
        raise InvalidInputError("missing reviewed supplier metadata")
    entry = entries[0]
    payload = (inventory.repo_root / entry.path).read_bytes()
    if sha256_hex(payload) != entry.sha256:
        raise InvalidInputError("reviewed supplier metadata digest differs")
    metadata, fields = _legal_metadata(payload)
    if (
        canonicalize_name(metadata.get("Name", "")) != canonicalize_name(record.name)
        or metadata.get(_VERSION) != record.version
    ):
        raise InvalidInputError("supplier metadata identity differs")
    return entry, fields


def _verify_native_binaries(
    path: Path, record: Component, archive: ZipFile, observed: dict[str, ZipInfo], manifest: dict[str, object]
) -> None:
    # Installed RECORDs relocate wheel .data scripts outside site-packages.
    data_prefix = path.name.split("-")[0] + "-" + record.version + ".data/data/bin/"
    expected = {
        (
            data_prefix + b[_RECORD_MEMBER].removeprefix("../../../bin/")
            if b[_RECORD_MEMBER].startswith("../../../bin/")
            else b[_RECORD_MEMBER]
        ): b
        for b in manifest["binaries"]
    }
    if observed.keys() != expected.keys():
        raise InvalidInputError("license-native-provenance: native binary member set differs")
    for name, member in observed.items():
        if member.file_size != expected[name]["size"] or member.file_size > 256 * 1024 * 1024:
            raise InvalidInputError("license-native-provenance: native binary size differs")
        import hashlib

        with archive.open(member) as stream:
            digest = hashlib.file_digest(stream, _SHA256).hexdigest()
        if digest != expected[name][_SHA256]:
            raise InvalidInputError("license-native-provenance: native binary digest differs")


def _target_supplier_digest(manifest: dict[str, object], fields: dict[str, list[str]]) -> str:
    supplier = manifest["supplier_metadata"]
    supplier_bytes = supplier["text"].encode("utf-8")
    if sha256_hex(supplier_bytes) != supplier[_SHA256] or _legal_metadata(supplier_bytes)[1] != fields:
        raise InvalidInputError("reviewed target supplier metadata differs")
    return supplier[_SHA256]


def _locked_runtime_edges(
    locked: list[dict[str, object]], markers: Mapping[str, str], dependencies: list[dict[str, object]]
) -> dict[str, list[str]]:
    requests = [
        Requirement(d["name"] + ("[" + ",".join(d["extra"]) + "]" if d.get("extra") else "")) for d in dependencies
    ]
    graph = edges({canonicalize_name(p["name"]): p for p in locked}, markers, requests)
    graph[_OPENRAE_SDL] = sorted({canonicalize_name(d["name"]) for d in dependencies})
    return graph


def _runtime_identities(records: dict[str, Component], edges: list[Edge]) -> set[tuple[str, str]]:
    identities = {e.child for e in edges} | {e.parent for e in edges}
    expected = {(canonicalize_name(records[i].name), records[i].version) for i in identities if i != _OPENRAE_SDL}
    return expected
