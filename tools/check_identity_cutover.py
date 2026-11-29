#!/usr/bin/env python3
"""Reject retired project naming outside exact content-bound records."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import re
import subprocess
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path

from raes_contracts.errors import InvalidInputError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.policy.checker_cli import add_json_option, report_failures
from tools.policy.common import (
    PolicyFailure,
    load_bounded_json_object,
    safe_repo_path,
)

MANIFEST_PATH = "tools/policy/historical_identity_records.json"
MANIFEST_SCHEMA = "historical-identity-records/v3"
MAX_MANIFEST_BYTES = 1_000_000
IDENTITY_PATTERN = re.compile(
    rb"(?:(?<![A-Za-z0-9])|(?<=\\[nrt])|(?<=\\x0[9aAdD])|(?<=\\u000[9aAdD]))"
    rb"(?:A"
    rb"CES|A"
    rb"ces|a"
    rb"ces)(?:[-_.][A-Za-z0-9]+)*"
)
RECORD_CLASSES = {
    "accepted-adr",
    "dated-design-record",
    "historical-index",
    "lifecycle-record",
    "provenance-record",
    "release-history",
    "research-record",
}
OPERATIONAL_BINDING_CLASSES = {"external-service-project-key"}
GENERATED_HISTORY_CLASSES = {"generated-release-history"}

RULE_LIVE = "identity-cutover-live-token"
RULE_MANIFEST = "identity-cutover-manifest"
RULE_MANIFEST_PATH = "identity-cutover-manifest-path"
RULE_HISTORICAL_COUNT = "identity-cutover-historical-count"
RULE_OPERATIONAL_COUNT = "identity-cutover-operational-count"
RULE_GENERATED_CONTENT = "identity-cutover-generated-content"
RULE_GENERATED_COUNT = "identity-cutover-generated-count"
RULE_GENERATED_HEAD = "identity-cutover-generated-head"
RULE_TRACKED_TREE = "identity-cutover-tracked-tree"


@dataclass(frozen=True)
class HistoricalRecord:
    path: str
    record_class: str
    rationale: str
    occurrences: int


@dataclass(frozen=True)
class OperationalBinding:
    path: str
    binding_class: str
    rationale: str
    occurrences: int


@dataclass(frozen=True)
class GeneratedHistoryRecord:
    """A record whose immutable history is a suffix and whose head is machine-written.

    ``release-history`` pins a whole file, which cannot hold for a file a release
    bot rewrites. release-please inserts each new release above the existing ones,
    so the retired-identity exemption is bound to the classified tail while the
    generated head is held to the stricter live-tree rule of zero occurrences.
    """

    path: str
    record_class: str
    rationale: str
    occurrences: int
    classified_suffix_bytes: int


def _manifest_failure(message: str) -> PolicyFailure:
    return PolicyFailure(RULE_MANIFEST, message, MANIFEST_PATH)


def load_historical_records(
    repo_root: Path,
) -> tuple[
    dict[str, HistoricalRecord],
    dict[str, OperationalBinding],
    dict[str, GeneratedHistoryRecord],
    list[PolicyFailure],
]:
    lists, failures = _manifest_lists(repo_root)
    if lists is None:
        return {}, {}, {}, failures
    raw_records, raw_bindings, raw_generated = lists
    claimed: set[str] = set()
    records = {
        entry["path"]: HistoricalRecord(**entry)
        for entry in _admitted_entries(repo_root, raw_records, _RECORD_RULES, claimed, failures)
    }
    bindings = {
        entry["path"]: OperationalBinding(**entry)
        for entry in _admitted_entries(repo_root, raw_bindings, _BINDING_RULES, claimed, failures)
    }
    generated = {
        entry["path"]: GeneratedHistoryRecord(**entry)
        for entry in _admitted_entries(repo_root, raw_generated, _GENERATED_RULES, claimed, failures)
    }
    return records, bindings, generated, failures


_MANIFEST_LISTS = ("records", "operational_bindings", "generated_history_records")


def _manifest_lists(repo_root: Path) -> tuple[list[list[object]] | None, list[PolicyFailure]]:
    """Return the manifest's three entry lists, or None with the failures that stop the load."""
    try:
        payload = load_bounded_json_object(repo_root, MANIFEST_PATH, max_bytes=MAX_MANIFEST_BYTES)
    except (OSError, InvalidInputError) as exc:
        return None, [_manifest_failure(str(exc))]
    failures: list[PolicyFailure] = []
    if payload.get("schema_version") != MANIFEST_SCHEMA:
        failures.append(_manifest_failure(f"schema_version must be {MANIFEST_SCHEMA!r}"))
    lists: list[list[object]] = []
    for name in _MANIFEST_LISTS:
        value = payload.get(name)
        if not isinstance(value, list):
            failures.append(_manifest_failure(f"{name} must be a list"))
            break
        lists.append(value)
    return (lists if len(lists) == len(_MANIFEST_LISTS) else None), failures


