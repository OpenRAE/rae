"""Shape checks of the ADR-019 authority-boundary manifest and its canonical bindings."""

from __future__ import annotations

from pathlib import Path

from tools.policy.common import PolicyFailure
from tools.policy.record_shape import string_list

# --------------------------------------------------------------------------- #
# Canonical paths and baseline invariants. Test code imports these directly   #
# so a rename here surfaces in the test suite, not silently in production.    #
# The validator otherwise derives its expectations from the YAML itself —     #
# adding a future normative family is a single YAML edit + a brief mention   #
# in ADR-009 (which the drift guard will require).                            #
# --------------------------------------------------------------------------- #

AUTHORITY_BOUNDARY_RELATIVE_PATH = "specs/authority/authority-boundary.yaml"
ADR_AUTHORITY_RELATIVE_PATH = "docs/decisions/adrs/adr-009-normative-artifact-authority-and-repository-structure.md"
ADR_SEAM_RELATIVE_PATH = "docs/decisions/adrs/adr-019-normative-authority-boundary-manifest.md"
CONTRACTS_README_RELATIVE_PATH = "contracts/README.md"
SPECS_README_RELATIVE_PATH = "specs/README.md"

REQUIREMENT_REF = "ASR-517"
ADR_SOURCE_REF = "ADR-009"  # the authority decision (immutable)
ADR_SEAM_REF = "ADR-019"  # the canonical-seam decision that governs THIS file
ADR_REFS: tuple[str, ...] = (ADR_SOURCE_REF, ADR_SEAM_REF)
POLICY_VALUE = "normative-artifact-authority"

# The canonical normative-artifact families ADR-009 and ADR-019 name, pinned to
# their expected root path AND family token. The YAML may not swap a
# canonical id onto a different root or relabel its family without failing
# the gate — otherwise `normative_schemas` and `normative_fixtures` could be
# silently transposed while the id set still looks complete.
CANONICAL_AUTHORITY_ROOT_BINDING: dict[str, tuple[str, str]] = {
    "normative_prose": ("specs/", "prose"),
    "normative_schemas": ("contracts/schemas/", "schemas"),
    "normative_fixtures": ("contracts/fixtures/", "fixtures"),
    "normative_profiles": ("contracts/profiles/", "profiles"),
    "normative_realization_envelopes": (
        "contracts/realization-envelopes/",
        "realization-envelopes",
    ),
    "normative_concept_authority": (
        "contracts/concept-authority/",
        "concept-authority",
    ),
    "normative_provenance": (
        "contracts/provenance/",
        "provenance",
    ),
}
CANONICAL_AUTHORITY_ROOT_IDS: tuple[str, ...] = tuple(CANONICAL_AUTHORITY_ROOT_BINDING)

# The non-normative root ids that the YAML MUST cover, each pinned to its
# expected root path. ADR-019 names every entry below as part of the
# canonical authority boundary; the YAML may not relabel any of these onto a
# different root without failing the gate (e.g. swapping `explanatory_docs`
# with `tooling`, or pointing `worked_examples` at `research/`).
CANONICAL_NON_NORMATIVE_ROOT_BINDING: dict[str, str] = {
    "reference_implementations": "implementations/",
    "explanatory_docs": "docs/",
    "worked_examples": "examples/",
    "research_notes": "research/",
    "process_notes": "notes/",
    "tooling": "tools/",
}
CANONICAL_NON_NORMATIVE_ROOT_IDS: tuple[str, ...] = tuple(CANONICAL_NON_NORMATIVE_ROOT_BINDING)

# ADR-009 names schemas/, conformance/, src/ as transitional. The gate fails
# if any reappears at the repo root, AND the YAML's `legacy_top_level_dirs`
# list must be a superset of this floor — otherwise a contributor could
# silently drop `schemas` from the list to allow it back as a non-normative
# bucket.
CANONICAL_LEGACY_TOP_LEVEL_DIRS: tuple[str, ...] = ("schemas", "conformance", "src")

