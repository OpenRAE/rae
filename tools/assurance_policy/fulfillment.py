"""Checks that each classified formal domain delivers or waives its required artifacts."""

from __future__ import annotations

from dataclasses import dataclass, field
from pathlib import Path

from tools.assurance_policy.levels import (
    ADR_REFS,
    ASSURANCE_FULFILLMENT_RELATIVE_PATH,
    ASSURANCE_POLICY_RELATIVE_PATH,
    FORMAL_DOMAINS_RELATIVE_PATH,
    FULFILLMENT_VALUE,
    fail,
    is_iso_date_waiver,
    load_policy_document,
    policy_level_ids,
    refs_sequence,
    required_artifact_union,
    required_artifacts_by_level,
)
from tools.policy.common import PolicyFailure, safe_repo_path


def _classified_formal_domains(repo_root: Path) -> list[str]:
    """Return repo-relative paths of classified formal-spec subsystems.

    A classified subsystem is an immediate subdirectory of ``specs/formal/`` that
    carries a ``README.md`` -- the domain-marker convention documented in
    ``specs/formal/README.md`` ("Each domain directory should include a short
    README"). This is the independent source of truth the fulfillment registry is
    checked against, so a new ``specs/formal/<domain>/`` that forgets a registry
    entry fails the gate instead of being silently un-tracked.
    """
    formal_dir = repo_root / FORMAL_DOMAINS_RELATIVE_PATH
    if not formal_dir.is_dir():
        return []
    domains: list[str] = []
    for child in sorted(formal_dir.iterdir()):
        if child.is_dir() and (child / "README.md").is_file():
            domains.append(child.relative_to(repo_root).as_posix())
    return domains


def _check_fulfillment_delivered(
    repo_root: Path,
    entry_id: str,
    delivered: object,
    valid_artifact_kinds: set[str],
) -> tuple[set[str], list[PolicyFailure]]:
    """Validate an entry's ``delivered_artifacts`` and return the satisfied kinds.

    A kind counts as delivered only when its kind is valid AND its path resolves
    inside the repo to an existing, non-empty file. An absent list is fine:
    required kinds may all be waived.
    """
    if delivered is not None and not isinstance(delivered, list):
        return set(), [
            fail(
                "assurance-fulfillment-artifact",
                f"{entry_id}.delivered_artifacts must be a YAML list",
                ASSURANCE_FULFILLMENT_RELATIVE_PATH,
            )
        ]
    kinds: set[str] = set()
    failures: list[PolicyFailure] = []
    for index, artifact in enumerate(delivered or []):
        kind, artifact_failures = _delivered_artifact(repo_root, entry_id, index, artifact, valid_artifact_kinds)
        failures.extend(artifact_failures)
        if kind is not None:
            kinds.add(kind)
    return kinds, failures


def _delivered_artifact(
    repo_root: Path, entry_id: str, index: int, artifact: object, valid_artifact_kinds: set[str]
) -> tuple[str | None, list[PolicyFailure]]:
    """Return the artifact's kind when it is valid and its path is admitted, with the failures found."""
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    if not isinstance(artifact, dict):
        return None, [
            fail("assurance-fulfillment-artifact", f"{entry_id}.delivered_artifacts[{index}] must be a mapping", path)
        ]
    kind = artifact.get("kind")
    failures: list[PolicyFailure] = []
    kind_ok = isinstance(kind, str) and kind in valid_artifact_kinds
    if not kind_ok:
        failures.append(
            fail(
                "assurance-fulfillment-artifact",
                f"{entry_id}.delivered_artifacts[{index}].kind must be one of "
                f"{sorted(valid_artifact_kinds)}; got {kind!r}",
                path,
            )
        )
    path_failure = _delivered_path_failure(repo_root, entry_id, index, artifact.get("path"))
    if path_failure is not None:
        failures.append(path_failure)
    return (kind if kind_ok and path_failure is None else None), failures


