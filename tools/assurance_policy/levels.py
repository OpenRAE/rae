"""The ASR-505 assurance levels, their canonical bindings and the shape checks of the policy document."""

from __future__ import annotations

import re
from datetime import date as date_cls
from datetime import datetime as datetime_cls
from pathlib import Path

import yaml

from tools.policy.common import YAML_CONTENT_FAILURES, PolicyFailure

# --------------------------------------------------------------------------- #
# Canonical paths and baseline policy invariants. Test code imports these     #
# directly so a rename here surfaces in the test suite, not silently in       #
# production. The validator otherwise derives its expectations from the YAML  #
# itself, so adding FM4 only requires editing the YAML plus mentioning FM4 in #
# each downstream doc; this baseline only encodes the floor the policy may    #
# not drop below.                                                             #
# --------------------------------------------------------------------------- #

ASSURANCE_POLICY_RELATIVE_PATH = "specs/formal/assurance-policy.yaml"
ADR_POLICY_RELATIVE_PATH = "docs/decisions/adrs/adr-007-lightweight-formal-methods-policy.md"
CODING_STANDARDS_RELATIVE_PATH = "docs/explain/reference/coding-standards.md"
FORMAL_OVERVIEW_RELATIVE_PATH = "docs/specs/formal.md"
ADR_TEMPLATE_RELATIVE_PATH = "docs/decisions/adrs/TEMPLATE.md"
ADR_DIRECTORY_RELATIVE_PATH = "docs/decisions/adrs"
FM_CLASSIFICATION_LEDGER_RELATIVE_PATH = "docs/explain/reference/fm-classification-ledger.yaml"
# Per-classified-formal-subsystem fulfillment map (issue #485). Distinct from the
# per-change ADR ledger above: this records, for each classified subsystem under
# `specs/formal/<domain>/`, whether the required artifact kinds for its FM level
# are delivered (a concrete non-empty repo path) or explicitly waived (ISO date +
# tracking reference).
ASSURANCE_FULFILLMENT_RELATIVE_PATH = "specs/formal/assurance-fulfillment.yaml"
FORMAL_DOMAINS_RELATIVE_PATH = "specs/formal"

# The baseline canonical level ids. The YAML MAY add more levels (e.g. FM4),
# but these four are the floor and must always be present.
CANONICAL_LEVEL_IDS: tuple[str, ...] = ("FM0", "FM1", "FM2", "FM3")

# ADR-060 existed before this gate. ADR-061 and later ADRs must carry the
# explicit per-change FM classification record.
ADR_CLASSIFICATION_REQUIRED_FROM = 61
FM_LEDGER_RUNTIME_ADR_RANGE = range(23, 59)

# The four words in the ASR-505 statement -- the validator pins each to a
# specific level so reordering does not silently keep passing.
REQUIRED_CHANGE_CATEGORIES: tuple[str, ...] = ("structural", "semantic", "graph", "stateful")

# Which level owns which canonical change category. This is the category-to-
# level binding the requirement statement implies.
_LEVEL_PRIMARY_CATEGORY: dict[str, str] = {
    "FM0": "structural",
    "FM1": "semantic",
    "FM2": "graph",
    "FM3": "stateful",
}

REQUIREMENT_REF = "ASR-505"
# ADR-007 is the policy decision; ADR-018 is the canonical-seam decision that
# governs THIS file. Both must be named in the YAML so a future edit cannot
# silently sever the governance link without failing the gate.
ADR_REFS: tuple[str, ...] = ("ADR-007", "ADR-018")
# Kept for backwards compatibility / external imports — equals the first ADR ref.
ADR_REF = ADR_REFS[0]
POLICY_VALUE = "classification-based-assurance"

# Floor required-artifact obligations per level, sourced from ADR-007. The
# YAML may add MORE required artifacts to any level; it may not drop these.
# This is independent of the proportionality (superset) check.
_LEVEL_REQUIRED_FLOOR: dict[str, frozenset[str]] = {
    "FM0": frozenset({"unit_tests"}),
    "FM1": frozenset({"invariant_list", "unit_tests"}),
    "FM2": frozenset(
        {"invariant_list", "unit_tests", "typed_ir_or_contract_coverage", "property_based_or_differential_tests"}
    ),
    "FM3": frozenset(
        {
            "invariant_list",
            "unit_tests",
            "typed_ir_or_contract_coverage",
            "property_based_or_differential_tests",
            "abstract_state_machine_model",
        }
    ),
}