@dataclass(frozen=True)
class _EntryRules:
    """The closed shape of one manifest entry list and the wording of its refusals."""

    list_name: str
    class_field: str
    classes: set[str]
    count_fields: tuple[str, ...]
    unsafe_message: str
    duplicate_message: str

    @property
    def keys(self) -> set[str]:
        return {"path", self.class_field, "rationale", *self.count_fields}


_RECORD_RULES = _EntryRules(
    "records",
    "record_class",
    RECORD_CLASSES,
    ("occurrences",),
    "historical path is unsafe",
    "duplicate historical record path {path!r}",
)
_BINDING_RULES = _EntryRules(
    "operational_bindings",
    "binding_class",
    OPERATIONAL_BINDING_CLASSES,
    ("occurrences",),
    "operational binding path is unsafe",
    "duplicate content-bound path {path!r}",
)
_GENERATED_RULES = _EntryRules(
    "generated_history_records",
    "record_class",
    GENERATED_HISTORY_CLASSES,
    ("occurrences", "classified_suffix_bytes"),
    "generated history path is unsafe",
    "duplicate content-bound path {path!r}",
)


def _admitted_entries(
    repo_root: Path, raw_entries: list[object], rules: _EntryRules, claimed: set[str], failures: list[PolicyFailure]
) -> list[dict[str, object]]:
    """Return the admitted entries in order; each entry claims its path for the later lists."""
    admitted: list[dict[str, object]] = []
    own: set[str] = set()
    for index, raw_entry in enumerate(raw_entries):
        # The historical records list refuses only its own repeats; later lists also refuse earlier paths.
        taken = own if rules is _RECORD_RULES else claimed | own
        failure = _entry_failure(repo_root, index, raw_entry, rules, taken)
        if failure is not None:
            failures.append(failure)
            continue
        own.add(raw_entry["path"])
        admitted.append(dict(raw_entry))
    claimed.update(own)
    return admitted


def _entry_failure(
    repo_root: Path, index: int, raw_entry: object, rules: _EntryRules, taken: set[str]
) -> PolicyFailure | None:
    label = f"{rules.list_name}[{index}]"
    path = raw_entry.get("path") if isinstance(raw_entry, dict) else None
    checks: tuple[Callable[[], PolicyFailure | None], ...] = (
        lambda: None if isinstance(raw_entry, dict) else _manifest_failure(f"{label} must be an object"),
        lambda: (
            None
            if set(raw_entry) == rules.keys
            else _manifest_failure(f"{label} must contain exactly {sorted(rules.keys)!r}")
        ),
        lambda: (
            None if isinstance(path, str) and path else _manifest_failure(f"{label}.path must be a non-empty string")
        ),
        lambda: _manifest_failure(rules.duplicate_message.format(path=path)) if path in taken else None,
        lambda: (
            PolicyFailure(RULE_MANIFEST_PATH, rules.unsafe_message, path)
            if safe_repo_path(repo_root, path) is None
            else None
        ),
        lambda: _entry_value_failure(label, raw_entry, rules),
    )
    return next((failure for check in checks if (failure := check()) is not None), None)


def _entry_value_failure(label: str, raw_entry: dict[str, object], rules: _EntryRules) -> PolicyFailure | None:
    entry_class = raw_entry.get(rules.class_field)
    rationale = raw_entry.get("rationale")
    message = None
    # A class that is not text, such as an unhashable list, cannot be a member of the set.
    if not isinstance(entry_class, str) or entry_class not in rules.classes:
        message = f"{label}.{rules.class_field} must be one of {sorted(rules.classes)!r}"
    elif not isinstance(rationale, str) or not rationale.strip():
        message = f"{label}.rationale must be non-empty"
    else:
        message = next(
            (
                f"{label}.{field} must be a positive integer"
                for field in rules.count_fields
                if _not_positive_integer(raw_entry.get(field))
            ),
            None,
        )
    return None if message is None else _manifest_failure(message)


def _not_positive_integer(value: object) -> bool:
    return isinstance(value, bool) or not isinstance(value, int) or value < 1


def _tracked_paths(repo_root: Path) -> tuple[list[str], list[PolicyFailure]]:
    try:
        result = subprocess.run(
            ["git", "ls-files", "-z"],
            cwd=repo_root,
            check=True,
            capture_output=True,
        )
        paths = [raw_path.decode("utf-8") for raw_path in result.stdout.split(b"\0") if raw_path]
    except (OSError, subprocess.CalledProcessError, UnicodeDecodeError) as exc:
        return [], [PolicyFailure(RULE_TRACKED_TREE, f"cannot enumerate tracked files: {exc}")]
    return paths, []


def _match_lines(content: bytes, matches: list[re.Match[bytes]]) -> list[int]:
    return [content.count(b"\n", 0, match.start()) + 1 for match in matches]


