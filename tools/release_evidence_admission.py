#!/usr/bin/env python3
"""Admit one release's exact output subjects and their authenticated evidence.

ADR-107 binds the complete release identity to the exact bytes a publisher will
consume. This module builds that binding and, at each publisher handoff, refuses
it before any usable output is produced. Absent or rejected evidence is a
failure, never an optional report.

Every document read here is untrusted parser input even after transfer, so
reads are size-bounded and structurally checked. Signature, certificate and
issuer verification belong to the maintained verifier (`gh attestation
verify`); this module consumes the producer identity that verifier established
and decides release association against reviewed policy.
"""

from __future__ import annotations

import json
import re
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import TYPE_CHECKING, Any, TypedDict, Unpack

if TYPE_CHECKING:
    from tools.release_evidence_sbom import ReconciledClosure

from raes_contracts.digests import sha256_hasher
from raes_contracts.errors import EvidenceIntegrityError, InvalidInputError

from tools.policy.common import bounded_integer_parser

# Parsed JSON is an untyped document tree; naming it is clearer than `Any`.
type JsonValue = "str | int | float | bool | None | list[JsonValue] | dict[str, JsonValue]"

_SUBJECT_MISSING = "admission-subject-missing"
_INDEX_UNSUPPORTED = "admission-index-unsupported"


SCHEMA_VERSION = "raes-release-evidence/v1"
BUILD_INVENTORY_SCHEMA_VERSION = "raes-build-inventory/v1"

# The evidence index travels with the evidence it describes, so candidate build
# code could rewrite both before they are uploaded. The required evidence set is
# therefore fixed here rather than read out of the index: an index naming fewer
# sidecars must not discharge the obligation to carry them.
BUILD_INVENTORY_FILENAME = "build-inventory.json"
INDEX_FILENAME = "release-evidence-index.json"
REQUIRED_EVIDENCE = (
    BUILD_INVENTORY_FILENAME,
    "sdist.cdx.json",
    "wheel.cdx.json",
    "sdist.distributed.cdx.json",
    "wheel.distributed.cdx.json",
    "wheel.base.licenses.json",
    "wheel.distributed.licenses.json",
    "sdist.base.licenses.json",
    "sdist.distributed.licenses.json",
)

# Evidence documents are small structured records. The bound keeps a malformed
# or hostile sidecar from being parsed unbounded at a publication boundary.
MAX_EVIDENCE_BYTES = 4 * 1024 * 1024
_READ_CHUNK = 1024 * 1024

# Shared with the publication boundary, which derives the expected release
# filenames from these same suffixes.
WHEEL_SUFFIX = ".whl"
SDIST_SUFFIX = ".tar.gz"
_DERIVED_DIRECTORY = "from-sdist"


class AdmissionError(EvidenceIntegrityError):
    """An admission failure carrying a stable, publishable failure code."""

    def __init__(self, code: str, message: str) -> None:
        super().__init__(message)
        self.code = code


class _DuplicateKeyError(InvalidInputError):
    """A JSON object repeats a member name; it controls the flow of this module only."""


class _IntegerDigitLimitError(InvalidInputError):
    """A JSON integer exceeds the interpreter digit limit; it controls the flow of this module only."""


@dataclass(frozen=True)
class ReleaseIdentity:
    """The run that produced a release, as one value.

    These six fields are always produced, recorded and checked together, so
    passing them as a group keeps a caller from supplying five of six or
    transposing two strings of the same shape.
    """

    repository: str
    source_sha: str
    workflow_ref: str
    # The producer workflow's own revision. ADR-107 keeps this distinct from the
    # candidate source revision; they are different identities.
    workflow_sha: str
    run_id: str
    run_attempt: str
    tag: str


@dataclass(frozen=True)
class ProducerIdentity:
    """The producer a maintained verifier established for an attestation."""

    issuer: str
    repository: str
    workflow_ref: str