_REQUIRED_TOP_LEVEL_FIELDS: tuple[str, ...] = ("policy", "requirement_refs", "adr_refs", "levels")
_REQUIRED_LEVEL_FIELDS: tuple[str, ...] = (
    "id",
    "name",
    "scope",
    "change_categories",
    "required_artifacts",
)
_LEVEL_SEQUENCE_FIELDS: tuple[str, ...] = (
    "change_categories",
    "required_artifacts",
    "recommended_artifacts",
    "prohibited_artifacts",
)
_FM0_PROHIBITED_ARTIFACTS: frozenset[str] = frozenset({"TLA+", "Alloy"})
ADR_FILE_RE = re.compile(r"^adr-(\d{3})-.+\.md$")
ADR_CLASSIFICATION_RE = re.compile(r"^Classification:\s*(FM\d+)\s*$", re.MULTILINE)
# The value is the first through the last non-space character of one line; the form keeps matching linear.
ADR_REQUIRED_ARTIFACTS_RE = re.compile(r"^Required artifacts:\s*(\S(?:[^\n]*\S)?)", re.MULTILINE)
ADR_WAIVERS_RE = re.compile(r"^Waivers:\s*(\S(?:[^\n]*\S)?)", re.MULTILINE)
LEDGER_VALUE = "per-change-fm-classification"
FULFILLMENT_VALUE = "classification-based-assurance-fulfillment"
_ISO_DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")


def is_iso_date_waiver(value: object) -> bool:
    """Return True only when ``value`` is a date-only ``YYYY-MM-DD`` value.

    Two shapes are accepted, mirroring how ``yaml.safe_load`` parses a waiver's
    ``date`` field:

    * A native YAML *date* scalar (``date: 2026-06-13``), which parses to a
      ``datetime.date``. A native YAML *timestamp* scalar
      (``date: 2026-06-13 10:30:00``) parses to a ``datetime.datetime`` -- which
      is a *subclass* of ``date`` -- and must be rejected, because the contract
      requires a date-only ``YYYY-MM-DD`` value, not a wall-clock timestamp.
    * A quoted string, which must parse as a real ``YYYY-MM-DD`` calendar date.
      The regex pins the textual shape (rejecting the broader forms that
      ``date.fromisoformat`` accepts on Python >= 3.11, e.g. ``20250101`` or
      ``2025-W01-1``); ``date.fromisoformat`` then enforces calendar validity, so
      impossible dates such as ``2025-13-45`` or ``2025-02-30`` are rejected
      rather than merely shape-matched.
    """
    if isinstance(value, datetime_cls):
        # datetime is a date subclass; a timestamp scalar is not a date-only value.
        return False
    if isinstance(value, date_cls):
        return True
    return isinstance(value, str) and bool(_ISO_DATE_RE.match(value)) and _is_calendar_date(value)


def _is_calendar_date(value: str) -> bool:
    try:
        date_cls.fromisoformat(value)
    except ValueError:
        return False
    return True


# Human-readable phrasings for each YAML artifact slug. The drift guard
# requires the union of required artifacts (across all levels in the YAML) to
# appear in each MUTABLE downstream doc (coding-standards.md, formal.md). A
# stale doc that drops one of these phrases entirely fails the gate. ADR-007
# is immutable, so it is exempt from this check.
ARTIFACT_DOC_KEYWORDS: dict[str, tuple[str, ...]] = {
    "unit_tests": ("unit tests",),
    # The keyword also matches "invariants" and "invariant list".
    "invariant_list": ("invariant",),
    "typed_ir_or_contract_coverage": ("typed IR", "contract coverage", "typed IR/contract"),
    "property_based_or_differential_tests": (
        "property-based",
        "differential test",
    ),
    "abstract_state_machine_model": ("abstract state-machine", "state-machine model"),
}


def fail(rule_id: str, message: str, path: str | None) -> PolicyFailure:
    return PolicyFailure(rule_id, message, path)


