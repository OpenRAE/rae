"""Shape checks of the ADR-019 authority-boundary manifest and its canonical bindings."""

from __future__ import annotations

from collections.abc import Callable
from dataclasses import dataclass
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
# ADR-009 is the immutable authority decision; ADR-019 is the canonical-seam decision that governs this file.
ADR_SOURCE_REF = "ADR-009"
ADR_SEAM_REF = "ADR-019"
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


def check_top_level_fields(raw: dict[str, object], source_path: str) -> list[PolicyFailure]:
    failures = [
        PolicyFailure("authority-boundary-field", f"required top-level field is missing: {field}", source_path)
        for field in _REQUIRED_TOP_LEVEL_FIELDS
        if field not in raw
    ]
    # Type-strict checks on the present fields. A missing field is reported
    # above; a present-but-wrong-type field is reported here.
    failures.extend(
        PolicyFailure("authority-boundary-field-type", message.format(type=type(raw[field]).__name__), source_path)
        for field, admitted, message in _TOP_LEVEL_FIELD_TYPES
        if field in raw and not admitted(raw[field])
    )
    return failures


def _is_string_list(value: object) -> bool:
    return string_list(value) is not None


# Each present top-level field, its type predicate and the refusal; ``{type}`` names the found type.
_TOP_LEVEL_FIELD_TYPES: tuple[tuple[str, Callable[[object], bool], str], ...] = (
    ("policy", lambda value: isinstance(value, str), "policy must be a string; got {type}"),
    ("requirement_refs", _is_string_list, "requirement_refs must be a list of strings"),
    ("adr_refs", _is_string_list, "adr_refs must be a list of strings"),
    ("authority_roots", lambda value: isinstance(value, list), "authority_roots must be a list; got {type}"),
    ("non_normative_roots", lambda value: isinstance(value, list), "non_normative_roots must be a list; got {type}"),
    ("legacy_top_level_dirs", _is_string_list, "legacy_top_level_dirs must be a list of strings"),
    ("schema_authority", lambda value: isinstance(value, dict), "schema_authority must be a mapping; got {type}"),
    (
        "normative_artifact_families",
        lambda value: isinstance(value, list),
        "normative_artifact_families must be a list; got {type}",
    ),
)


def check_refs(raw: dict[str, object], source_path: str) -> list[PolicyFailure]:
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
    problems = (
        (lambda: not root, "must be a non-empty string"),
        (lambda: root.startswith("/"), f"must be a repo-relative path; got {root!r}"),
        (lambda: ".." in Path(root).parts, f"must not traverse parent directories; got {root!r}"),
        (lambda: not root.endswith("/"), f"must end with '/'; got {root!r}"),
    )
    return next((reason for found, reason in problems if found()), None)


def check_authority_roots(raw: dict[str, object], source_path: str) -> tuple[list[dict[str, str]], list[PolicyFailure]]:
    """Validate the authority_roots list and return the validated entries."""
    raw_entries = raw.get("authority_roots")
    # A list of another type is already reported as a type-level failure.
    if not isinstance(raw_entries, list):
        return [], []
    validated, failures = _validated_roots(
        raw_entries, "authority_roots", REQUIRED_AUTHORITY_ROOT_FIELDS, ("authority", "family"), source_path
    )
    validated_by_id = {entry["id"]: entry for entry in validated}
    for canonical_id, (expected_root, expected_family) in CANONICAL_AUTHORITY_ROOT_BINDING.items():
        entry = validated_by_id.get(canonical_id)
        if entry is None:
            failures.append(_canonical_root_missing("authority_roots", canonical_id, source_path))
            continue
        failures.extend(
            PolicyFailure(
                "authority-boundary-canonical-root-binding",
                f"authority_roots entry '{canonical_id}' must declare {key}={expected!r}; got {entry[key]!r}",
                source_path,
            )
            for key, expected in (("root", expected_root), ("family", expected_family))
            if entry[key] != expected
        )
    return validated, failures


def _canonical_root_missing(list_name: str, canonical_id: str, source_path: str) -> PolicyFailure:
    return PolicyFailure(
        "authority-boundary-canonical-root-missing",
        f"{list_name} is missing canonical entry: {canonical_id}",
        source_path,
    )


