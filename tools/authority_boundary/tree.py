"""Checks of the repository tree against the authority roots that the manifest declares."""

from __future__ import annotations

import os
from pathlib import Path

from tools.authority_boundary.manifest import (
    AUTHORITY_BOUNDARY_RELATIVE_PATH,
    INTERNAL_TOOLING_SCHEMA_ROOT,
    SCHEMA_NORMATIVE_ROOT,
    SCHEMA_PUBLICATION_MANIFEST,
    check_root_path_shape,
)
from tools.policy.common import PolicyFailure


def _dir_has_content(directory: Path) -> bool:
    """Return True if ``directory`` exists and contains at least one entry
    other than `.keep` placeholder files.

    A directory whose only contents are `.keep` files counts as empty —
    those are placeholder markers, not real artifacts. This catches the
    "I created the root but never put anything in it" failure mode."""
    if not directory.is_dir():
        return False
    for child in directory.iterdir():
        if child.name == ".keep":
            continue
        return True
    return False


def check_root_exists(
    repo_root: Path, authority_roots: list[dict], non_normative_roots: list[dict]
) -> list[PolicyFailure]:
    """Authority roots MUST exist with real content (they are the contract).
    Non-normative roots are CLASSIFIED but not required to exist on disk —
    `research/` and `notes/` are gitignored in this repo, so requiring them
    to exist would fail CI checkouts while passing local dev. The YAML is
    the boundary classifier; presence-on-disk is a separate concern enforced
    only for normative artifacts."""
    failures: list[PolicyFailure] = []
    for entry in authority_roots:
        root_path = entry["root"]
        directory = repo_root / root_path
        if not directory.is_dir():
            failures.append(
                PolicyFailure(
                    "authority-boundary-root-missing",
                    f"authority root '{root_path}' (id={entry['id']!r}) does not exist on disk",
                    root_path,
                )
            )
        elif not _dir_has_content(directory):
            failures.append(
                PolicyFailure(
                    "authority-boundary-root-empty",
                    f"authority root '{root_path}' (id={entry['id']!r}) exists but contains no artifacts",
                    root_path,
                )
            )
    # Non-normative roots are not required to exist on disk. The classified
    # set still feeds into _check_unclassified_top_level so a non-normative
    # dir that DOES exist on disk is accepted rather than flagged.
    return failures


def check_legacy_dirs_absent(repo_root: Path, legacy_dirs: list[str]) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    for legacy in legacy_dirs:
        directory = repo_root / legacy
        if directory.is_dir():
            failures.append(
                PolicyFailure(
                    "authority-boundary-legacy-dir-present",
                    (
                        f"legacy top-level directory '{legacy}' must not exist (ADR-009: transitional paths "
                        "have been migrated and may not reappear)"
                    ),
                    legacy,
                )
            )
    return failures