def digest_file(path: Path, *, root: Path | None = None) -> tuple[int, str]:
    """Return the exact size and SHA-256 of one regular file."""

    if not path.is_file() or path.is_symlink():
        raise AdmissionError(_SUBJECT_MISSING, f"{path.name} is not a regular file")
    try:
        resolved = path.resolve(strict=True)
        resolved_root = root.resolve(strict=True) if root is not None else None
    except (OSError, RuntimeError) as exc:
        raise AdmissionError(_SUBJECT_MISSING, f"{path.name} is not a regular file") from exc
    if not resolved.is_file():
        raise AdmissionError(_SUBJECT_MISSING, f"{path.name} is not a regular file")
    if resolved_root is not None and not resolved.is_relative_to(resolved_root):
        raise AdmissionError("admission-index-path", "subject path escapes its directory")
    digest = sha256_hasher()
    size = 0
    with resolved.open("rb") as handle:
        while chunk := handle.read(_READ_CHUNK):
            size += len(chunk)
            digest.update(chunk)
    return size, digest.hexdigest()


def _single(paths: Sequence[Path], role: str) -> Path:
    if len(paths) != 1:
        raise AdmissionError(
            "admission-subject-cardinality",
            f"expected exactly one {role}, found {len(paths)}",
        )
    return paths[0]


def _distribution_files(distribution_dir: Path) -> tuple[Path, Path, Path]:
    wheels = sorted(p for p in distribution_dir.glob("*.whl") if p.is_file())
    sdists = sorted(p for p in distribution_dir.glob(f"*{SDIST_SUFFIX}") if p.is_file())
    derived = sorted(p for p in (distribution_dir / _DERIVED_DIRECTORY).glob("*.whl") if p.is_file())
    return (
        _single(wheels, "release wheel"),
        _single(sdists, "source distribution"),
        _single(derived, "sdist-built wheel"),
    )


def build_evidence_index(
    *,
    distribution_dir: Path,
    evidence_dir: Path,
    identity: ReleaseIdentity,
    profile_id: str,
    policy_hashes: Mapping[str, str],
) -> dict[str, Any]:
    """Bind every output subject and evidence document to one release identity."""

    wheel, sdist, derived = _distribution_files(distribution_dir)

    def _record(role: str, path: Path, derived_from: str | None = None) -> dict[str, Any]:
        size, sha256 = digest_file(path, root=distribution_dir)
        record: dict[str, Any] = {
            "role": role,
            "path": path.relative_to(distribution_dir).as_posix(),
            "filename": path.name,
            "size": size,
            "sha256": sha256,
        }
        if derived_from is not None:
            record["derived_from"] = derived_from
            record["parent_sha256"] = digest_file(sdist, root=distribution_dir)[1]
        return record

    # `subjects` is the published set the publishers actually consume. The
    # sdist-built wheel is a build-time test subject that is never uploaded, so
    # it keeps its own digest-bound identity in `test_subjects` rather than
    # joining a set the publisher is then expected to produce.
    subjects = [_record("wheel", wheel), _record("sdist", sdist)]
    test_subjects = [_record("derived-test-wheel", derived, sdist.name)]

    evidence = []
    for path in sorted(evidence_dir.iterdir()):
        if not path.is_file() or path.is_symlink() or path.name == INDEX_FILENAME:
            continue
        size, sha256 = digest_file(path, root=evidence_dir)
        evidence.append({"filename": path.name, "size": size, "sha256": sha256})

    return {
        "schema_version": SCHEMA_VERSION,
        "release": {
            "repository": identity.repository,
            "source_sha": identity.source_sha,
            "workflow_ref": identity.workflow_ref,
            "workflow_sha": identity.workflow_sha,
            "run_id": identity.run_id,
            "run_attempt": identity.run_attempt,
            "tag": identity.tag,
        },
        "profile": {"python_closure_profile_id": profile_id},
        "policy": dict(policy_hashes),
        "subjects": subjects,
        "test_subjects": test_subjects,
        "evidence": evidence,
    }


