"""Checks that each classified formal domain delivers or waives its required artifacts."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import yaml

from tools.assurance_policy.levels import (
    ADR_REFS,
    ASSURANCE_FULFILLMENT_RELATIVE_PATH,
    ASSURANCE_POLICY_RELATIVE_PATH,
    FORMAL_DOMAINS_RELATIVE_PATH,
    FULFILLMENT_VALUE,
    fail,
    is_iso_date_waiver,
    policy_level_ids,
    refs_sequence,
    required_artifact_union,
    required_artifacts_by_level,
)
from tools.policy.common import YAML_CONTENT_FAILURES, PolicyFailure, safe_repo_path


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
    delivered: Any,
    valid_artifact_kinds: set[str],
) -> tuple[set[str], list[PolicyFailure]]:
    """Validate an entry's ``delivered_artifacts`` and return the satisfied kinds.

    A kind counts as delivered only when its kind is valid AND its path resolves
    inside the repo to an existing, non-empty file.
    """
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    failures: list[PolicyFailure] = []
    kinds: set[str] = set()
    if delivered is None:
        return kinds, failures  # absent list is fine -- required kinds may all be waived.
    if not isinstance(delivered, list):
        return kinds, [
            fail("assurance-fulfillment-artifact", f"{entry_id}.delivered_artifacts must be a YAML list", path)
        ]
    for index, artifact in enumerate(delivered):
        if not isinstance(artifact, dict):
            failures.append(
                fail(
                    "assurance-fulfillment-artifact", f"{entry_id}.delivered_artifacts[{index}] must be a mapping", path
                )
            )
            continue
        kind = artifact.get("kind")
        artifact_path = artifact.get("path")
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
        path_ok = False
        if not isinstance(artifact_path, str) or not artifact_path.strip():
            failures.append(
                fail(
                    "assurance-fulfillment-artifact",
                    f"{entry_id}.delivered_artifacts[{index}].path must be a non-empty repo-relative path",
                    path,
                )
            )
        else:
            resolved = safe_repo_path(repo_root, artifact_path)
            if resolved is None:
                failures.append(
                    fail(
                        "assurance-fulfillment-artifact",
                        f"{entry_id} delivered artifact path escapes the repo root: {artifact_path}",
                        path,
                    )
                )
            elif not resolved.is_file():
                failures.append(
                    fail(
                        "assurance-fulfillment-artifact",
                        f"{entry_id} delivered artifact path does not exist: {artifact_path}",
                        path,
                    )
                )
            elif resolved.stat().st_size == 0:
                failures.append(
                    fail(
                        "assurance-fulfillment-artifact",
                        f"{entry_id} delivered artifact path is empty: {artifact_path}",
                        path,
                    )
                )
            else:
                path_ok = True
        if kind_ok and path_ok:
            kinds.add(kind)
    return kinds, failures


def _check_fulfillment_waived(
    entry_id: str,
    waived: Any,
    valid_artifact_kinds: set[str],
) -> tuple[set[str], list[PolicyFailure]]:
    """Validate an entry's ``waived_artifacts`` and return the waived kinds.

    A waiver counts only when it names a valid kind, an ISO ``date``, at least one
    ``tracking`` reference, and a non-empty ``rationale``.
    """
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    failures: list[PolicyFailure] = []
    kinds: set[str] = set()
    if waived is None:
        return kinds, failures
    if not isinstance(waived, list):
        return kinds, [
            fail("assurance-fulfillment-waiver", f"{entry_id}.waived_artifacts must be a YAML list when present", path)
        ]
    for index, waiver in enumerate(waived):
        if not isinstance(waiver, dict):
            failures.append(
                fail("assurance-fulfillment-waiver", f"{entry_id}.waived_artifacts[{index}] must be a mapping", path)
            )
            continue
        kind = waiver.get("kind")
        waiver_date = waiver.get("date")
        tracking = waiver.get("tracking")
        rationale = waiver.get("rationale")
        kind_ok = isinstance(kind, str) and kind in valid_artifact_kinds
        if not kind_ok:
            failures.append(
                fail(
                    "assurance-fulfillment-waiver",
                    f"{entry_id}.waived_artifacts[{index}].kind must be one of "
                    f"{sorted(valid_artifact_kinds)}; got {kind!r}",
                    path,
                )
            )
        date_ok = is_iso_date_waiver(waiver_date)
        if not date_ok:
            failures.append(
                fail(
                    "assurance-fulfillment-waiver",
                    f"{entry_id} waiver for {kind!r} must carry an ISO date (YYYY-MM-DD); got {waiver_date!r}",
                    path,
                )
            )
        tracking_ok = isinstance(tracking, list) and any(isinstance(ref, str) and ref.strip() for ref in tracking)
        if not tracking_ok:
            failures.append(
                fail(
                    "assurance-fulfillment-waiver",
                    f"{entry_id} waiver for {kind!r} must name at least one tracking reference",
                    path,
                )
            )
        rationale_ok = isinstance(rationale, str) and bool(rationale.strip())
        if not rationale_ok:
            failures.append(
                fail(
                    "assurance-fulfillment-waiver",
                    f"{entry_id} waiver for {kind!r} must carry a non-empty rationale",
                    path,
                )
            )
        if kind_ok and date_ok and tracking_ok and rationale_ok:
            kinds.add(kind)
    return kinds, failures


def check_assurance_fulfillment(repo_root: Path, levels: list[Any]) -> list[PolicyFailure]:
    """Validate the per-subsystem assurance fulfillment map (issue #485).

    Every classified formal-spec subsystem must appear in the registry; every
    registry subsystem must have a fulfillment entry (and vice-versa); and every
    required artifact kind for the subsystem's FM level -- derived from
    ``assurance-policy.yaml`` -- must be delivered (non-empty repo path) or waived
    (ISO date + tracking reference).
    """
    path = ASSURANCE_FULFILLMENT_RELATIVE_PATH
    fulfillment_path = repo_root / path
    if not fulfillment_path.is_file():
        return [fail("assurance-fulfillment-missing", f"assurance fulfillment map not found: {path}", path)]
    try:
        raw = yaml.safe_load(fulfillment_path.read_text(encoding="utf-8"))
    except yaml.YAMLError as exc:
        return [fail("assurance-fulfillment-parse", f"failed to parse {path}: {exc}", path)]
    except YAML_CONTENT_FAILURES:
        return [fail("assurance-fulfillment-parse", f"failed to parse {path}", path)]
    if not isinstance(raw, dict):
        return [fail("assurance-fulfillment-shape", f"{path} must be a YAML mapping at the top level", path)]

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
        for required_adr in ADR_REFS:
            if required_adr not in adr_strs:
                failures.append(fail("assurance-fulfillment-field", f"adr_refs must include {required_adr}", path))

    level_ids = policy_level_ids(levels)
    required_by_level = required_artifacts_by_level(levels)
    valid_artifact_kinds = required_artifact_union(levels)

    # --- subsystem registry: {id, path, fm_level} ---
    # The registry's path boundary is the classified formal-domain set itself --
    # immediate `specs/formal/<domain>/` subdirectories carrying a README.md (per
    # the issue #485 preflight and the specs/formal/README.md domain-marker
    # convention). A registry entry pointing anywhere else
    # (some other repo dir that merely happens to hold a README) is rejected, so
    # the fulfillment surface cannot drift outside the declared ownership
    # boundary.
    formal_domain_paths = set(_classified_formal_domains(repo_root))
    subsystems = raw.get("subsystems")
    if not isinstance(subsystems, list):
        failures.append(fail("assurance-fulfillment-field", "subsystems must be a YAML list", path))
        subsystems = []
    registry: dict[str, dict] = {}
    registered_paths: set[str] = set()
    seen_ids: set[str] = set()
    for index, sub in enumerate(subsystems):
        if not isinstance(sub, dict):
            failures.append(fail("assurance-fulfillment-subsystem", f"subsystems[{index}] must be a mapping", path))
            continue
        sub_id = sub.get("id")
        sub_path = sub.get("path")
        fm_level = sub.get("fm_level")
        ident = sub_id if isinstance(sub_id, str) and sub_id.strip() else f"subsystems[{index}]"
        if not isinstance(sub_id, str) or not sub_id.strip():
            failures.append(
                fail("assurance-fulfillment-subsystem", f"subsystems[{index}].id must be a non-empty string", path)
            )
            sub_id = None
        elif sub_id in seen_ids:
            failures.append(fail("assurance-fulfillment-subsystem", f"duplicate subsystem id: {sub_id}", path))
        else:
            seen_ids.add(sub_id)
        resolved_rel: str | None = None
        if not isinstance(sub_path, str) or not sub_path.strip():
            failures.append(
                fail("assurance-fulfillment-subsystem", f"{ident}.path must be a non-empty repo-relative path", path)
            )
        else:
            resolved = safe_repo_path(repo_root, sub_path)
            if resolved is None:
                failures.append(
                    fail("assurance-fulfillment-subsystem", f"{ident}.path escapes the repo root: {sub_path}", path)
                )
            else:
                candidate_rel = resolved.relative_to(repo_root.resolve()).as_posix()
                if candidate_rel not in formal_domain_paths:
                    failures.append(
                        fail(
                            "assurance-fulfillment-subsystem",
                            f"{ident}.path is not a classified formal-spec domain "
                            f"(must be an immediate specs/formal/<domain>/ directory containing README.md): {sub_path}",
                            path,
                        )
                    )
                elif candidate_rel in registered_paths:
                    failures.append(
                        fail(
                            "assurance-fulfillment-subsystem",
                            f"{ident}.path duplicates another registry entry's path: {sub_path}",
                            path,
                        )
                    )
                else:
                    resolved_rel = candidate_rel
                    registered_paths.add(resolved_rel)
        if not isinstance(fm_level, str) or fm_level not in level_ids:
            failures.append(
                fail(
                    "assurance-fulfillment-level",
                    f"{ident}.fm_level {fm_level!r} is not defined in {ASSURANCE_POLICY_RELATIVE_PATH}",
                    path,
                )
            )
            fm_level = None
        if isinstance(sub_id, str) and sub_id.strip() and sub_id not in registry:
            registry[sub_id] = {"path": resolved_rel, "fm_level": fm_level}

    # --- coverage: every classified domain dir must be registered ---
    for domain_rel in _classified_formal_domains(repo_root):
        if domain_rel not in registered_paths:
            failures.append(
                fail(
                    "assurance-fulfillment-coverage",
                    f"classified formal subsystem is absent from the fulfillment registry: {domain_rel}",
                    path,
                )
            )

    # --- fulfillment entries keyed by subsystem id ---
    entries = raw.get("entries")
    if not isinstance(entries, list):
        failures.append(fail("assurance-fulfillment-field", "entries must be a YAML list", path))
        entries = []
    entry_subsystems: set[str] = set()
    for index, entry in enumerate(entries):
        if not isinstance(entry, dict):
            failures.append(fail("assurance-fulfillment-entry", f"entries[{index}] must be a mapping", path))
            continue
        sub_id = entry.get("subsystem")
        if not isinstance(sub_id, str) or not sub_id.strip():
            failures.append(
                fail("assurance-fulfillment-entry", f"entries[{index}].subsystem must be a non-empty string", path)
            )
            continue
        if sub_id in entry_subsystems:
            failures.append(
                fail("assurance-fulfillment-entry", f"duplicate fulfillment entry for subsystem: {sub_id}", path)
            )
            continue
        entry_subsystems.add(sub_id)
        if sub_id not in registry:
            failures.append(
                fail(
                    "assurance-fulfillment-entry-unknown",
                    f"fulfillment entry references subsystem {sub_id!r} not in the registry",
                    path,
                )
            )
            continue
        fm_level = registry[sub_id]["fm_level"]
        required = required_by_level.get(fm_level, set()) if fm_level else set()
        delivered_kinds, deliver_failures = _check_fulfillment_delivered(
            repo_root, sub_id, entry.get("delivered_artifacts"), valid_artifact_kinds
        )
        failures.extend(deliver_failures)
        waived_kinds, waiver_failures = _check_fulfillment_waived(
            sub_id, entry.get("waived_artifacts"), valid_artifact_kinds
        )
        failures.extend(waiver_failures)
        missing_required = sorted(required - delivered_kinds - waived_kinds)
        if missing_required:
            failures.append(
                fail(
                    "assurance-fulfillment-artifacts",
                    f"{sub_id} ({fm_level}) must deliver or waive required artifact kind(s): {missing_required}",
                    path,
                )
            )

    # --- every registry subsystem must have a fulfillment entry ---
    for sub_id in registry:
        if sub_id not in entry_subsystems:
            failures.append(
                fail(
                    "assurance-fulfillment-entry-missing",
                    f"classified subsystem {sub_id!r} is in the registry but has no fulfillment entry",
                    path,
                )
            )

    return failures