def _validated_roots(
    raw_entries: list[object],
    list_name: str,
    required_fields: tuple[str, ...],
    kept_fields: tuple[str, ...],
    source_path: str,
) -> tuple[list[dict[str, str]], list[PolicyFailure]]:
    """Validate root entries in order; return the admitted entries with ``id``, ``root`` and ``kept_fields``."""
    validated: list[dict[str, str]] = []
    failures: list[PolicyFailure] = []
    seen_ids: set[str] = set()
    seen_roots: set[str] = set()
    for index, entry in enumerate(raw_entries):
        failure = _root_entry_failure(index, entry, list_name, required_fields, seen_ids, seen_roots, source_path)
        if isinstance(failure, list):
            failures.extend(failure)
            continue
        seen_ids.add(entry["id"])
        seen_roots.add(entry["root"])
        validated.append({"id": entry["id"], "root": entry["root"], **{key: entry[key] for key in kept_fields}})
    return validated, failures


def _root_entry_failure(
    index: int,
    entry: object,
    list_name: str,
    required_fields: tuple[str, ...],
    seen_ids: set[str],
    seen_roots: set[str],
    source_path: str,
) -> list[PolicyFailure] | None:
    """Return the failures that refuse one root entry, or None when the entry is admitted."""
    if not isinstance(entry, dict):
        return [
            PolicyFailure(
                "authority-boundary-entry-field",
                f"{list_name}[{index}] must be a mapping; got {type(entry).__name__}",
                source_path,
            )
        ]
    field_failures = required_string_field_failures(
        entry, f"{list_name}[{index}]", required_fields, "authority-boundary-entry-field", source_path
    )
    if field_failures:
        return field_failures
    root_id, root_path = entry["id"], entry["root"]
    path_problem = check_root_path_shape(root_path)
    refusal = None
    if path_problem is not None:
        refusal = ("authority-boundary-root-shape", f"{list_name}[{index}].root {path_problem}")
    elif root_id in seen_ids:
        refusal = ("authority-boundary-entry-duplicate", f"{list_name}[{index}].id '{root_id}' is duplicated")
    elif root_path in seen_roots:
        refusal = ("authority-boundary-entry-duplicate", f"{list_name}[{index}].root '{root_path}' is duplicated")
    return None if refusal is None else [PolicyFailure(*refusal, source_path)]


def required_string_field_failures(
    entry: dict[str, object], label: str, required_fields: tuple[str, ...], rule_id: str, source_path: str
) -> list[PolicyFailure]:
    """Report each required field of ``entry`` that is missing or not a non-empty string, in field order."""
    failures: list[PolicyFailure] = []
    for field in required_fields:
        if field not in entry:
            failures.append(PolicyFailure(rule_id, f"{label} is missing required field: {field}", source_path))
        elif not isinstance(entry[field], str) or not entry[field]:
            failures.append(PolicyFailure(rule_id, f"{label}.{field} must be a non-empty string", source_path))
    return failures


def check_non_normative_roots(
    raw: dict[str, object], source_path: str
) -> tuple[list[dict[str, str]], list[PolicyFailure]]:
    raw_entries = raw.get("non_normative_roots")
    if not isinstance(raw_entries, list):
        return [], []
    validated, failures = _validated_roots(
        raw_entries, "non_normative_roots", REQUIRED_NON_NORMATIVE_ROOT_FIELDS, ("note",), source_path
    )
    validated_by_id = {entry["id"]: entry for entry in validated}
    for canonical_id, expected_root in CANONICAL_NON_NORMATIVE_ROOT_BINDING.items():
        entry = validated_by_id.get(canonical_id)
        if entry is None:
            failures.append(_canonical_root_missing("non_normative_roots", canonical_id, source_path))
        elif entry["root"] != expected_root:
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


def check_schema_authority_block(raw: dict[str, object], source_path: str) -> list[PolicyFailure]:
    block = raw.get("schema_authority")
    # A block of another type is already reported as a type-level failure.
    if not isinstance(block, dict):
        return []
    failures = [
        PolicyFailure(
            "authority-boundary-entry-field", f"schema_authority is missing required field: {field}", source_path
        )
        for field in REQUIRED_SCHEMA_AUTHORITY_FIELDS
        if field not in block
    ]
    # normative_root and publication_manifest must each be a non-empty
    # string AND match the canonical value. A non-string value used to be
    # ignored by these two checks; surface it as a field-type failure so a
    # malformed value can't sneak through "the mismatch check was skipped".
    for field, expected in (
        ("normative_root", SCHEMA_NORMATIVE_ROOT),
        ("publication_manifest", SCHEMA_PUBLICATION_MANIFEST),
    ):
        failure = _canonical_string_failure(block, field, expected, source_path)
        if failure is not None:
            failures.append(failure)
    failures.extend(_forbidden_root_failures(block, source_path))
    failures.extend(_forbidden_suffix_failures(block, source_path))
    return failures