# Canonical artifact-family bindings (CA-4): non-prose artifacts that live
# inside a normative authority root but bear a distinct authority family —
# a "surface" in the concept-authority sense (specs/concept-authority/
# concept-authority.md). The `specs/` root's default family is `prose`; an
# explicit `normative_artifact_families` entry classifies one exact file more
# specifically, so the artifact's authority class is decidable from the
# manifest alone. Pinned here the same way CANONICAL_AUTHORITY_ROOT_BINDING
# pins roots, so the classification cannot be silently dropped or relabelled.
CANONICAL_ARTIFACT_FAMILY_BINDING: dict[str, str] = {
    "specs/agent-guidance/agent-guidance.yaml": "governance-guidance",
    "specs/evolution/deprecation-records.yaml": "deprecation-records",
}

# Required top-level fields and per-entry fields. Used by both the YAML shape
# check and the test fixture parametrisation.
_REQUIRED_TOP_LEVEL_FIELDS: tuple[str, ...] = (
    "policy",
    "requirement_refs",
    "adr_refs",
    "authority_roots",
    "non_normative_roots",
    "legacy_top_level_dirs",
    "schema_authority",
    "normative_artifact_families",
)
REQUIRED_AUTHORITY_ROOT_FIELDS: tuple[str, ...] = ("id", "root", "authority", "family")
REQUIRED_NON_NORMATIVE_ROOT_FIELDS: tuple[str, ...] = ("id", "root", "note")
REQUIRED_ARTIFACT_FAMILY_FIELDS: tuple[str, ...] = (
    "id",
    "artifact",
    "authority",
    "family",
)
REQUIRED_SCHEMA_AUTHORITY_FIELDS: tuple[str, ...] = (
    "normative_root",
    "publication_manifest",
    "forbidden_authority_roots",
    "forbidden_schema_filename_suffixes",
)

# Schema-authority invariants the gate pins to known-good repo state.
SCHEMA_NORMATIVE_ROOT = "contracts/schemas/"
SCHEMA_PUBLICATION_MANIFEST = "contracts/schema-publication-manifest.json"
_SCHEMA_FORBIDDEN_ROOTS_FLOOR: frozenset[str] = frozenset({"implementations/"})
# Closed schemas used only to validate repository-internal tooling policy are
# implementation data, not published ecosystem contracts. This exact root is
# the sole exception to the filename heuristic below; the publication manifest
# remains authoritative for public schemas.
INTERNAL_TOOLING_SCHEMA_ROOT = "implementations/tooling/schemas/"


def check_top_level_fields(raw: dict, source_path: str) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    for field in _REQUIRED_TOP_LEVEL_FIELDS:
        if field not in raw:
            failures.append(
                PolicyFailure(
                    "authority-boundary-field",
                    f"required top-level field is missing: {field}",
                    source_path,
                )
            )
    # Type-strict checks on the present fields. A missing field is reported
    # above; a present-but-wrong-type field is reported here.
    if "policy" in raw and not isinstance(raw["policy"], str):
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                f"policy must be a string; got {type(raw['policy']).__name__}",
                source_path,
            )
        )
    if "requirement_refs" in raw and string_list(raw["requirement_refs"]) is None:
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                "requirement_refs must be a list of strings",
                source_path,
            )
        )
    if "adr_refs" in raw and string_list(raw["adr_refs"]) is None:
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                "adr_refs must be a list of strings",
                source_path,
            )
        )
    if "authority_roots" in raw and not isinstance(raw["authority_roots"], list):
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                f"authority_roots must be a list; got {type(raw['authority_roots']).__name__}",
                source_path,
            )
        )
    if "non_normative_roots" in raw and not isinstance(raw["non_normative_roots"], list):
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                f"non_normative_roots must be a list; got {type(raw['non_normative_roots']).__name__}",
                source_path,
            )
        )
    if "legacy_top_level_dirs" in raw and string_list(raw["legacy_top_level_dirs"]) is None:
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                "legacy_top_level_dirs must be a list of strings",
                source_path,
            )
        )
    if "schema_authority" in raw and not isinstance(raw["schema_authority"], dict):
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                f"schema_authority must be a mapping; got {type(raw['schema_authority']).__name__}",
                source_path,
            )
        )
    if "normative_artifact_families" in raw and not isinstance(raw["normative_artifact_families"], list):
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                f"normative_artifact_families must be a list; got {type(raw['normative_artifact_families']).__name__}",
                source_path,
            )
        )
    return failures