def load_bounded_json(path: Path, declared_sha256: str) -> JsonValue:
    size, sha256 = digest_file(path)
    if sha256 != declared_sha256:
        raise AdmissionError(
            "admission-evidence-digest-mismatch",
            f"{path.name} does not match its recorded digest",
        )
    if size > MAX_EVIDENCE_BYTES:
        raise AdmissionError(
            "admission-evidence-oversized",
            f"{path.name} exceeds the evidence size bound",
        )
    try:
        document = json.loads(
            path.read_text(encoding="utf-8"),
            object_pairs_hook=_reject_duplicate_keys,
            parse_int=_bounded_integer,
        )
        _check_tree(document)
    except (
        OSError,
        UnicodeDecodeError,
        json.JSONDecodeError,
        _DuplicateKeyError,
        _IntegerDigitLimitError,
        RecursionError,
    ) as exc:
        raise AdmissionError("admission-evidence-unparsable", f"{path.name} could not be parsed") from exc
    else:
        return document


def _check_tree(document: JsonValue) -> None:
    pending = [(document, 0)]
    count = 0
    while pending:
        value, depth = pending.pop()
        count += 1
        if depth > 32 or count > 50000:
            raise AdmissionError("admission-evidence-complexity", "evidence exceeds structural bounds")
        if isinstance(value, dict):
            pending.extend((v, depth + 1) for v in value.values())
        elif isinstance(value, list):
            pending.extend((v, depth + 1) for v in value)
        elif isinstance(value, float):
            raise AdmissionError(
                "admission-evidence-number",
                "floating point evidence values are not accepted",
            )


def _safe_relative(value: object) -> bool:
    return (
        isinstance(value, str)
        and bool(value)
        and "\\" not in value
        and not value.startswith("/")
        and all(p not in {"", ".", ".."} for p in value.split("/"))
    )


def _validate_index(index: Mapping[str, Any]) -> None:
    if not isinstance(index, dict) or set(index) != {
        "schema_version",
        "release",
        "profile",
        "policy",
        "subjects",
        "test_subjects",
        "evidence",
    }:
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid evidence index shape")
    _validate_index_sections(index)
    _validate_index_identity(index)
    _validate_records(index)
    _validate_index_subjects(index)


def read_evidence_index(evidence_dir: Path) -> dict[str, Any]:
    """Admit bounded index syntax, shape and contained paths before field access."""
    path = evidence_dir / INDEX_FILENAME
    if not path.is_file() or path.is_symlink():
        raise AdmissionError("admission-index-absent", "evidence index is absent")
    if path.stat().st_size > MAX_EVIDENCE_BYTES:
        raise AdmissionError("admission-evidence-oversized", "evidence index exceeds size bound")
    document = load_bounded_json(path, digest_file(path)[1])
    _validate_index(document)
    for record in document["evidence"]:
        candidate = evidence_dir / record["filename"]
        if not candidate.resolve().is_relative_to(evidence_dir.resolve()):
            raise AdmissionError("admission-index-path", "evidence path escapes its directory")
    return document


def _reject_duplicate_keys(
    pairs: Sequence[tuple[str, JsonValue]],
) -> dict[str, JsonValue]:
    seen: dict[str, JsonValue] = {}
    for key, value in pairs:
        if key in seen:
            raise _DuplicateKeyError("JSON object repeats a member name")
        seen[key] = value
    return seen


_bounded_integer = bounded_integer_parser(
    lambda: _IntegerDigitLimitError("JSON integer exceeds the interpreter digit limit")
)


def _sbom_subject_digest(document: JsonValue) -> str | None:
    """Return the SHA-256 the document binds itself to, if it binds one."""

    metadata = document.get("metadata") if isinstance(document, Mapping) else None
    component = metadata.get("component") if isinstance(metadata, Mapping) else None
    hashes = component.get("hashes") if isinstance(component, Mapping) else None
    return next(
        (
            entry["content"]
            for entry in (hashes or ())
            if isinstance(entry, Mapping) and entry.get("alg") == "SHA-256" and isinstance(entry.get("content"), str)
        ),
        None,
    )