def _canonical_string_failure(
    block: dict[str, object], field: str, expected: str, source_path: str
) -> PolicyFailure | None:
    value = block.get(field)
    refusal = None
    if field in block and (not isinstance(value, str) or not value):
        refusal = (
            "authority-boundary-field-type",
            f"schema_authority.{field} must be a non-empty string; got {value!r}",
        )
    elif field in block and value != expected:
        refusal = (
            "authority-boundary-schema-authority-mismatch",
            f"schema_authority.{field} must equal {expected!r}; got {value!r}",
        )
    return None if refusal is None else PolicyFailure(*refusal, source_path)


def _forbidden_root_failures(block: dict[str, object], source_path: str) -> list[PolicyFailure]:
    forbidden = string_list(block.get("forbidden_authority_roots"))
    if forbidden is None:
        # Either missing (already reported) or wrong type: report the type case
        # separately so the operator sees the right corrective action.
        if "forbidden_authority_roots" not in block:
            return []
        return [
            PolicyFailure(
                "authority-boundary-field-type",
                "schema_authority.forbidden_authority_roots must be a list of strings",
                source_path,
            )
        ]
    failures = [
        PolicyFailure(
            "authority-boundary-root-shape",
            f"schema_authority.forbidden_authority_roots[{index}] {problem}",
            source_path,
        )
        for index, root_value in enumerate(forbidden)
        if (problem := check_root_path_shape(root_value)) is not None
    ]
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
    return failures


def _forbidden_suffix_failures(block: dict[str, object], source_path: str) -> list[PolicyFailure]:
    suffixes = string_list(block.get("forbidden_schema_filename_suffixes"))
    if suffixes is None:
        if "forbidden_schema_filename_suffixes" not in block:
            return []
        return [
            PolicyFailure(
                "authority-boundary-field-type",
                "schema_authority.forbidden_schema_filename_suffixes must be a list of strings",
                source_path,
            )
        ]
    failures: list[PolicyFailure] = []
    if not suffixes:
        failures.append(
            PolicyFailure(
                "authority-boundary-field-type",
                "schema_authority.forbidden_schema_filename_suffixes must be a non-empty list",
                source_path,
            )
        )
    # A suffix must be a non-empty string that begins with `.` so it can be
    # safely passed to `str.endswith`. An empty suffix would match every file
    # and turn the schema-misplaced check into a blanket reject; a suffix that
    # doesn't begin with `.` is almost certainly a malformed entry.
    failures.extend(
        PolicyFailure(
            "authority-boundary-field-type",
            (
                f"schema_authority.forbidden_schema_filename_suffixes[{index}] must be a "
                f"non-empty extension starting with '.'; got {suffix!r}"
            ),
            source_path,
        )
        for index, suffix in enumerate(suffixes)
        if not suffix or not suffix.startswith(".") or len(suffix) < 2
    )
    return failures


# Normative artifact-family classification (CA-4).
def _check_artifact_path_shape(artifact: str) -> str | None:
    """Return why ``artifact`` is a malformed repo-relative file path, or None.

    Mirrors ``check_root_path_shape`` but for files: a classified artifact is a
    concrete file, so it must NOT end with ``/`` (the root rule is inverted).
    """
    problems = (
        (lambda: not artifact, "must be a non-empty string"),
        (lambda: artifact.startswith("/"), f"must be a repo-relative path; got {artifact!r}"),
        (lambda: ".." in Path(artifact).parts, f"must not traverse parent directories; got {artifact!r}"),
        (lambda: artifact.endswith("/"), f"must be a file path, not a directory; got {artifact!r}"),
    )
    return next((reason for found, reason in problems if found()), None)