def check_refs(raw: dict, source_path: str) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []

    requirement_refs = string_list(raw.get("requirement_refs"))
    if requirement_refs is not None and REQUIREMENT_REF not in requirement_refs:
        failures.append(
            PolicyFailure(
                "authority-boundary-requirement-ref",
                f"requirement_refs must include {REQUIREMENT_REF}; got {requirement_refs!r}",
                source_path,
            )
        )

    adr_refs = string_list(raw.get("adr_refs"))
    if adr_refs is not None:
        for ref in ADR_REFS:
            if ref not in adr_refs:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-adr-ref",
                        f"adr_refs must include {ref}; got {adr_refs!r}",
                        source_path,
                    )
                )

    if "policy" in raw and isinstance(raw["policy"], str) and raw["policy"] != POLICY_VALUE:
        failures.append(
            PolicyFailure(
                "authority-boundary-value",
                f"policy must equal {POLICY_VALUE!r}; got {raw['policy']!r}",
                source_path,
            )
        )
    return failures


def check_root_path_shape(root: str) -> str | None:
    """Return the reason ``root`` is malformed, or None if it is well-formed."""
    if not root:
        return "must be a non-empty string"
    if root.startswith("/"):
        return f"must be a repo-relative path; got {root!r}"
    if ".." in Path(root).parts:
        return f"must not traverse parent directories; got {root!r}"
    if not root.endswith("/"):
        return f"must end with '/'; got {root!r}"
    return None


def check_authority_roots(raw: dict, source_path: str) -> tuple[list[dict], list[PolicyFailure]]:
    """Validate the authority_roots list and return the validated entries."""
    failures: list[PolicyFailure] = []
    raw_entries = raw.get("authority_roots")
    if not isinstance(raw_entries, list):
        return [], failures  # type-level failure already reported

    validated: list[dict] = []
    seen_ids: set[str] = set()
    seen_roots: set[str] = set()
    for index, entry in enumerate(raw_entries):
        if not isinstance(entry, dict):
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-field",
                    f"authority_roots[{index}] must be a mapping; got {type(entry).__name__}",
                    source_path,
                )
            )
            continue

        entry_ok = True
        for field in REQUIRED_AUTHORITY_ROOT_FIELDS:
            if field not in entry:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-entry-field",
                        f"authority_roots[{index}] is missing required field: {field}",
                        source_path,
                    )
                )
                entry_ok = False
            elif not isinstance(entry[field], str) or not entry[field]:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-entry-field",
                        f"authority_roots[{index}].{field} must be a non-empty string",
                        source_path,
                    )
                )
                entry_ok = False
        if not entry_ok:
            continue

        root_id = entry["id"]
        root_path = entry["root"]

        path_problem = check_root_path_shape(root_path)
        if path_problem is not None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-root-shape",
                    f"authority_roots[{index}].root {path_problem}",
                    source_path,
                )
            )
            continue

        if root_id in seen_ids:
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-duplicate",
                    f"authority_roots[{index}].id '{root_id}' is duplicated",
                    source_path,
                )
            )
            continue
        if root_path in seen_roots:
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-duplicate",
                    f"authority_roots[{index}].root '{root_path}' is duplicated",
                    source_path,
                )
            )
            continue

        seen_ids.add(root_id)
        seen_roots.add(root_path)
        validated.append(
            {
                "id": root_id,
                "root": root_path,
                "authority": entry["authority"],
                "family": entry["family"],
            }
        )

    validated_by_id = {entry["id"]: entry for entry in validated}
    for canonical_id, (
        expected_root,
        expected_family,
    ) in CANONICAL_AUTHORITY_ROOT_BINDING.items():
        if canonical_id not in seen_ids:
            failures.append(
                PolicyFailure(
                    "authority-boundary-canonical-root-missing",
                    f"authority_roots is missing canonical entry: {canonical_id}",
                    source_path,
                )
            )
            continue
        entry = validated_by_id[canonical_id]
        if entry["root"] != expected_root:
            failures.append(
                PolicyFailure(
                    "authority-boundary-canonical-root-binding",
                    (
                        f"authority_roots entry '{canonical_id}' must declare root={expected_root!r}; "
                        f"got {entry['root']!r}"
                    ),
                    source_path,
                )
            )
        if entry["family"] != expected_family:
            failures.append(
                PolicyFailure(
                    "authority-boundary-canonical-root-binding",
                    (
                        f"authority_roots entry '{canonical_id}' must declare family={expected_family!r}; "
                        f"got {entry['family']!r}"
                    ),
                    source_path,
                )
            )

    return validated, failures