def _verify_subjects(distribution_dir: Path, index: Mapping[str, Any]) -> dict[str, str]:
    """Match the distribution directory exactly against the admitted subject set.

    Subjects are keyed by relative path: the sdist-built wheel shares a basename
    with the directly built release wheel, so a basename key would let one stand
    in for the other.
    """

    declared = {item["path"]: item for item in index["subjects"]}
    present: dict[str, Path] = {}
    unexpected: list[str] = []
    for entry in sorted(distribution_dir.iterdir()):
        relative = entry.name
        if entry.is_file() and not entry.is_symlink():
            present[relative] = entry
        else:
            # A publisher consumes the downloaded distribution set only. A
            # nested directory here (a build-time `from-sdist/` tree, say) is
            # not part of that set and must not be published alongside it.
            unexpected.append(relative)
    unexpected.extend(sorted(set(present) - set(declared)))
    if unexpected:
        raise AdmissionError(
            "admission-unexpected-distribution",
            f"distribution directory carries undeclared entries: {sorted(unexpected)}",
        )
    digests: dict[str, str] = {}
    for relative, record in declared.items():
        path = present.get(relative)
        if path is None:
            raise AdmissionError(_SUBJECT_MISSING, f"declared subject {relative} is absent")
        size, sha256 = digest_file(path, root=distribution_dir)
        if size != record["size"] or sha256 != record["sha256"]:
            raise AdmissionError(
                "admission-subject-digest-mismatch",
                f"{relative} does not match its admitted bytes",
            )
        digests[relative] = sha256
    return digests


def _require_declared_set(evidence_dir: Path, declared: Mapping[str, Any]) -> None:
    """The directory must hold exactly the declared documents, plus the index.

    The required set is fixed here rather than read from the index, so an index
    naming fewer sidecars cannot discharge the obligation to carry them. An
    undeclared sidecar is refused before handoff: the signer and the GitHub
    publisher both consume `evidence/*.json`, so an extra file would otherwise be
    attested and retained without ever being semantically admitted.
    """

    missing_required = sorted(set(REQUIRED_EVIDENCE) - set(declared))
    if missing_required:
        raise AdmissionError(
            "admission-required-evidence-missing",
            f"evidence index does not declare required documents: {missing_required}",
        )
    present = {path.name for path in sorted(evidence_dir.iterdir()) if path.is_file() and not path.is_symlink()}
    unexpected = sorted(present - set(declared) - {INDEX_FILENAME})
    if unexpected:
        raise AdmissionError(
            "admission-unexpected-evidence",
            f"evidence directory carries undeclared documents: {unexpected}",
        )


def _load_declared(evidence_dir: Path, declared: Mapping[str, Any]) -> dict[str, Any]:
    """Read every declared document at the digest the index recorded for it."""

    documents: dict[str, Any] = {}
    for filename, record in declared.items():
        path = evidence_dir / filename
        if not path.is_file() or path.is_symlink():
            raise AdmissionError(
                "admission-evidence-missing",
                f"declared evidence {filename} is absent",
            )
        documents[filename] = load_bounded_json(path, record["sha256"])
    return documents


def _check_document_subjects(filename: str, document: JsonValue, admitted: set[str]) -> None:
    """Every document must describe bytes that were actually admitted."""

    if filename.endswith(".cdx.json"):
        subject = _sbom_subject_digest(document)
        if subject is None or subject not in admitted:
            raise AdmissionError(
                "admission-sbom-foreign-subject",
                f"{filename} does not bind an admitted output subject",
            )
        return
    if isinstance(document, Mapping) and document.get("schema_version") == BUILD_INVENTORY_SCHEMA_VERSION:
        recorded = {item.get("sha256") for item in document.get("subjects", []) or () if isinstance(item, Mapping)}
        if not recorded or not recorded <= admitted:
            raise AdmissionError(
                "admission-inventory-subject-mismatch",
                f"{filename} records a subject that was not admitted",
            )