def check_normative_artifact_families(
    repo_root: Path,
    raw: dict[str, object],
    authority_roots: list[dict[str, str]],
    non_normative_roots: list[dict[str, str]],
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
    raw_entries = raw.get("normative_artifact_families")
    # A missing field or a block of another type is already reported.
    if not isinstance(raw_entries, list):
        return []
    context = _FamilyContext(
        repo_root=repo_root,
        authority_prefixes=[entry["root"] for entry in authority_roots],
        non_normative_prefixes=[entry["root"] for entry in non_normative_roots],
        source_path=source_path,
    )
    validated: list[dict[str, str]] = []
    failures: list[PolicyFailure] = []
    seen_ids: set[str] = set()
    for index, entry in enumerate(raw_entries):
        admitted, entry_failures = _artifact_family_entry(index, entry, seen_ids, context)
        failures.extend(entry_failures)
        if admitted is not None:
            validated.append(admitted)
    failures.extend(_canonical_family_failures(validated, source_path))
    return failures


@dataclass(frozen=True)
class _FamilyContext:
    repo_root: Path
    authority_prefixes: list[str]
    non_normative_prefixes: list[str]
    source_path: str


def _artifact_family_entry(
    index: int, entry: object, seen_ids: set[str], context: _FamilyContext
) -> tuple[dict[str, str] | None, list[PolicyFailure]]:
    """Return the admitted classification of one entry, or None, with the failures found."""
    rule = "authority-boundary-artifact-family-entry-field"
    label = f"normative_artifact_families[{index}]"
    if not isinstance(entry, dict):
        return None, [
            PolicyFailure(rule, f"{label} must be a mapping; got {type(entry).__name__}", context.source_path)
        ]
    failures = required_string_field_failures(entry, label, REQUIRED_ARTIFACT_FAMILY_FIELDS, rule, context.source_path)
    # requirement_refs is optional, but when present it carries the same
    # list-of-strings strictness as the top-level refs.
    if "requirement_refs" in entry and string_list(entry["requirement_refs"]) is None:
        failures.append(PolicyFailure(rule, f"{label}.requirement_refs must be a list of strings", context.source_path))
    if failures:
        return None, failures
    return _classified_artifact(label, entry, seen_ids, context)


def _classified_artifact(
    label: str, entry: dict[str, str], seen_ids: set[str], context: _FamilyContext
) -> tuple[dict[str, str] | None, list[PolicyFailure]]:
    failures: list[PolicyFailure] = []
    entry_id = entry["id"]
    if entry_id in seen_ids:
        failures.append(
            PolicyFailure(
                "authority-boundary-artifact-family-duplicate",
                f"{label}.id '{entry_id}' is duplicated",
                context.source_path,
            )
        )
    seen_ids.add(entry_id)
    refusal = _artifact_location_refusal(label, entry["artifact"], context)
    if refusal is not None:
        return None, [*failures, refusal]
    return {"id": entry_id, "artifact": entry["artifact"], "family": entry["family"]}, failures


def _artifact_location_refusal(label: str, artifact: str, context: _FamilyContext) -> PolicyFailure | None:
    shape_problem = _check_artifact_path_shape(artifact)
    refusal = None
    if shape_problem is not None:
        refusal = ("authority-boundary-artifact-family-path-shape", f"{label}.artifact {shape_problem}")
    # A governed surface must live under a NORMATIVE authority root — it
    # cannot be classified into a tree that only consumes authority.
    elif not any(artifact.startswith(prefix) for prefix in context.authority_prefixes):
        under_non_normative = any(artifact.startswith(prefix) for prefix in context.non_normative_prefixes)
        detail = (
            "is under a non-normative root"
            if under_non_normative
            else "is not under any declared normative authority root"
        )
        refusal = ("authority-boundary-artifact-family-non-normative", f"{label}.artifact '{artifact}' {detail}")
    elif not (context.repo_root / artifact).is_file():
        refusal = (
            "authority-boundary-artifact-family-missing",
            f"{label}.artifact '{artifact}' does not exist on disk",
        )
    return None if refusal is None else PolicyFailure(*refusal, context.source_path)


def _canonical_family_failures(validated: list[dict[str, str]], source_path: str) -> list[PolicyFailure]:
    # Pin the canonical artifact-family bindings, mirroring the canonical-root
    # binding floor: each must be present with its expected family.
    by_artifact = {entry["artifact"]: entry for entry in validated}
    failures: list[PolicyFailure] = []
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
        elif entry["family"] != canon_family:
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