def load_policy_document(
    repo_root: Path, relative: str, *, rule_prefix: str, missing_message: str
) -> tuple[dict[str, object] | None, list[PolicyFailure]]:
    """Load one YAML authority as a mapping; refuse a missing, unparseable or non-mapping document.

    The failure rules are ``<rule_prefix>-missing``, ``-parse`` and ``-shape``.
    """

    raw, failure = _parsed_policy_yaml(repo_root / relative, relative, rule_prefix, missing_message)
    if failure is None and not isinstance(raw, dict):
        failure = fail(f"{rule_prefix}-shape", f"{relative} must be a YAML mapping at the top level", relative)
    return (raw, []) if failure is None else (None, [failure])


def _parsed_policy_yaml(
    document: Path, relative: str, rule_prefix: str, missing_message: str
) -> tuple[object, PolicyFailure | None]:
    raw: object = None
    failure: PolicyFailure | None = None
    if not document.is_file():
        failure = fail(f"{rule_prefix}-missing", missing_message, relative)
    else:
        try:
            raw = yaml.safe_load(document.read_text(encoding="utf-8"))
        except yaml.YAMLError as exc:
            failure = fail(f"{rule_prefix}-parse", f"failed to parse {relative}: {exc}", relative)
        except YAML_CONTENT_FAILURES:
            failure = fail(f"{rule_prefix}-parse", f"failed to parse {relative}", relative)
    return raw, failure


def check_top_level_fields(data: dict[str, object], path: str) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    for field in _REQUIRED_TOP_LEVEL_FIELDS:
        if field not in data:
            failures.append(fail("assurance-policy-field", f"missing required top-level field: {field}", path))
    if "policy" in data and data["policy"] != POLICY_VALUE:
        failures.append(
            fail(
                "assurance-policy-value",
                f"policy field must be '{POLICY_VALUE}', got '{data['policy']}'",
                path,
            )
        )
    # Reject non-list sequence fields rather than silently coercing them to [].
    for field in ("requirement_refs", "adr_refs"):
        if field in data and not isinstance(data[field], list):
            failures.append(
                fail(
                    "assurance-policy-field-type",
                    f"top-level field '{field}' must be a YAML list; got {type(data[field]).__name__}",
                    path,
                )
            )
    if "levels" in data and not isinstance(data["levels"], list):
        failures.append(
            fail(
                "assurance-policy-field-type",
                f"top-level field 'levels' must be a YAML list; got {type(data['levels']).__name__}",
                path,
            )
        )
    return failures


def check_refs(data: dict[str, object], path: str) -> list[PolicyFailure]:
    requirement_refs = data.get("requirement_refs")
    adr_refs = data.get("adr_refs")
    # Top-level ref lists must contain only strings. Non-string entries are
    # surfaced as type failures rather than silently stringified.
    failures = [
        fail(
            "assurance-policy-field-type",
            f"top-level field '{field_name}' must contain only strings; got non-string element {item!r}",
            path,
        )
        for field_name, value in (("requirement_refs", requirement_refs), ("adr_refs", adr_refs))
        if isinstance(value, list)
        for item in value
        if not isinstance(item, str)
    ]
    if isinstance(requirement_refs, list) and REQUIREMENT_REF not in refs_sequence(requirement_refs):
        failures.append(
            fail(
                "assurance-policy-requirement-ref",
                f"requirement_refs must include {REQUIREMENT_REF}",
                path,
            )
        )
    if isinstance(adr_refs, list):
        adr_strs = refs_sequence(adr_refs)
        failures.extend(
            fail("assurance-policy-adr-ref", f"adr_refs must include {required_adr}", path)
            for required_adr in ADR_REFS
            if required_adr not in adr_strs
        )
    return failures


def _level_sequence(level: dict[str, object], field: str) -> list[str]:
    """Return the level's sequence field as a list of strings.

    Non-string elements are silently dropped here so downstream set operations
    (proportionality, floor, category-binding) are not corrupted. The shape
    check in `_check_levels` separately reports any non-string element as a
    `assurance-policy-level-field-type` failure, so dropping them here does
    not mask the regression.
    """
    value = level.get(field)
    if not isinstance(value, list):
        return []
    return [item for item in value if isinstance(item, str)]


def refs_sequence(value: object) -> list[str]:
    """Same shape as `_level_sequence` but for top-level refs."""
    if not isinstance(value, list):
        return []
    return [item for item in value if isinstance(item, str)]