def _verify_evidence(
    evidence_dir: Path,
    index: Mapping[str, Any],
    subject_digests: Mapping[str, str],
) -> dict[str, str]:
    """Admit the evidence directory against a fixed contract, not the index alone."""

    declared = {record["filename"]: record for record in index["evidence"]}
    _require_declared_set(evidence_dir, declared)
    documents = _load_declared(evidence_dir, declared)

    admitted = set(subject_digests.values())
    for filename, document in documents.items():
        _check_document_subjects(filename, document, admitted)

    digests = {filename: record["sha256"] for filename, record in declared.items()}

    # The index is evidence too. It is not listed in its own `evidence` array,
    # so bind it explicitly and require its attestation alongside the rest.
    index_path = evidence_dir / INDEX_FILENAME
    if not index_path.is_file() or index_path.is_symlink():
        raise AdmissionError(
            "admission-evidence-missing",
            f"{INDEX_FILENAME} is absent from the evidence directory",
        )
    digests[INDEX_FILENAME] = digest_file(index_path)[1]
    return digests


def _verify_attestations(
    digests: Iterable[str],
    attestations: Mapping[str, ProducerIdentity],
    approved_producers: Sequence[ProducerIdentity],
) -> None:
    approved = set(approved_producers)
    for digest in digests:
        producer = attestations.get(digest)
        if producer is None:
            raise AdmissionError(
                "admission-attestation-missing",
                "an admitted artifact has no verified attestation",
            )
        if producer not in approved:
            raise AdmissionError(
                "admission-attestation-foreign-producer",
                "an attestation was produced by an identity that is not approved",
            )


class AdmissionPaths(TypedDict, total=False):
    repo_root: Path | None
    test_subject_dir: Path | None


def verify_admission(
    *,
    distribution_dir: Path,
    evidence_dir: Path,
    index: Mapping[str, Any],
    attestations: Mapping[str, ProducerIdentity],
    approved_producers: Sequence[ProducerIdentity],
    expected: ReleaseIdentity,
    policy_hashes: Mapping[str, str],
    **paths: Unpack[AdmissionPaths],
) -> None:
    """Refuse the release unless every subject and sidecar is admissible.

    Expected identities come from the trusted verifying context, never from the
    evidence being verified, so a replayed or foreign bundle cannot describe
    itself into acceptance.
    """

    unknown = paths.keys() - AdmissionPaths.__annotations__.keys()
    if unknown:
        raise TypeError(f"verify_admission() got an unexpected keyword argument {next(iter(unknown))!r}")
    repo_root = paths.get("repo_root")
    test_subject_dir = paths.get("test_subject_dir")
    _validate_index(index)
    if index.get("schema_version") != SCHEMA_VERSION:
        raise AdmissionError(
            _INDEX_UNSUPPORTED,
            "evidence index schema version is not supported",
        )

    release = index.get("release")
    if not isinstance(release, Mapping):
        raise AdmissionError(_INDEX_UNSUPPORTED, "evidence index has no release identity")
    if any(release.get(field) != getattr(expected, field) for field in ReleaseIdentity.__dataclass_fields__):
        raise AdmissionError(
            "admission-run-identity-mismatch",
            "evidence was produced by a different repository, run, attempt or source revision",
        )

    recorded_policy = index.get("policy")
    if not isinstance(recorded_policy, Mapping) or dict(recorded_policy) != dict(policy_hashes):
        raise AdmissionError(
            "admission-policy-hash-mismatch",
            "evidence records policy hashes that differ from the verifying tree",
        )

    subject_digests = _verify_subjects(distribution_dir, index)
    evidence_digests = _verify_evidence(evidence_dir, index, subject_digests)
    from tools import REPO_ROOT

    _verify_license_reports(repo_root or REPO_ROOT, distribution_dir, evidence_dir, index, test_subject_dir)
    _verify_attestations(
        [*subject_digests.values(), *evidence_digests.values()],
        attestations,
        approved_producers,
    )


