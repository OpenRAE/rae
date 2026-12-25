#!/usr/bin/env python3
"""Render the release evidence documents for one set of output subjects.

Two documents are produced, deliberately kept apart:

* a CycloneDX runtime SBOM per distribution subject, describing what the
  distribution depends on at run time;
* a build/tool/native input inventory, describing what produced it.

Conflating them is the failure issue #1226 exists to prevent, so the inventory
never carries runtime components and the SBOM never carries build inputs. Both
bind the exact output subject digest: a filename or a matching version does not
establish which bytes a document describes.

The CycloneDX document is emitted directly rather than through a generator
dependency. The risk-bearing work — parsing wheel metadata and evaluating
markers — is done by the maintained `packaging` library in
`tools/release_evidence_sbom.py`; what remains here is serializing already
validated in-memory data into a published, stable schema. Keeping that
dependency-free is what lets the acceptance tests run in the project
environment, where a tool-closure-only dependency would be unimportable.

No timestamp or serial number is emitted, so the same inputs always produce the
same bytes and the evidence digest is stable across retries.
"""

from __future__ import annotations

import base64
import csv
import io
import re
import tomllib
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from email.message import Message
from email.parser import BytesParser
from pathlib import Path
from typing import Any

from packaging.requirements import Requirement
from packaging.specifiers import SpecifierSet
from packaging.utils import canonicalize_name
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError

from tools.license_inventory import Inventory, source_digest
from tools.release_evidence_sbom import ReconciledClosure

_ARTIFACT_SOURCE = "license-artifact-source"
_ARTIFACT_METADATA = "license-artifact-metadata"


_NOTICES_FILENAME = "THIRD_PARTY_NOTICES.md"
_PYPROJECT_PATH = "implementations/python/pyproject.toml"
_PACKAGES_PREFIX = "packages/"
CYCLONEDX_SPEC_VERSION = "1.6"
BUILD_INVENTORY_SCHEMA_VERSION = "raes-build-inventory/v1"
_SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
_EXTRA_PROPERTY = "raes:extra"


@dataclass(frozen=True)
class BuildInputs:
    """What produced a release, as one value.

    Interpreter, backend, tools, native inputs, actions and runner are recorded
    together and never independently, so they travel together too.
    """

    interpreter: Mapping[str, Any]
    build_backend: Mapping[str, Any]
    tool_inputs: Sequence[Mapping[str, Any]]
    native_inputs: Sequence[Mapping[str, Any]]
    actions: Sequence[Mapping[str, Any]]
    runner: Mapping[str, Any]