def _delivered_path_failure(repo_root: Path, entry_id: str, index: int, artifact_path: object) -> PolicyFailure | None:
    message = None
    if not isinstance(artifact_path, str) or not artifact_path.strip():
        message = f"{entry_id}.delivered_artifacts[{index}].path must be a non-empty repo-relative path"
    else:
        resolved = safe_repo_path(repo_root, artifact_path)
        if resolved is None:
            message = f"{entry_id} delivered artifact path escapes the repo root: {artifact_path}"
        elif not resolved.is_file():
            message = f"{entry_id} delivered artifact path does not exist: {artifact_path}"
        elif resolved.stat().st_size == 0:
            message = f"{entry_id} delivered artifact path is empty: {artifact_path}"
    if message is None:
        return None
    return fail("assurance-fulfillment-artifact", message, ASSURANCE_FULFILLMENT_RELATIVE_PATH)


def _check_fulfillment_waived(
    entry_id: str,
    waived: object,
    valid_artifact_kinds: set[str],
) -> tuple[set[str], list[PolicyFailure]]:
    """Validate an entry's ``waived_artifacts`` and return the waived kinds.

    A waiver counts only when it names a valid kind, an ISO ``date``, at least one
    ``tracking`` reference, and a non-empty ``rationale``.
    """
    if waived is not None and not isinstance(waived, list):
        return set(), [
            fail(
                "assurance-fulfillment-waiver",
                f"{entry_id}.waived_artifacts must be a YAML list when present",
                ASSURANCE_FULFILLMENT_RELATIVE_PATH,
            )
        ]
    kinds: set[str] = set()
    failures: list[PolicyFailure] = []
    for index, waiver in enumerate(waived or []):
        kind, waiver_failures = _waiver(entry_id, index, waiver, valid_artifact_kinds)
        failures.extend(waiver_failures)
        if kind is not None:
            kinds.add(kind)
    return kinds, failures


def _waiver(
    entry_id: str, index: int, waiver: object, valid_artifact_kinds: set[str]
) -> tuple[str | None, list[PolicyFailure]]:
    """Return the waived kind when every waiver field is valid, with the failures found."""
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    if not isinstance(waiver, dict):
        return None, [
            fail("assurance-fulfillment-waiver", f"{entry_id}.waived_artifacts[{index}] must be a mapping", path)
        ]
    kind = waiver.get("kind")
    waiver_date = waiver.get("date")
    tracking = waiver.get("tracking")
    rationale = waiver.get("rationale")
    checks = (
        (
            isinstance(kind, str) and kind in valid_artifact_kinds,
            f"{entry_id}.waived_artifacts[{index}].kind must be one of {sorted(valid_artifact_kinds)}; got {kind!r}",
        ),
        (
            is_iso_date_waiver(waiver_date),
            f"{entry_id} waiver for {kind!r} must carry an ISO date (YYYY-MM-DD); got {waiver_date!r}",
        ),
        (
            isinstance(tracking, list) and any(isinstance(ref, str) and ref.strip() for ref in tracking),
            f"{entry_id} waiver for {kind!r} must name at least one tracking reference",
        ),
        (
            isinstance(rationale, str) and bool(rationale.strip()),
            f"{entry_id} waiver for {kind!r} must carry a non-empty rationale",
        ),
    )
    failures = [fail("assurance-fulfillment-waiver", message, path) for ok, message in checks if not ok]
    return (kind if not failures else None), failures


def check_assurance_fulfillment(repo_root: Path, levels: list[object]) -> list[PolicyFailure]:
    """Validate the per-subsystem assurance fulfillment map (issue #485).

    Every classified formal-spec subsystem must appear in the registry; every
    registry subsystem must have a fulfillment entry (and vice-versa); and every
    required artifact kind for the subsystem's FM level -- derived from
    ``assurance-policy.yaml`` -- must be delivered (non-empty repo path) or waived
    (ISO date + tracking reference).
    """
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    raw, failures = load_policy_document(
        repo_root,
        path,
        rule_prefix="assurance-fulfillment",
        missing_message=f"assurance fulfillment map not found: {path}",
    )
    if raw is None:
        return failures
    failures = _fulfillment_header_failures(raw)
    registry, registered_paths, registry_failures = _subsystem_registry(repo_root, raw, policy_level_ids(levels))
    failures.extend(registry_failures)
    # --- coverage: every classified domain dir must be registered ---
    failures.extend(
        fail(
            "assurance-fulfillment-coverage",
            f"classified formal subsystem is absent from the fulfillment registry: {domain_rel}",
            path,
        )
        for domain_rel in _classified_formal_domains(repo_root)
        if domain_rel not in registered_paths
    )
    entry_subsystems, entry_failures = _fulfillment_entries(repo_root, raw, registry, levels)
    failures.extend(entry_failures)
    # --- every registry subsystem must have a fulfillment entry ---
    failures.extend(
        fail(
            "assurance-fulfillment-entry-missing",
            f"classified subsystem {sub_id!r} is in the registry but has no fulfillment entry",
            path,
        )
        for sub_id in registry
        if sub_id not in entry_subsystems
    )
    return failures