def _verify_license_reports(
    repo_root: Path, distribution_dir: Path, evidence_dir: Path, index: Mapping[str, Any], test_subject_dir: Path | None
) -> None:
    from tools.release_evidence_documents import (
        render_license_report,
        verify_consumer_archive,
    )

    records = {r["filename"]: r for r in index["evidence"]}
    inventory = load_bounded_json(evidence_dir / BUILD_INVENTORY_FILENAME, records[BUILD_INVENTORY_FILENAME]["sha256"])
    if not isinstance(inventory, Mapping):
        raise AdmissionError("admission-inventory-shape", "build inventory must be an object")
    subjects = [{k: r[k] for k in ("role", "filename", "sha256")} for r in index["subjects"]]
    if inventory.get("subjects") != subjects or inventory.get("release") != index["release"]:
        raise AdmissionError(
            "admission-inventory-subject-mismatch",
            "inventory must bind the exact publication set and producer",
        )
    test, test_path = _verify_test_subject(repo_root, index, test_subject_dir, inventory)
    for subject in subjects:
        verify_consumer_archive(
            repo_root,
            distribution_dir / subject["filename"],
            subject["role"],
            release_version=index["release"]["tag"],
        )
        if subject["role"] == "sdist":
            subject = {**subject, "test_subject": inventory["test_subjects"][0]}
        for configuration in ("base", "distributed"):
            filename = f"{subject['role']}.{configuration}.licenses.json"
            document = load_bounded_json(evidence_dir / filename, records[filename]["sha256"])
            result = _consumer_result(document)
            closure = _replay_runtime_sbom(
                repo_root,
                distribution_dir,
                evidence_dir,
                index,
                subject,
                configuration,
                RuntimeReplay(test_path, records, result["installed_versions"]),
            )
            from tools.consumer_verification import validate_result

            validate_result(
                document.get("consumer_verification"),
                subject=subject,
                installed_artifact=_installed_artifact(subject, test),
                profile=index["profile"]["python_closure_profile_id"],
                configuration=configuration,
                installed_versions=result["installed_versions"],
            )
            expected = render_license_report(
                repo_root=repo_root,
                subject=subject,
                profile_id=index["profile"]["python_closure_profile_id"],
                configuration=configuration,
                release=index["release"],
                observed=closure,
                consumer_verification=document["consumer_verification"],
            )
            if document != expected:
                raise AdmissionError(
                    "admission-license-replay",
                    "license verdict differs from independent reviewed policy replay",
                )
    _verify_build_inputs(repo_root, index, inventory)


@dataclass(frozen=True)
class RuntimeReplay:
    test_path: Path
    records: Mapping[str, Any]
    installed_versions: Mapping[str, str]