def _evaluate_generated_history(
    record: GeneratedHistoryRecord,
    content: bytes,
    relative_path: str,
) -> list[PolicyFailure]:
    """Count retired identities in the classified tail and hold the generated head to zero occurrences."""
    boundary = len(content) - record.classified_suffix_bytes
    if boundary < 0:
        return [
            PolicyFailure(
                RULE_GENERATED_CONTENT,
                (
                    f"generated history record is {len(content)} bytes, shorter than its classified "
                    f"suffix of {record.classified_suffix_bytes} bytes; the immutable tail was truncated"
                ),
                relative_path,
            )
        ]

    head, suffix = content[:boundary], content[boundary:]
    failures: list[PolicyFailure] = []

    suffix_matches = list(IDENTITY_PATTERN.finditer(suffix))
    if len(suffix_matches) != record.occurrences:
        failures.append(
            PolicyFailure(
                RULE_GENERATED_COUNT,
                (
                    f"generated history record declares {record.occurrences} occurrences in its "
                    f"classified tail but contains {len(suffix_matches)}"
                ),
                relative_path,
            )
        )

    head_matches = list(IDENTITY_PATTERN.finditer(head))
    if head_matches:
        lines = _match_lines(content, head_matches)
        displayed = ", ".join(str(line) for line in lines[:8])
        suffix_note = "" if len(lines) <= 8 else f", plus {len(lines) - 8} more"
        failures.append(
            PolicyFailure(
                RULE_GENERATED_HEAD,
                (
                    f"contains {len(head_matches)} retired identity occurrence(s) outside the classified "
                    f"tail at line(s) {displayed}{suffix_note}; newly generated content carries no exemption"
                ),
                relative_path,
            )
        )

    return failures


def evaluate_identity_cutover(repo_root: Path = REPO_ROOT) -> list[PolicyFailure]:
    records, bindings, generated, failures = load_historical_records(repo_root)
    tracked_paths, tracked_failures = _tracked_paths(repo_root)
    failures.extend(tracked_failures)
    if failures:
        return failures

    tracked = set(tracked_paths)
    for record_path in sorted(records.keys() - tracked):
        failures.append(
            PolicyFailure(
                RULE_MANIFEST_PATH,
                "historical record is not a tracked file",
                record_path,
            )
        )
    for binding_path in sorted(bindings.keys() - tracked):
        failures.append(
            PolicyFailure(
                RULE_MANIFEST_PATH,
                "operational binding is not a tracked file",
                binding_path,
            )
        )
    for generated_path in sorted(generated.keys() - tracked):
        failures.append(
            PolicyFailure(
                RULE_MANIFEST_PATH,
                "generated history record is not a tracked file",
                generated_path,
            )
        )

    for relative_path in tracked_paths:
        path = safe_repo_path(repo_root, relative_path)
        if path is None or not path.is_file():
            failures.append(
                PolicyFailure(
                    RULE_TRACKED_TREE,
                    "tracked path is missing, unsafe, or not a regular file",
                    relative_path,
                )
            )
            continue
        try:
            content = path.read_bytes()
        except OSError as exc:
            failures.append(
                PolicyFailure(
                    RULE_TRACKED_TREE,
                    f"tracked file cannot be read: {exc}",
                    relative_path,
                )
            )
            continue

        generated_record = generated.get(relative_path)
        if generated_record is not None:
            failures.extend(_evaluate_generated_history(generated_record, content, relative_path))
            continue

        matches = list(IDENTITY_PATTERN.finditer(content))
        record = records.get(relative_path)
        binding = bindings.get(relative_path)
        content_bound = record or binding
        if content_bound is not None:
            if len(matches) != content_bound.occurrences:
                failures.append(
                    PolicyFailure(
                        RULE_HISTORICAL_COUNT if record is not None else RULE_OPERATIONAL_COUNT,
                        (
                            f"historical record declares {content_bound.occurrences} occurrences "
                            f"but contains {len(matches)}"
                            if record is not None
                            else f"operational binding declares {content_bound.occurrences} occurrences "
                            f"but contains {len(matches)}"
                        ),
                        relative_path,
                    )
                )
            continue

        if matches:
            lines = _match_lines(content, matches)
            displayed = ", ".join(str(line) for line in lines[:8])
            suffix = "" if len(lines) <= 8 else f", plus {len(lines) - 8} more"
            failures.append(
                PolicyFailure(
                    RULE_LIVE,
                    f"contains {len(matches)} retired identity occurrence(s) at line(s) {displayed}{suffix}",
                    relative_path,
                )
            )
    return failures


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    add_json_option(parser, help="Emit failures as JSON.")
    args = parser.parse_args()

    return report_failures(evaluate_identity_cutover(REPO_ROOT), as_json=args.json, empty_json=True)


if __name__ == "__main__":
    raise SystemExit(run_application(main))