def _fulfillment_header_failures(raw: dict[str, object]) -> list[PolicyFailure]:
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    failures: list[PolicyFailure] = []
    if raw.get("fulfillment") != FULFILLMENT_VALUE:
        failures.append(fail("assurance-fulfillment-field", f"fulfillment field must be {FULFILLMENT_VALUE!r}", path))
    if raw.get("policy_ref") != ASSURANCE_POLICY_RELATIVE_PATH:
        failures.append(
            fail("assurance-fulfillment-field", f"policy_ref must be {ASSURANCE_POLICY_RELATIVE_PATH}", path)
        )
    adr_refs = raw.get("adr_refs")
    if not isinstance(adr_refs, list):
        failures.append(fail("assurance-fulfillment-field", "adr_refs must be a YAML list", path))
    else:
        adr_strs = refs_sequence(adr_refs)
        failures.extend(
            fail("assurance-fulfillment-field", f"adr_refs must include {required_adr}", path)
            for required_adr in ADR_REFS
            if required_adr not in adr_strs
        )
    return failures


def _subsystem_registry(
    repo_root: Path, raw: dict[str, object], level_ids: set[str]
) -> tuple[dict[str, dict[str, str | None]], set[str], list[PolicyFailure]]:
    """Read the subsystem registry: {id, path, fm_level}.

    The registry's path boundary is the classified formal-domain set itself --
    immediate `specs/formal/<domain>/` subdirectories carrying a README.md (per
    the issue #485 preflight and the specs/formal/README.md domain-marker
    convention). A registry entry pointing anywhere else
    (some other repo dir that merely happens to hold a README) is rejected, so
    the fulfillment surface cannot drift outside the declared ownership
    boundary.
    """
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    failures: list[PolicyFailure] = []
    subsystems = raw.get("subsystems")
    if not isinstance(subsystems, list):
        failures.append(fail("assurance-fulfillment-field", "subsystems must be a YAML list", path))
        subsystems = []
    state = _RegistryState(formal_domain_paths=set(_classified_formal_domains(repo_root)))
    for index, sub in enumerate(subsystems):
        failures.extend(_registry_entry_failures(repo_root, index, sub, level_ids, state))
    return state.registry, state.registered_paths, failures


@dataclass
class _RegistryState:
    formal_domain_paths: set[str]
    registry: dict[str, dict[str, str | None]] = field(default_factory=dict)
    registered_paths: set[str] = field(default_factory=set)
    seen_ids: set[str] = field(default_factory=set)


def _registry_entry_failures(
    repo_root: Path, index: int, sub: object, level_ids: set[str], state: _RegistryState
) -> list[PolicyFailure]:
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    if not isinstance(sub, dict):
        return [fail("assurance-fulfillment-subsystem", f"subsystems[{index}] must be a mapping", path)]
    sub_id = sub.get("id")
    has_id = isinstance(sub_id, str) and bool(sub_id.strip())
    ident = sub_id if has_id else f"subsystems[{index}]"
    failures: list[PolicyFailure] = []
    if not has_id:
        failures.append(
            fail("assurance-fulfillment-subsystem", f"subsystems[{index}].id must be a non-empty string", path)
        )
    elif sub_id in state.seen_ids:
        failures.append(fail("assurance-fulfillment-subsystem", f"duplicate subsystem id: {sub_id}", path))
    else:
        state.seen_ids.add(sub_id)
    resolved_rel, path_failure = _registry_path(repo_root, ident, sub.get("path"), state)
    if path_failure is not None:
        failures.append(path_failure)
    fm_level = sub.get("fm_level")
    if not isinstance(fm_level, str) or fm_level not in level_ids:
        failures.append(
            fail(
                "assurance-fulfillment-level",
                f"{ident}.fm_level {fm_level!r} is not defined in {ASSURANCE_POLICY_RELATIVE_PATH}",
                path,
            )
        )
        fm_level = None
    if has_id and sub_id not in state.registry:
        state.registry[sub_id] = {"path": resolved_rel, "fm_level": fm_level}
    return failures