def check_levels(levels: list[object], path: str) -> list[PolicyFailure]:
    present_ids = [level.get("id") if isinstance(level, dict) else None for level in levels]
    # Only a text id can name a canonical level; an unhashable id cannot be a dictionary key.
    by_id = {lv["id"]: lv for lv in levels if isinstance(lv, dict) and isinstance(lv.get("id"), str)}
    return [
        *_level_presence_failures(levels, present_ids, path),
        *_level_duplicate_failures(present_ids, path),
        *_level_order_failures(present_ids, path),
        *(failure for index, level in enumerate(levels) for failure in _level_shape_failures(index, level, path)),
        *_category_binding_failures(by_id, path),
        *_category_union_failures(levels, path),
        *_fm0_prohibited_failures(by_id, path),
        *_required_floor_failures(by_id, path),
        *_required_prohibited_overlap_failures(levels, path),
        *_proportionality_failures(levels, path),
    ]


def _level_presence_failures(levels: list[object], present_ids: list[object], path: str) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    if not levels:
        failures.append(
            fail(
                "assurance-policy-levels-empty",
                "levels list is empty; the policy must enumerate every canonical FM level",
                path,
            )
        )
    # Every baseline canonical level must be present (FM0..FM3 is the floor).
    failures.extend(
        fail("assurance-policy-level-missing", f"levels list is missing canonical level {expected}", path)
        for expected in CANONICAL_LEVEL_IDS
        if expected not in present_ids
    )
    return failures


def _level_duplicate_failures(present_ids: list[object], path: str) -> list[PolicyFailure]:
    # Level ids must be unique. `by_id` would otherwise silently keep only the
    # last entry, leaving a non-canonical mapping with ambiguous semantics.
    seen: set[str] = set()
    duplicates: list[str] = []
    for level_id in present_ids:
        match level_id:
            case str() if level_id in seen:
                duplicates.append(level_id)
            case str():
                seen.add(level_id)
    if not duplicates:
        return []
    return [
        fail(
            "assurance-policy-level-duplicate",
            f"level ids must be unique; duplicates: {sorted(set(duplicates))}",
            path,
        )
    ]


def _level_order_failures(present_ids: list[object], path: str) -> list[PolicyFailure]:
    # Every FM-numbered level must appear in ascending numeric order. This
    # covers the baseline canonical levels AND any future FM4+ -- inserting
    # FM4 before FM2 or between FM0 and FM1 is a failure.
    fm_numbered_ids = [lid for lid in present_ids if isinstance(lid, str) and _fm_index(lid) is not None]
    expected_fm_order = sorted(fm_numbered_ids, key=_fm_index)
    if fm_numbered_ids == expected_fm_order:
        return []
    return [
        fail(
            "assurance-policy-level-order",
            f"FM-numbered levels must appear in ascending numeric order; got {fm_numbered_ids}, "
            f"expected {expected_fm_order}",
            path,
        )
    ]


def _level_shape_failures(index: int, level: object, path: str) -> list[PolicyFailure]:
    """Per-level shape: an FM level id, required keys, sequence fields actually lists."""
    if not isinstance(level, dict):
        return [fail("assurance-policy-level-field", f"level entry is not a mapping: {level!r}", path)]
    failures: list[PolicyFailure] = []
    # ADR-018 enumerates FM levels, so an id that is not FM-numbered would escape the order and
    # proportionality checks.
    if "id" in level and _fm_index(level["id"]) is None:
        failures.append(
            fail("assurance-policy-level-id", f"level {index} id must be FM followed by ASCII digits", path)
        )
    failures.extend(
        fail(
            "assurance-policy-level-field",
            f"level '{level.get('id', '?')}' missing required field: {field}",
            path,
        )
        for field in _REQUIRED_LEVEL_FIELDS
        if field not in level
    )
    for field in _LEVEL_SEQUENCE_FIELDS:
        failures.extend(_level_sequence_field_failures(level, field, path))
    return failures


def _level_sequence_field_failures(level: dict[str, object], field: str, path: str) -> list[PolicyFailure]:
    if field not in level:
        return []
    value = level[field]
    if not isinstance(value, list):
        return [
            fail(
                "assurance-policy-level-field-type",
                f"level '{level.get('id', '?')}' field '{field}' must be a YAML list; got {type(value).__name__}",
                path,
            )
        ]
    return [
        fail(
            "assurance-policy-level-field-type",
            f"level '{level.get('id', '?')}' field '{field}' must contain only "
            f"strings; got non-string element {item!r}",
            path,
        )
        for item in value
        if not isinstance(item, str)
    ]