def check_root_categorisation_overlap(
    authority_roots: list[dict],
    non_normative_roots: list[dict],
    legacy_dirs: list[str],
) -> list[PolicyFailure]:
    """Reject any root that is classified into more than one category.

    A root may be normative, non-normative, or legacy — but not two of those
    at once. ASR-517 turns on the predicate that reference implementations
    *consume* authority rather than bearing it; without this check, a
    manifest could declare ``implementations/`` as both ``authority_roots``
    and ``non_normative_roots`` and pass the existing per-list shape checks.

    Ancestor/descendant overlaps across categories also fail: an authority
    root ``implementations/python/foo/`` cannot coexist with a non-normative
    root ``implementations/`` because the former would force the latter to
    bear partial authority.
    """
    failures: list[PolicyFailure] = []

    authority_by_root = {entry["root"]: entry for entry in authority_roots}
    non_normative_by_root = {entry["root"]: entry for entry in non_normative_roots}

    # Exact-root collisions across the three categories.
    for root_path, entry in authority_by_root.items():
        if root_path in non_normative_by_root:
            failures.append(
                PolicyFailure(
                    "authority-boundary-categorisation-overlap",
                    (
                        f"root '{root_path}' is classified as both authority "
                        f"(id={entry['id']!r}) and non-normative "
                        f"(id={non_normative_by_root[root_path]['id']!r}); each root must have exactly one "
                        "classification"
                    ),
                    AUTHORITY_BOUNDARY_RELATIVE_PATH,
                )
            )

    # Legacy-vs-classified overlap: the legacy floor names top-level dirs
    # (no trailing slash). If any authority or non-normative root has the
    # same first path segment as a legacy entry, the legacy floor is
    # contradicted (the dir is both "must not exist" and "is classified
    # somewhere").
    legacy_set = set(legacy_dirs)
    for entry in authority_roots + non_normative_roots:
        root_path = entry["root"]
        first_segment = Path(root_path).parts[0] if Path(root_path).parts else ""
        if first_segment and first_segment in legacy_set:
            category = "authority" if entry in authority_roots else "non-normative"
            failures.append(
                PolicyFailure(
                    "authority-boundary-categorisation-overlap",
                    (
                        f"{category} root '{root_path}' (id={entry['id']!r}) shares its top-level segment "
                        f"'{first_segment}' with legacy_top_level_dirs; legacy dirs must remain absent and "
                        "may not host a classified root"
                    ),
                    AUTHORITY_BOUNDARY_RELATIVE_PATH,
                )
            )

    # Ancestor/descendant overlaps across the authority vs non-normative
    # lists. e.g. authority `implementations/python/foo/` would force the
    # non-normative `implementations/` to bear partial authority.
    def _is_strict_ancestor(parent: str, child: str) -> bool:
        return child != parent and child.startswith(parent)

    cross_pairs = [
        ("authority", entry, "non-normative", other) for entry in authority_roots for other in non_normative_roots
    ]
    for parent_label, parent_entry, child_label, child_entry in cross_pairs:
        a_root = parent_entry["root"]
        b_root = child_entry["root"]
        if _is_strict_ancestor(a_root, b_root):
            failures.append(
                PolicyFailure(
                    "authority-boundary-categorisation-overlap",
                    (
                        f"{parent_label} root '{a_root}' (id={parent_entry['id']!r}) is an ancestor of "
                        f"{child_label} root '{b_root}' (id={child_entry['id']!r}); a child of a "
                        "normative root cannot be non-normative"
                    ),
                    AUTHORITY_BOUNDARY_RELATIVE_PATH,
                )
            )
        elif _is_strict_ancestor(b_root, a_root):
            failures.append(
                PolicyFailure(
                    "authority-boundary-categorisation-overlap",
                    (
                        f"{child_label} root '{b_root}' (id={child_entry['id']!r}) is an ancestor of "
                        f"{parent_label} root '{a_root}' (id={parent_entry['id']!r}); a child of a "
                        "non-normative root cannot be authority"
                    ),
                    AUTHORITY_BOUNDARY_RELATIVE_PATH,
                )
            )

    return failures


def _classify_top_level_dir_names(
    authority_roots: list[dict],
    non_normative_roots: list[dict],
    legacy_dirs: list[str],
) -> set[str]:
    """Return the set of top-level directory names that the YAML classifies.

    A YAML entry whose root is ``contracts/schemas/`` covers the top-level
    ``contracts`` directory — sub-roots count their parent as classified. This
    is what lets the gate accept the canonical layout where one top-level
    directory hosts several authority families.
    """
    classified: set[str] = set()
    for entry in authority_roots + non_normative_roots:
        root_path = entry["root"]
        first = Path(root_path).parts[0] if Path(root_path).parts else ""
        if first:
            classified.add(first)
    classified.update(legacy_dirs)
    return classified