def _replay_runtime_sbom(
    repo_root: Path,
    distribution_dir: Path,
    evidence_dir: Path,
    index: Mapping[str, Any],
    subject: Mapping[str, Any],
    configuration: str,
    replay: RuntimeReplay,
) -> ReconciledClosure:
    test_path = replay.test_path
    records = replay.records
    installed_versions = replay.installed_versions
    import tomllib

    from tools.generate_python_closures import reviewed_python_full_version
    from tools.generate_python_closures_locks import target_environment
    from tools.python_closure_profiles import load_python_closure_profile
    from tools.release_evidence_documents import render_runtime_sbom
    from tools.release_evidence_sbom import (
        reconcile_runtime_closure,
        wheel_metadata,
    )

    profile = load_python_closure_profile(repo_root, index["profile"]["python_closure_profile_id"])
    markers = target_environment(
        profile.python_version,
        profile.platform,
        full_version=reviewed_python_full_version(profile.python_version, repo_root=repo_root),
    )
    lock = tomllib.loads(profile.project_lock.read_text())
    metadata_path = test_path if subject["role"] == "sdist" else distribution_dir / subject["filename"]
    metadata = wheel_metadata(metadata_path)
    extras = () if configuration == "base" else ("distributed",)
    closure = reconcile_runtime_closure(
        metadata,
        lock=lock,
        environment=markers,
        extras=extras,
        installed_versions=installed_versions,
    )
    from tools.license_runtime import bind_runtime_roots

    bind_runtime_roots(closure, metadata, markers, configuration)
    expected = render_runtime_sbom(
        closure=closure,
        subject_name=str(metadata.name),
        subject_version=str(metadata.version),
        subject_filename=subject["filename"],
        subject_digest=subject["sha256"],
        subject_role=subject["role"],
    )
    expected["configuration"] = configuration
    if subject["role"] == "sdist":
        expected["metadata"]["component"]["properties"].append(
            {"name": "raes:metadata-source-digest", "value": digest_file(test_path)[1]}
        )
    filename = f"{subject['role']}.cdx.json" if configuration == "base" else f"{subject['role']}.distributed.cdx.json"
    actual = load_bounded_json(evidence_dir / filename, records[filename]["sha256"])
    if actual != expected:
        raise AdmissionError(
            "admission-runtime-replay",
            "runtime evidence differs from reviewed configuration closure",
        )

    return closure


__all__ = [
    "BUILD_INVENTORY_SCHEMA_VERSION",
    "ReleaseIdentity",
    "INDEX_FILENAME",
    "REQUIRED_EVIDENCE",
    "MAX_EVIDENCE_BYTES",
    "SCHEMA_VERSION",
    "SDIST_SUFFIX",
    "WHEEL_SUFFIX",
    "AdmissionError",
    "ProducerIdentity",
    "build_evidence_index",
    "digest_file",
    "read_evidence_index",
    "verify_admission",
]

_load_bounded_json = load_bounded_json


def _validate_records(index: Mapping[str, Any]) -> None:
    for key in ("subjects", "test_subjects", "evidence"):
        records = index[key]
        if not isinstance(records, list) or (not records and key != "evidence") or len(records) > 32:
            raise AdmissionError(_INDEX_UNSUPPORTED, "invalid evidence records")
        seen = set()
        for record in records:
            _validate_record(record, key, seen)


def _validate_record(record: Mapping[str, Any], key: str, seen: set[str]) -> None:
    if not isinstance(record, dict):
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid evidence record")
    fields = {"filename", "size", "sha256"}
    if key != "evidence":
        fields |= {"role", "path"}
    if key == "test_subjects":
        fields |= {"derived_from", "parent_sha256"}
    if set(record) != fields:
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid evidence record fields")
    relative = _validate_record_path(record, seen)
    seen.add(relative)


def _validate_record_path(record: Mapping[str, Any], seen: set[str]) -> str:
    filename = record.get("filename")
    relative = record.get("path", filename)
    if (
        not _safe_relative(relative)
        or not _safe_relative(filename)
        or "/" in filename
        or Path(relative).name != filename
        or relative in seen
        or not isinstance(record.get("sha256"), str)
        or not re.fullmatch(r"[0-9a-f]{64}", record["sha256"])
        or type(record.get("size")) is not int
        or record["size"] < 0
    ):
        raise AdmissionError(
            _INDEX_UNSUPPORTED,
            "invalid evidence path, size or digest",
        )
    return relative