def check_non_normative_roots(raw: dict, source_path: str) -> tuple[list[dict], list[PolicyFailure]]:
    failures: list[PolicyFailure] = []
    raw_entries = raw.get("non_normative_roots")
    if not isinstance(raw_entries, list):
        return [], failures

    validated: list[dict] = []
    seen_ids: set[str] = set()
    seen_roots: set[str] = set()
    for index, entry in enumerate(raw_entries):
        if not isinstance(entry, dict):
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-field",
                    f"non_normative_roots[{index}] must be a mapping; got {type(entry).__name__}",
                    source_path,
                )
            )
            continue

        entry_ok = True
        for field in REQUIRED_NON_NORMATIVE_ROOT_FIELDS:
            if field not in entry:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-entry-field",
                        f"non_normative_roots[{index}] is missing required field: {field}",
                        source_path,
                    )
                )
                entry_ok = False
            elif not isinstance(entry[field], str) or not entry[field]:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-entry-field",
                        f"non_normative_roots[{index}].{field} must be a non-empty string",
                        source_path,
                    )
                )
                entry_ok = False
        if not entry_ok:
            continue

        root_id = entry["id"]
        root_path = entry["root"]
        path_problem = check_root_path_shape(root_path)
        if path_problem is not None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-root-shape",
                    f"non_normative_roots[{index}].root {path_problem}",
                    source_path,
                )
            )
            continue

        if root_id in seen_ids:
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-duplicate",
                    f"non_normative_roots[{index}].id '{root_id}' is duplicated",
                    source_path,
                )
            )
            continue
        if root_path in seen_roots:
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-duplicate",
                    f"non_normative_roots[{index}].root '{root_path}' is duplicated",
                    source_path,
                )
            )
            continue

        seen_ids.add(root_id)
        seen_roots.add(root_path)
        validated.append({"id": root_id, "root": root_path, "note": entry["note"]})

    validated_by_id = {entry["id"]: entry for entry in validated}
    for canonical_id, expected_root in CANONICAL_NON_NORMATIVE_ROOT_BINDING.items():
        if canonical_id not in seen_ids:
            failures.append(
                PolicyFailure(
                    "authority-boundary-canonical-root-missing",
                    f"non_normative_roots is missing canonical entry: {canonical_id}",
                    source_path,
                )
            )
            continue
        entry = validated_by_id[canonical_id]
        if entry["root"] != expected_root:
            failures.append(
                PolicyFailure(
                    "authority-boundary-canonical-root-binding",
                    (
                        f"non_normative_roots entry '{canonical_id}' must declare root={expected_root!r}; "
                        f"got {entry['root']!r}"
                    ),
                    source_path,
                )
            )

    return validated, failures