class EvidenceDocumentError(InvalidInputError):
    """An evidence rendering failure carrying a stable, publishable code."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(message)
        self.code = code


def _require_digest(value: object, *, subject: str) -> str:
    if not isinstance(value, str) or not _SHA256_RE.fullmatch(value):
        raise EvidenceDocumentError(
            "evidence-subject-digest-invalid",
            f"{subject} must carry a lowercase SHA-256 digest",
        )
    return value


def _purl(name: str, version: str) -> str:
    return f"pkg:pypi/{name}@{version}"


def render_runtime_sbom(
    *,
    closure: ReconciledClosure,
    subject_name: str,
    subject_version: str,
    subject_filename: str,
    subject_digest: str,
    subject_role: str,
) -> dict[str, Any]:
    """Render one CycloneDX document bound to one exact output subject."""

    digest = _require_digest(subject_digest, subject=subject_filename)
    root_ref = _purl(subject_name, subject_version)

    components: list[dict[str, Any]] = []
    for component in closure.components:
        record: dict[str, Any] = {
            "type": "library",
            "bom-ref": _purl(component.name, component.version),
            "name": component.name,
            "version": component.version,
            "purl": _purl(component.name, component.version),
            "scope": component.scope,
        }
        if component.extra is not None:
            record["properties"] = [{"name": _EXTRA_PROPERTY, "value": component.extra}]
        components.append(record)

    by_name = {component.name: component for component in closure.components}
    dependencies: list[dict[str, Any]] = [
        {
            "ref": root_ref,
            "dependsOn": sorted(_purl(component.name, component.version) for component in closure.components),
        }
    ]
    for name in sorted(closure.edges):
        component = by_name.get(name)
        if component is None:
            continue
        children = []
        for child in closure.edges[name]:
            target = by_name.get(child)
            if target is not None:
                children.append(_purl(target.name, target.version))
        dependencies.append(
            {
                "ref": _purl(component.name, component.version),
                "dependsOn": sorted(children),
            }
        )

    return {
        "bomFormat": "CycloneDX",
        "specVersion": CYCLONEDX_SPEC_VERSION,
        "version": 1,
        "metadata": {
            "component": {
                "type": "library",
                "bom-ref": root_ref,
                "name": subject_name,
                "version": subject_version,
                "purl": root_ref,
                "hashes": [{"alg": "SHA-256", "content": digest}],
                "properties": [
                    {"name": "raes:subject-filename", "value": subject_filename},
                    {"name": "raes:subject-role", "value": subject_role},
                ],
            }
        },
        "components": components,
        "dependencies": dependencies,
    }


def render_build_inventory(
    *,
    subjects: Sequence[Mapping[str, Any]],
    inputs: BuildInputs,
    lock_hashes: Mapping[str, str],
    policy_hashes: Mapping[str, str],
    release: Mapping[str, Any],
    profile_id: str,
) -> dict[str, Any]:
    """Render the build/tool/native input inventory for one release.

    `runner` records the selected runner image and whether the host was actually
    observed; a runner label alone is a selection, not a host inventory, and is
    never recorded as one. Lock and policy hashes stay in separate maps so an
    aggregate policy identity is never mistaken for a raw file hash.
    """

    if not subjects:
        raise EvidenceDocumentError(
            "evidence-subjects-absent",
            "build inventory must record at least one output subject",
        )
    recorded = []
    for subject in subjects:
        filename = str(subject.get("filename", ""))
        recorded.append(
            {
                "role": str(subject.get("role", "")),
                "filename": filename,
                "sha256": _require_digest(subject.get("sha256"), subject=filename or "subject"),
            }
        )

    return {
        "schema_version": BUILD_INVENTORY_SCHEMA_VERSION,
        "subjects": [item for item in recorded if item["role"] != "derived-test-wheel"],
        "test_subjects": [dict(subject) for subject in subjects if subject.get("role") == "derived-test-wheel"],
        "profile": {"python_closure_profile_id": profile_id},
        "interpreter": dict(inputs.interpreter),
        "build_backend": dict(inputs.build_backend),
        "tool_inputs": [dict(item) for item in inputs.tool_inputs],
        "native_inputs": [dict(item) for item in inputs.native_inputs],
        "actions": [dict(item) for item in inputs.actions],
        "runner": dict(inputs.runner),
        "lock_hashes": dict(lock_hashes),
        "policy_hashes": dict(policy_hashes),
        "release": dict(release),
    }


__all__ = [
    "BUILD_INVENTORY_SCHEMA_VERSION",
    "BuildInputs",
    "CYCLONEDX_SPEC_VERSION",
    "EvidenceDocumentError",
    "render_build_inventory",
    "render_license_report",
    "verify_consumer_archive",
    "render_runtime_sbom",
]


def render_license_report(
    *,
    repo_root: Path,
    subject: Mapping[str, Any],
    profile_id: str,
    configuration: str,
    release: Mapping[str, Any],
    observed: ReconciledClosure | None = None,
    consumer_verification: Mapping[str, Any] | None = None,
) -> dict[str, Any]:
    """Evaluate reviewed authorities and serialize one subject/configuration result."""
    import json
    from dataclasses import asdict

    from tools.license_inventory import INVENTORY_PATH, read_inventory
    from tools.license_policy import SNAPSHOT_PATH, evaluate_licenses, read_policy
    from tools.release_evidence_admission import digest_file

    policy = read_policy(repo_root)
    inventory = read_inventory(repo_root)
    if observed is None:
        from tools.license_runtime import reviewed_runtime_closure

        observed = reviewed_runtime_closure(repo_root, profile_id, configuration)
    evaluation = evaluate_licenses(
        policy,
        inventory,
        observed=observed,
        profile=profile_id,
        configuration=configuration,
    )
    if evaluation.failures:
        raise EvidenceDocumentError(
            "license-policy-failed",
            "reviewed consumer license evidence failed: " + ", ".join(sorted({f.rule_id for f in evaluation.failures})),
        )
    from tools.license_runtime import validate_dependency_legal_evidence

    if consumer_verification is not None:
        validate_dependency_legal_evidence(
            inventory,
            consumer_verification["installed_versions"],
            consumer_verification.get("dependency_legal_evidence"),
            profile=profile_id,
        )
    elif observed.components:
        raise EvidenceDocumentError(
            "license-wheel-evidence",
            "selected dependency wheel legal evidence is required",
        )
    decisions = json.loads(evaluation.as_json())["decisions"]
    reached = {d.component_id for d in evaluation.decisions}
    notices = {(e.path, e.sha256) for c in inventory.components if c.component_id in reached for e in c.notices}
    exceptions = [
        {**asdict(e), "unmodified": True, "verified": True}
        for e in policy.authorized_exceptions
        if e.component_id in reached
    ]
    # JSON round trip normalizes tuple fields for exact verifier replay.
    report = json.loads(
        json.dumps(
            {
                "schema_version": "raes-license-report/v1",
                "subject": dict(subject),
                "release": dict(release),
                "profile": profile_id,
                "configuration": configuration,
                "policy_sha256": policy.sha256,
                "snapshot_sha256": digest_file(repo_root / SNAPSHOT_PATH)[1],
                "inventory_sha256": digest_file(repo_root / INVENTORY_PATH)[1],
                "decisions": decisions,
                "authorized_exceptions": exceptions,
                "required_notices": [{"path": path, "sha256": digest} for path, digest in sorted(notices)],
                "retained_license_bundle": {
                    path: {
                        "sha256": digest_file(repo_root / path)[1],
                        "text": (repo_root / path).read_text(encoding="utf-8"),
                    }
                    for path in sorted(
                        {
                            INVENTORY_PATH,
                            SNAPSHOT_PATH,
                            "LICENSE",
                            _NOTICES_FILENAME,
                            *(p for p, _ in notices),
                        }
                    )
                },
                "consumer_verification": consumer_verification,
                "status": "pass",
            }
        )
    )

    from tools.release_evidence_admission import MAX_EVIDENCE_BYTES

    if len((json.dumps(report, indent=2, sort_keys=True) + "\n").encode("utf-8")) >= MAX_EVIDENCE_BYTES:
        raise EvidenceDocumentError("license-report-size", "retained license report exceeds JSON byte limit")
    return report


def verify_consumer_archive(repo_root: Path, artifact: Path, role: str, *, release_version: str | None = None) -> None:
    """Reconcile every member to reviewed source or bounded generated metadata."""
    import tomllib

    from tools.license_inventory import (
        archive_members,
        inspect_artifacts,
        read_inventory,
    )
    from tools.verified_tree_archive import TreeLimits

    if role not in {"wheel", "sdist"}:
        raise EvidenceDocumentError("license-artifact-role", "unsupported archive role")
    # Apply shared limits and nested-archive rejection first.
    inspect_artifacts([artifact])
    inventory = read_inventory(repo_root)
    files = dict(
        archive_members(
            artifact,
            16 * 1024 * 1024,
            TreeLimits(20000, 20000, 0, 256 * 1024 * 1024, False),
        )
    )
    version = _checkout_release_version(repo_root, release_version)
    stem = f"openrae_sdl-{version}"
    files = _archive_relative_files(files, role, stem)
    project = tomllib.loads((repo_root / _PYPROJECT_PATH).read_text())["project"]
    expected = _expected_archive_files(repo_root, inventory, role)
    if role == "wheel":
        for name in ("LICENSE", _NOTICES_FILENAME):
            expected[stem + ".dist-info/licenses/" + name] = (repo_root / name).read_bytes()
        expected["raes_contracts/_corpus/provenance/THIRD_PARTY_NOTICES.md"] = (
            repo_root / _NOTICES_FILENAME
        ).read_bytes()
    if any(files.get(path) != payload for path, payload in expected.items()):
        raise EvidenceDocumentError(_ARTIFACT_SOURCE, "packaged source differs from reviewed checkout")
    metadata_path = stem + ".dist-info/METADATA" if role == "wheel" else "PKG-INFO"
    generated = {metadata_path}
    if role == "wheel":
        generated.update(stem + ".dist-info/" + name for name in ("WHEEL", "RECORD", "entry_points.txt"))
    if set(files) != set(expected) | generated:
        raise EvidenceDocumentError(
            "license-artifact-unreviewed",
            "archive member set differs from reviewed inventory",
        )
    _verify_metadata(repo_root, files, metadata_path, project, version)
    _verify_wheel_metadata_if_needed(repo_root, files, stem, project, role)


def _verify_wheel_record(files: Mapping[str, bytes], stem: str) -> None:
    record_path = stem + ".dist-info/RECORD"
    rows = list(csv.reader(io.StringIO(files[record_path].decode())))
    if (
        any(len(row) != 3 for row in rows)
        or len({row[0] for row in rows}) != len(rows)
        or {row[0] for row in rows} != set(files)
    ):
        raise EvidenceDocumentError(_ARTIFACT_METADATA, "wheel RECORD member set differs")
    for path, digest, size in rows:
        _verify_record_row(files, record_path, path, digest, size)


def _verify_metadata(
    repo_root: Path, files: Mapping[str, bytes], metadata_path: str, project: Mapping[str, Any], version: str
) -> None:
    metadata = BytesParser().parsebytes(files[metadata_path])
    requirements = [
        *project["dependencies"],
        *(r + '; extra == "distributed"' for r in project["optional-dependencies"]["distributed"]),
    ]
    fields = {
        "Metadata-Version": "2.5",
        "Name": "openrae-sdl",
        "Version": version,
        "Summary": project["description"],
        "Requires-Python": str(SpecifierSet(project["requires-python"])),
        "License-Expression": "MIT",
        "Description-Content-Type": "text/markdown",
    }
    if (
        any(metadata.get_all(key, []) != [value] for key, value in fields.items())
        or set(metadata.keys()) - {*fields, "Requires-Dist", "Provides-Extra", "Classifier", "License-File"}
        or set(metadata.get_all("Classifier", [])) != set(project["classifiers"])
        or set(metadata.get_all("License-File", [])) != set(project["license-files"])
    ):
        raise EvidenceDocumentError(_ARTIFACT_METADATA, "unexpected generated metadata fields")
    _verify_metadata_requirements(repo_root, metadata, version, requirements)


def _verify_wheel_metadata(repo_root: Path, files: Mapping[str, bytes], stem: str, project: Mapping[str, Any]) -> None:
    wheel = BytesParser().parsebytes(files[stem + ".dist-info/WHEEL"])
    if (
        wheel.get_all("Wheel-Version", []) != ["1.0"]
        or wheel.get_all("Root-Is-Purelib", []) != ["true"]
        or wheel.get_all("Generator", [])
        != [
            "hatchling "
            + tomllib.loads((repo_root / _PYPROJECT_PATH).read_text())["build-system"]["requires"][0].split("==")[1]
        ]
        or wheel.get_all("Tag", []) != ["py3-none-any"]
        or set(wheel.keys()) - {"Wheel-Version", "Generator", "Root-Is-Purelib", "Tag"}
    ):
        raise EvidenceDocumentError(_ARTIFACT_METADATA, "unexpected wheel fields")
    import configparser

    entries = configparser.ConfigParser()
    entries.read_string(files[stem + ".dist-info/entry_points.txt"].decode())
    if entries.sections() != ["console_scripts"] or dict(entries["console_scripts"]) != project["scripts"]:
        raise EvidenceDocumentError(_ARTIFACT_METADATA, "entry points differ from reviewed project")
    _verify_wheel_record(files, stem)


def _verify_wheel_metadata_if_needed(
    repo_root: Path, files: Mapping[str, bytes], stem: str, project: Mapping[str, Any], role: str
) -> None:
    if role == "wheel":
        _verify_wheel_metadata(repo_root, files, stem, project)


def _expected_archive_files(repo_root: Path, inventory: Inventory, role: str) -> dict[str, bytes]:
    expected = {}
    resources = _project_resource_targets(repo_root, role)
    for path, digest, owner in inventory.files:
        if source_digest(repo_root, path) != digest:
            raise EvidenceDocumentError(_ARTIFACT_SOURCE, "reviewed source digest differs")
        target = resources.get(path) or _archive_target(path, role)
        if target is None:
            continue
        record = next(c for c in inventory.components if c.component_id == owner)
        if record.scope == "tool":
            raise EvidenceDocumentError("license-artifact-tool", "tool source enters consumer archive")
        expected[target] = (repo_root / path).read_bytes()
    return expected


def _project_resource_targets(repo_root: Path, role: str) -> dict[str, str]:
    """Map each served project document to its archive member."""
    targets = tomllib.loads((repo_root / _PYPROJECT_PATH).read_text())["tool"]["hatch"]["build"]["targets"]
    return {
        source.removeprefix("../../"): member if role == "sdist" else member.removeprefix(_PACKAGES_PREFIX)
        for source, member in targets["sdist"]["force-include"].items()
        if member.startswith(_PACKAGES_PREFIX)
    }


def _archive_relative_files(files: dict[str, bytes], role: str, stem: str) -> dict[str, bytes]:
    if role == "sdist":
        prefix = stem + "/"
        if any(not path.startswith(prefix) for path in files):
            raise EvidenceDocumentError(_ARTIFACT_SOURCE, "invalid source archive root")
        files = {path.removeprefix(prefix): payload for path, payload in files.items()}
    return files


def _archive_target(path: str, role: str) -> str | None:
    if path.startswith("implementations/python/packages/"):
        target = path.removeprefix("implementations/python/packages/")
        if role == "sdist":
            target = _PACKAGES_PREFIX + target
    elif path.startswith("contracts/"):
        target = ("_corpus/" if role == "sdist" else "raes_contracts/_corpus/") + path.removeprefix("contracts/")
    elif role == "sdist" and path in {
        "README.md",
        "LICENSE",
        _NOTICES_FILENAME,
        _PYPROJECT_PATH,
        "implementations/python/hatch_build.py",
    }:
        target = path.rsplit("/", 1)[-1]
    else:
        target = None
    return target


def _verify_record_row(files: Mapping[str, bytes], record_path: str, path: str, digest: str, size: str) -> None:
    wanted = "sha256=" + base64.urlsafe_b64encode(bytes.fromhex(sha256_hex(files[path]))).rstrip(b"=").decode()
    if (path == record_path and (digest or size)) or (
        path != record_path and (digest != wanted or size != str(len(files[path])))
    ):
        raise EvidenceDocumentError(_ARTIFACT_METADATA, "wheel RECORD digest differs")


def _verify_metadata_requirements(
    repo_root: Path, metadata: Message, version: str, requirements: Sequence[str]
) -> None:
    if (
        canonicalize_name(str(metadata.get("Name", ""))) != "openrae-sdl"
        or metadata.get("Version") != version
        or metadata.get("License-Expression") != "MIT"
        or metadata.get_all("Provides-Extra", []) != ["distributed"]
        or {str(Requirement(r)) for r in metadata.get_all("Requires-Dist", [])}
        != {str(Requirement(r)) for r in requirements}
        or metadata.get_payload(decode=True).decode("utf-8").strip() != (repo_root / "README.md").read_text().strip()
    ):
        raise EvidenceDocumentError(
            _ARTIFACT_METADATA,
            "generated metadata differs from reviewed project",
        )


def _checkout_release_version(repo_root: Path, release_version: str | None) -> str:
    from tools.research_evidence import RELEASE_MANAGED_VERSION_SOURCE

    version_source = (repo_root / RELEASE_MANAGED_VERSION_SOURCE).read_bytes()
    match = re.search(rb'^__version__ = "([^"\n]+)"', version_source, re.MULTILINE)
    if match is None:
        raise EvidenceDocumentError("license-artifact-version", "missing checkout version")
    version = match[1].decode("ascii")
    if release_version is not None and version != release_version.removeprefix("v"):
        raise EvidenceDocumentError("license-artifact-version", "checkout version differs from release")
    return version