def _category_binding_failures(by_id: dict[str, dict[str, object]], path: str) -> list[PolicyFailure]:
    # Each level must claim its primary canonical category. This pins the
    # category-to-level binding, not just the union (the ASR-505 statement
    # guard).
    failures: list[PolicyFailure] = []
    for level_id, expected_category in _LEVEL_PRIMARY_CATEGORY.items():
        level = by_id.get(level_id)
        categories = _level_sequence(level, "change_categories") if level is not None else []
        if level is not None and expected_category not in categories:
            failures.append(
                fail(
                    "assurance-policy-categories",
                    f"level {level_id} must claim canonical change category '{expected_category}' "
                    f"(per the ASR-505 statement); got {categories}",
                    path,
                )
            )
    return failures


def _category_union_failures(levels: list[object], path: str) -> list[PolicyFailure]:
    # Belt-and-suspenders: the union of every level's change_categories must
    # still cover every word in the ASR-505 statement. This catches a future
    # level that drops one of the canonical words without triggering the
    # binding check above.
    category_union = {
        cat for level in levels if isinstance(level, dict) for cat in _level_sequence(level, "change_categories")
    }
    missing_categories = [cat for cat in REQUIRED_CHANGE_CATEGORIES if cat not in category_union]
    if not missing_categories:
        return []
    return [
        fail(
            "assurance-policy-categories",
            f"change_categories union must include every word in the ASR-505 statement "
            f"({REQUIRED_CHANGE_CATEGORIES}); missing: {missing_categories}",
            path,
        )
    ]


def _fm0_prohibited_failures(by_id: dict[str, dict[str, object]], path: str) -> list[PolicyFailure]:
    # FM0 must prohibit TLA+ and Alloy explicitly.
    fm0 = by_id.get("FM0")
    if fm0 is None:
        return []
    missing = sorted(_FM0_PROHIBITED_ARTIFACTS - set(_level_sequence(fm0, "prohibited_artifacts")))
    if not missing:
        return []
    return [
        fail(
            "assurance-policy-fm0-prohibited",
            f"FM0 must list {sorted(_FM0_PROHIBITED_ARTIFACTS)} in prohibited_artifacts; missing: {missing}",
            path,
        )
    ]


def _required_floor_failures(by_id: dict[str, dict[str, object]], path: str) -> list[PolicyFailure]:
    # Per-level required-artifact floor (from ADR-007). The YAML may require
    # MORE; it may not require less.
    failures: list[PolicyFailure] = []
    for level_id, floor in _LEVEL_REQUIRED_FLOOR.items():
        level = by_id.get(level_id)
        missing = sorted(floor - set(_level_sequence(level, "required_artifacts"))) if level is not None else []
        if missing:
            failures.append(
                fail(
                    "assurance-policy-required-floor",
                    f"{level_id}'s required_artifacts must include the ADR-007 floor; missing: {missing}",
                    path,
                )
            )
    return failures


def _required_prohibited_overlap_failures(levels: list[object], path: str) -> list[PolicyFailure]:
    # Required and prohibited sets must be disjoint per level.
    failures: list[PolicyFailure] = []
    for level in levels:
        if not isinstance(level, dict):
            continue
        required = set(_level_sequence(level, "required_artifacts"))
        overlap = sorted(required & set(_level_sequence(level, "prohibited_artifacts")))
        if overlap:
            failures.append(
                fail(
                    "assurance-policy-required-prohibited-overlap",
                    f"level '{level.get('id', '?')}' has artifacts in both required_artifacts and "
                    f"prohibited_artifacts: {overlap}",
                    path,
                )
            )
    return failures