def _verify_test_subject(
    repo_root: Path, index: Mapping[str, Any], test_subject_dir: Path | None, inventory: Mapping[str, Any]
) -> tuple[Mapping[str, Any], Path]:
    from tools.release_evidence_documents import verify_consumer_archive

    test = index["test_subjects"][0]
    if inventory.get("test_subjects") != [{k: v for k, v in test.items() if k not in {"size", "path"}}]:
        raise AdmissionError(
            "admission-test-parent-mismatch",
            "inventory must bind the exact test subject",
        )
    if test_subject_dir is None:
        raise AdmissionError(
            "admission-test-subject-missing",
            "derived wheel bytes are required at admission",
        )
    if not test_subject_dir.is_dir() or test_subject_dir.is_symlink():
        raise AdmissionError("admission-test-subject-missing", "derived wheel directory is absent")
    if {p.name for p in test_subject_dir.iterdir()} != {test["filename"]}:
        raise AdmissionError(
            "admission-test-subject-set",
            "test subject directory must contain exactly the derived wheel",
        )
    test_path = test_subject_dir / test["filename"]
    if digest_file(test_path, root=test_subject_dir) != (test["size"], test["sha256"]):
        raise AdmissionError("admission-test-subject-mismatch", "derived wheel bytes differ")
    verify_consumer_archive(repo_root, test_path, "wheel", release_version=index["release"]["tag"])
    return test, test_path


def _consumer_result(document: Mapping[str, Any]) -> Mapping[str, Any]:
    result = document.get("consumer_verification")
    if not isinstance(result, Mapping) or not isinstance(result.get("installed_versions"), dict):
        raise AdmissionError(
            "admission-consumer-verification",
            "observed installation result is required",
        )
    installed = result["installed_versions"]
    if "openrae-sdl" not in installed or any(
        not isinstance(k, str) or not isinstance(v, str) for k, v in installed.items()
    ):
        raise AdmissionError(
            "admission-consumer-verification",
            "observed installation versions are invalid",
        )
    return result


def _installed_artifact(subject: Mapping[str, Any], test: Mapping[str, Any]) -> Mapping[str, Any]:
    return test if subject["role"] == "sdist" else subject


def _validate_index_identity(index: Mapping[str, Any]) -> None:
    if (
        set(index["profile"]) != {"python_closure_profile_id"}
        or not isinstance(index["profile"]["python_closure_profile_id"], str)
        or not index["profile"]["python_closure_profile_id"]
    ):
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid profile identity")
    if set(index["release"]) != set(ReleaseIdentity.__dataclass_fields__) or not all(
        isinstance(v, str) and v for v in index["release"].values()
    ):
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid release identity")


def _validate_index_subjects(index: Mapping[str, Any]) -> None:
    if (
        len(index["subjects"]) != 2
        or {r.get("role") for r in index["subjects"]} != {"wheel", "sdist"}
        or any(r["path"] != r["filename"] for r in index["subjects"])
    ):
        raise AdmissionError(
            "admission-subject-cardinality",
            "expected wheel and sdist publication subjects",
        )
    _validate_test_parent(index)


def _validate_test_parent(index: Mapping[str, Any]) -> None:
    sdist = next(r for r in index["subjects"] if r["role"] == "sdist")
    tests = index["test_subjects"]
    if (
        len(tests) != 1
        or tests[0].get("role") != "derived-test-wheel"
        or tests[0].get("derived_from") != sdist["filename"]
        or tests[0].get("parent_sha256") != sdist["sha256"]
        or tests[0]["path"] != "from-sdist/" + tests[0]["filename"]
    ):
        raise AdmissionError(
            "admission-test-parent-mismatch",
            "derived wheel must bind the parent source archive",
        )


def _validate_index_sections(index: Mapping[str, Any]) -> None:
    if index["schema_version"] != SCHEMA_VERSION or not all(
        isinstance(index[k], dict) for k in ("release", "profile", "policy")
    ):
        raise AdmissionError(_INDEX_UNSUPPORTED, "invalid evidence index identity")


def _verify_build_inputs(repo_root: Path, index: Mapping[str, Any], inventory: Mapping[str, Any]) -> None:
    from tools.release_evidence import native_inputs, tool_inputs

    if inventory.get("native_inputs") != json.loads(json.dumps(native_inputs(repo_root))) or inventory.get(
        "tool_inputs"
    ) != tool_inputs(repo_root, index["profile"]["python_closure_profile_id"]):
        raise AdmissionError(
            "admission-build-inputs",
            "native and resolved tool inputs must match reviewed records",
        )