def check_schema_authority_block(raw: dict, source_path: str) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    block = raw.get("schema_authority")
    if not isinstance(block, dict):
        return failures  # type-level failure already reported

    for field in REQUIRED_SCHEMA_AUTHORITY_FIELDS:
        if field not in block:
            failures.append(
                PolicyFailure(
                    "authority-boundary-entry-field",
                    f"schema_authority is missing required field: {field}",
                    source_path,
                )
            )

    # normative_root and publication_manifest must each be a non-empty
    # string AND match the canonical value. A non-string value used to be
    # ignored by these two checks; surface it as a field-type failure so a
    # malformed value can't sneak through "the mismatch check was skipped".
    if "normative_root" in block:
        normative_root = block["normative_root"]
        if not isinstance(normative_root, str) or not normative_root:
            failures.append(
                PolicyFailure(
                    "authority-boundary-field-type",
                    f"schema_authority.normative_root must be a non-empty string; got {normative_root!r}",
                    source_path,
                )
            )
        elif normative_root != SCHEMA_NORMATIVE_ROOT:
            failures.append(
                PolicyFailure(
                    "authority-boundary-schema-authority-mismatch",
                    f"schema_authority.normative_root must equal {SCHEMA_NORMATIVE_ROOT!r}; got {normative_root!r}",
                    source_path,
                )
            )

    if "publication_manifest" in block:
        manifest = block["publication_manifest"]
        if not isinstance(manifest, str) or not manifest:
            failures.append(
                PolicyFailure(
                    "authority-boundary-field-type",
                    f"schema_authority.publication_manifest must be a non-empty string; got {manifest!r}",
                    source_path,
                )
            )
        elif manifest != SCHEMA_PUBLICATION_MANIFEST:
            failures.append(
                PolicyFailure(
                    "authority-boundary-schema-authority-mismatch",
                    (
                        f"schema_authority.publication_manifest must equal "
                        f"{SCHEMA_PUBLICATION_MANIFEST!r}; got {manifest!r}"
                    ),
                    source_path,
                )
            )

    forbidden = string_list(block.get("forbidden_authority_roots"))
    if forbidden is None:
        # Either missing (already reported above) or wrong type — surface
        # a separate failure for the type case so the operator sees the
        # right corrective action.
        if "forbidden_authority_roots" in block:
            failures.append(
                PolicyFailure(
                    "authority-boundary-field-type",
                    "schema_authority.forbidden_authority_roots must be a list of strings",
                    source_path,
                )
            )
    else:
        for index, root_value in enumerate(forbidden):
            problem = check_root_path_shape(root_value)
            if problem is not None:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-root-shape",
                        f"schema_authority.forbidden_authority_roots[{index}] {problem}",
                        source_path,
                    )
                )
        missing_floor = _SCHEMA_FORBIDDEN_ROOTS_FLOOR - set(forbidden)
        if missing_floor:
            failures.append(
                PolicyFailure(
                    "authority-boundary-schema-authority-forbidden-roots",
                    (
                        "schema_authority.forbidden_authority_roots must include the baseline floor "
                        f"{sorted(_SCHEMA_FORBIDDEN_ROOTS_FLOOR)}; missing {sorted(missing_floor)}"
                    ),
                    source_path,
                )
            )

    suffixes = string_list(block.get("forbidden_schema_filename_suffixes"))
    if suffixes is None and "forbidden_schema_filename_suffixes" in block:
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                "schema_authority.forbidden_schema_filename_suffixes must be a list of strings",
                source_path,
            )
        )
    elif suffixes is not None:
        if not suffixes:
            failures.append(
                PolicyFailure(
                    "authority-boundary-field-type",
                    "schema_authority.forbidden_schema_filename_suffixes must be a non-empty list",
                    source_path,
                )
            )
        for index, suffix in enumerate(suffixes):
            # A suffix must be a non-empty string that begins with `.` so it
            # can be safely passed to `str.endswith`. An empty suffix would
            # match every file and turn the schema-misplaced check into a
            # blanket reject; a suffix that doesn't begin with `.` is
            # almost certainly a malformed entry.
            if not suffix or not suffix.startswith(".") or len(suffix) < 2:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-field-type",
                        (
                            f"schema_authority.forbidden_schema_filename_suffixes[{index}] must be a "
                            f"non-empty extension starting with '.'; got {suffix!r}"
                        ),
                        source_path,
                    )
                )

    return failures


# Normative artifact-family classification (CA-4).
def _check_artifact_path_shape(artifact: str) -> str | None:
    """Return why ``artifact`` is a malformed repo-relative file path, or None.

    Mirrors ``_check_root_path_shape`` but for files: a classified artifact is a
    concrete file, so it must NOT end with ``/`` (the root rule is inverted).
    """
    if not artifact:
        return "must be a non-empty string"
    if artifact.startswith("/"):
        return f"must be a repo-relative path; got {artifact!r}"
    if ".." in Path(artifact).parts:
        return f"must not traverse parent directories; got {artifact!r}"
    if artifact.endswith("/"):
        return f"must be a file path, not a directory; got {artifact!r}"
    return None