def _proportionality_failures(levels: list[object], path: str) -> list[PolicyFailure]:
    # Consecutive-pair proportionality across every FM-numbered level, not
    # just FM2/FM3. FM4 (if present) must be a superset of FM3, and so on.
    fm_levels_ordered = sorted(
        (lv for lv in levels if isinstance(lv, dict) and _fm_index(lv.get("id")) is not None),
        key=lambda lv: _fm_index(lv.get("id")),
    )
    failures: list[PolicyFailure] = []
    for parent, child in zip(fm_levels_ordered, fm_levels_ordered[1:], strict=False):
        child_id = child.get("id", "?")
        missing = sorted(
            set(_level_sequence(parent, "required_artifacts")) - set(_level_sequence(child, "required_artifacts"))
        )
        if missing:
            failures.append(
                fail(
                    "assurance-policy-proportionality",
                    f"{child_id}'s required_artifacts must be a superset of {parent.get('id', '?')}'s; "
                    f"missing from {child_id}: {missing}",
                    path,
                )
            )
    return failures


def _fm_index(level_id: object) -> tuple[int, str] | None:
    """Return the numeric order key of an FM-numbered level id, else None.

    The key compares the significant digits by count and then by value, so FM10
    follows FM9 without int(), which refuses a string beyond the interpreter
    digit limit.
    """
    if not isinstance(level_id, str) or not level_id.startswith("FM"):
        return None
    suffix = level_id[2:]
    # str.isdigit() also accepts digits that int() refuses, such as "²".
    if not (suffix.isascii() and suffix.isdigit()):
        return None
    digits = suffix.lstrip("0") or "0"
    return len(digits), digits


def drift_targets(levels: list[object]) -> list[tuple[str, str]]:
    """Return (level_id, level_name) pairs that mutable downstream docs must mention.

    Names are derived from the YAML so a future FM4 (or a name change to an
    existing level) flows through to every drift check without editing this
    file. The id is checked AS-IS; the name is checked after collapsing runs
    of whitespace, since Markdown sometimes wraps long names.
    """
    targets: list[tuple[str, str]] = []
    for level in levels:
        if not isinstance(level, dict):
            continue
        level_id = level.get("id")
        name = level.get("name")
        if isinstance(level_id, str) and isinstance(name, str):
            targets.append((level_id, name))
    return targets


def baseline_drift_targets(levels: list[object]) -> list[tuple[str, str]]:
    """Return drift targets restricted to the BASELINE canonical levels.

    Used for ADR-007, which is immutable per the ADR README and therefore
    cannot be required to mention a future FM4. The baseline floor (FM0..FM3)
    is fixed at policy adoption time; ADR-007 is required to mention it, and
    nothing more. Extending the ladder requires a superseding or
    complementary ADR (e.g. ADR-018, which governs the canonical YAML).
    """
    # Only a text id can name a canonical level; an unhashable id cannot be a dictionary key.
    by_id = {lv["id"]: lv for lv in levels if isinstance(lv, dict) and isinstance(lv.get("id"), str)}
    targets: list[tuple[str, str]] = []
    for canonical_id in CANONICAL_LEVEL_IDS:
        level = by_id.get(canonical_id)
        if not isinstance(level, dict):
            # Level missing — _check_levels reports it separately. Fall back
            # to id-only so the drift guard still runs.
            targets.append((canonical_id, ""))
            continue
        name = level.get("name")
        targets.append((canonical_id, name if isinstance(name, str) else ""))
    return targets


def required_artifact_union(levels: list[object]) -> set[str]:
    """Return the union of YAML required_artifacts across every level."""
    union: set[str] = set()
    for level in levels:
        if isinstance(level, dict):
            union.update(_level_sequence(level, "required_artifacts"))
    return union


def policy_level_ids(levels: list[object]) -> set[str]:
    """Return valid FM level ids from the canonical YAML."""
    return {level["id"] for level in levels if isinstance(level, dict) and isinstance(level.get("id"), str)}


def required_artifacts_by_level(levels: list[object]) -> dict[str, set[str]]:
    """Return YAML-required artifact kinds per FM level."""
    by_level: dict[str, set[str]] = {}
    for level in levels:
        if isinstance(level, dict) and isinstance(level.get("id"), str):
            by_level[level["id"]] = set(_level_sequence(level, "required_artifacts"))
    return by_level


def is_filled_field(value: str | None) -> bool:
    """Return true when a template field has been replaced with a real value."""
    if value is None:
        return False
    normalized = value.strip().lower()
    if not normalized or normalized in {"tbd", "todo", "none yet", "n/a"}:
        return False
    return "<" not in value and "..." not in value