def check_unclassified_top_level(
    repo_root: Path,
    authority_roots: list[dict],
    non_normative_roots: list[dict],
    legacy_dirs: list[str],
) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    classified = _classify_top_level_dir_names(authority_roots, non_normative_roots, legacy_dirs)
    for child in sorted(repo_root.iterdir()):
        if not child.is_dir():
            continue
        if child.is_symlink():
            # Symlinks at the root are operational infrastructure, not
            # authority artifacts; don't fail the gate on them.
            continue
        name = child.name
        if name.startswith(".") or name in _PRUNE_DIR_NAMES:
            # Hidden directories (.github, .codex, .gc, ...) and operational
            # build/cache artifacts (build/, dist/, node_modules/, venv/,
            # __pycache__/, ...) are git-ignored and never authority-bearing.
            # The schema-misplaced scan prunes this same set, so a
            # developer-local build artifact does not trip a gate that CI's
            # clean checkout would never see.
            continue
        if name in classified:
            continue
        failures.append(
            PolicyFailure(
                "authority-boundary-unclassified-top-level",
                (
                    f"top-level directory '{name}' is not classified in authority_roots, "
                    "non_normative_roots, or legacy_top_level_dirs"
                ),
                name,
            )
        )
    return failures


# Directory names that are operational/build artifacts (developer-local
# virtualenvs, caches, dependency caches, test caches, VCS metadata, etc.).
# Both the schema-misplaced scan and the unclassified-top-level scan prune
# these so the gate is deterministic over tracked repository contents rather
# than over whichever third-party packages or local build artifacts happen to
# be present in a developer's checkout.
_PRUNE_DIR_NAMES: frozenset[str] = frozenset(
    {
        ".git",
        ".venv",
        "venv",
        ".tox",
        "__pycache__",
        ".pytest_cache",
        ".mypy_cache",
        ".ruff_cache",
        "node_modules",
        "build",
        "dist",
        ".eggs",
        ".cache",
        ".coverage",
        "site-packages",
        "_build",
    }
)


def _misplaced_schema_failures(
    repo_root: Path,
    directory: Path,
    forbidden_root: str,
    suffixes: tuple[str, ...],
) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    for dirpath, dirnames, filenames in os.walk(directory):
        dirnames[:] = [name for name in dirnames if name not in _PRUNE_DIR_NAMES and not name.startswith(".")]
        for filename in filenames:
            rel_path = Path(dirpath, filename).relative_to(repo_root).as_posix()
            if not filename.endswith(suffixes) or rel_path.startswith(INTERNAL_TOOLING_SCHEMA_ROOT):
                continue
            failures.append(
                PolicyFailure(
                    "authority-boundary-schema-misplaced",
                    (
                        f"published schema file '{rel_path}' is under a forbidden authority root "
                        f"('{forbidden_root}'); published schemas must live under '{SCHEMA_NORMATIVE_ROOT}'"
                    ),
                    rel_path,
                )
            )
    return failures


def check_schemas_outside_normative_root(
    repo_root: Path,
    suffixes: list[str],
    forbidden_roots: list[str],
) -> list[PolicyFailure]:
    """Reject published schemas under configured non-normative roots."""

    failures: list[PolicyFailure] = []
    suffix_tuple = tuple(suffixes)
    for forbidden in forbidden_roots:
        if check_root_path_shape(forbidden) is not None:
            continue
        directory = repo_root / forbidden
        if not directory.is_dir():
            continue
        failures.extend(_misplaced_schema_failures(repo_root, directory, forbidden, suffix_tuple))
    return failures


def check_publication_manifest_present(repo_root: Path) -> list[PolicyFailure]:
    manifest = repo_root / SCHEMA_PUBLICATION_MANIFEST
    if not manifest.is_file():
        return [
            PolicyFailure(
                "authority-boundary-publication-manifest-missing",
                f"schema publication manifest '{SCHEMA_PUBLICATION_MANIFEST}' is missing",
                SCHEMA_PUBLICATION_MANIFEST,
            )
        ]
    return []