def check_normative_artifact_families(
    repo_root: Path,
    raw: dict,
    authority_roots: list[dict],
    non_normative_roots: list[dict],
    source_path: str,
) -> list[PolicyFailure]:
    """Validate the ``normative_artifact_families`` block (CA-4).

    Each entry classifies one non-prose artifact that lives inside a normative
    authority root but bears a distinct authority family (a governed
    "surface", per specs/concept-authority/concept-authority.md). The block is
    the most-specific classification seam: because an artifact path is strictly
    more specific than any root prefix, an explicit entry classifies that exact
    file and the containing root supplies the default for everything else, so
    there is no parent/child ambiguity. The canonical bindings are pinned so
    the classification cannot be silently dropped or relabelled.
    """
    failures: list[PolicyFailure] = []
    raw_entries = raw.get("normative_artifact_families")
    if not isinstance(raw_entries, list):
        return failures  # missing-field / type-level failure already reported

    authority_prefixes = [entry["root"] for entry in authority_roots]
    non_normative_prefixes = [entry["root"] for entry in non_normative_roots]

    validated: list[dict] = []
    seen_ids: set[str] = set()
    for index, entry in enumerate(raw_entries):
        if not isinstance(entry, dict):
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-entry-field",
                    f"normative_artifact_families[{index}] must be a mapping; got {type(entry).__name__}",
                    source_path,
                )
            )
            continue

        entry_ok = True
        for field in REQUIRED_ARTIFACT_FAMILY_FIELDS:
            if field not in entry:
                failures.append(
                    PolicyFailure(
                        "authority-boundary-artifact-family-entry-field",
                        f"normative_artifact_families[{index}] is missing required field: {field}",
                        source_path,
                    )
                )
                entry_ok = False
            elif not (isinstance(entry[field], str) and entry[field]):
                failures.append(
                    PolicyFailure(
                        "authority-boundary-artifact-family-entry-field",
                        f"normative_artifact_families[{index}].{field} must be a non-empty string",
                        source_path,
                    )
                )
                entry_ok = False

        # requirement_refs is optional, but when present it carries the same
        # list-of-strings strictness as the top-level refs.
        if "requirement_refs" in entry and string_list(entry["requirement_refs"]) is None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-entry-field",
                    f"normative_artifact_families[{index}].requirement_refs must be a list of strings",
                    source_path,
                )
            )
            entry_ok = False

        if not entry_ok:
            continue

        entry_id = entry["id"]
        if entry_id in seen_ids:
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-duplicate",
                    f"normative_artifact_families[{index}].id '{entry_id}' is duplicated",
                    source_path,
                )
            )
        seen_ids.add(entry_id)

        artifact = entry["artifact"]
        shape_problem = _check_artifact_path_shape(artifact)
        if shape_problem is not None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-path-shape",
                    f"normative_artifact_families[{index}].artifact {shape_problem}",
                    source_path,
                )
            )
            continue

        # A governed surface must live under a NORMATIVE authority root — it
        # cannot be classified into a tree that only consumes authority.
        if not any(artifact.startswith(prefix) for prefix in authority_prefixes):
            under_non_normative = any(artifact.startswith(prefix) for prefix in non_normative_prefixes)
            detail = (
                "is under a non-normative root"
                if under_non_normative
                else "is not under any declared normative authority root"
            )
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-non-normative",
                    f"normative_artifact_families[{index}].artifact '{artifact}' {detail}",
                    source_path,
                )
            )
            continue

        if not (repo_root / artifact).is_file():
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-missing",
                    f"normative_artifact_families[{index}].artifact '{artifact}' does not exist on disk",
                    source_path,
                )
            )
            continue

        validated.append({"id": entry_id, "artifact": artifact, "family": entry["family"]})

    # Pin the canonical artifact-family bindings, mirroring the canonical-root
    # binding floor: each must be present with its expected family.
    by_artifact = {entry["artifact"]: entry for entry in validated}
    for canon_artifact, canon_family in CANONICAL_ARTIFACT_FAMILY_BINDING.items():
        entry = by_artifact.get(canon_artifact)
        if entry is None:
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-canonical-missing",
                    (
                        f"normative_artifact_families is missing the canonical classification for "
                        f"{canon_artifact} (expected family {canon_family!r})"
                    ),
                    source_path,
                )
            )
            continue
        if entry["family"] != canon_family:
            failures.append(
                PolicyFailure(
                    "authority-boundary-artifact-family-canonical-binding",
                    (
                        f"normative_artifact_families entry for {canon_artifact} must declare "
                        f"family={canon_family!r}; got {entry['family']!r}"
                    ),
                    source_path,
                )
            )

    return failures