def _registry_path(
    repo_root: Path, ident: str, sub_path: object, state: _RegistryState
) -> tuple[str | None, PolicyFailure | None]:
    """Return the registered repo-relative domain path, or the failure that refuses it."""
    message = None
    resolved_rel = None
    if not isinstance(sub_path, str) or not sub_path.strip():
        message = f"{ident}.path must be a non-empty repo-relative path"
    else:
        resolved = safe_repo_path(repo_root, sub_path)
        candidate_rel = resolved.relative_to(repo_root.resolve()).as_posix() if resolved is not None else None
        if candidate_rel is None:
            message = f"{ident}.path escapes the repo root: {sub_path}"
        elif candidate_rel not in state.formal_domain_paths:
            message = (
                f"{ident}.path is not a classified formal-spec domain "
                f"(must be an immediate specs/formal/<domain>/ directory containing README.md): {sub_path}"
            )
        elif candidate_rel in state.registered_paths:
            message = f"{ident}.path duplicates another registry entry's path: {sub_path}"
        else:
            resolved_rel = candidate_rel
            state.registered_paths.add(resolved_rel)
    if message is None:
        return resolved_rel, None
    return None, fail("assurance-fulfillment-subsystem", message, ASSURANCE_FULFILLMENT_RELATIVE_PATH)


def _fulfillment_entries(
    repo_root: Path,
    raw: dict[str, object],
    registry: dict[str, dict[str, str | None]],
    levels: list[object],
) -> tuple[set[str], list[PolicyFailure]]:
    """Check the fulfillment entries keyed by subsystem id; return the covered subsystems."""
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    failures: list[PolicyFailure] = []
    entries = raw.get("entries")
    if not isinstance(entries, list):
        failures.append(fail("assurance-fulfillment-field", "entries must be a YAML list", path))
        entries = []
    required_by_level = required_artifacts_by_level(levels)
    valid_artifact_kinds = required_artifact_union(levels)
    entry_subsystems: set[str] = set()
    for index, entry in enumerate(entries):
        sub_id, entry_failure = _entry_subsystem(index, entry, entry_subsystems, registry)
        if entry_failure is not None:
            failures.append(entry_failure)
            continue
        fm_level = registry[sub_id]["fm_level"]
        required = required_by_level.get(fm_level, set()) if fm_level else set()
        delivered_kinds, deliver_failures = _check_fulfillment_delivered(
            repo_root, sub_id, entry.get("delivered_artifacts"), valid_artifact_kinds
        )
        waived_kinds, waiver_failures = _check_fulfillment_waived(
            sub_id, entry.get("waived_artifacts"), valid_artifact_kinds
        )
        failures.extend([*deliver_failures, *waiver_failures])
        missing_required = sorted(required - delivered_kinds - waived_kinds)
        if missing_required:
            failures.append(
                fail(
                    "assurance-fulfillment-artifacts",
                    f"{sub_id} ({fm_level}) must deliver or waive required artifact kind(s): {missing_required}",
                    path,
                )
            )
    return entry_subsystems, failures


def _entry_subsystem(
    index: int, entry: object, entry_subsystems: set[str], registry: dict[str, dict[str, str | None]]
) -> tuple[str, PolicyFailure | None]:
    """Return the entry's registered subsystem id, or the failure that skips the entry."""
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    sub_id = entry.get("subsystem") if isinstance(entry, dict) else None
    failure = None
    if not isinstance(entry, dict):
        failure = fail("assurance-fulfillment-entry", f"entries[{index}] must be a mapping", path)
    elif not isinstance(sub_id, str) or not sub_id.strip():
        failure = fail("assurance-fulfillment-entry", f"entries[{index}].subsystem must be a non-empty string", path)
    elif sub_id in entry_subsystems:
        failure = fail("assurance-fulfillment-entry", f"duplicate fulfillment entry for subsystem: {sub_id}", path)
    else:
        entry_subsystems.add(sub_id)
        if sub_id not in registry:
            failure = fail(
                "assurance-fulfillment-entry-unknown",
                f"fulfillment entry references subsystem {sub_id!r} not in the registry",
                path,
            )
    return sub_id, failure
