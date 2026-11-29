"""Shared checks of controlled-vocabulary source snapshots (ADR-123).

The ATT&CK, ATLAS, NIST CSF, ActivityStreams and FIPA checkers compare a
committed source snapshot and its catalog entry with pinned upstream data. Each
checker supplies its source configuration: published model, expected metadata,
URL rule, extraction and comparison. This module owns the flow they share:
bounded loading, metadata comparison, the closed-catalog rules, the reviewed
lock selection, URL pinning before transport, locked acquisition and the
command line. Remote verification runs only with ``--verify-remote``. An
approved local input has no network fallback.
"""

from __future__ import annotations

import argparse
import sys
import urllib.parse
from collections.abc import Callable, Collection, Iterable, Mapping
from pathlib import Path
from typing import TYPE_CHECKING

from tools.policy.common import decode_bounded_json

if TYPE_CHECKING:
    from raes_contracts.contracts import ControlledVocabularyDefinitionModel

    from tools.tooling_policy_gate import LockedArtifactSelection

URL_MISMATCH = "source URL differs from the reviewed lock selection"
LOCAL_INPUT_HELP = "Admit an approved local raw object instead of a fresh network transfer (no network fallback)."


def load_source_json(path: Path) -> object:
    """Load a committed snapshot or catalog; the limit messages name the file."""

    return decode_bounded_json(path.read_text(encoding="utf-8"), path.name)


def field_failures(prefix: str, actual: Mapping[str, object], expected: Mapping[str, object]) -> list[str]:
    """Return ``<prefix><field> is <actual>; expected <expected>`` for each differing field, in order."""

    return [
        f"{prefix}{field} is {actual[field]!r}; expected {expected_value!r}"
        for field, expected_value in expected.items()
        if actual[field] != expected_value
    ]


def citation_failures(prefix: str, citations: Collection[str], required: Iterable[str]) -> list[str]:
    """Return ``<prefix>citation_urls must include <url>`` for each required URL that is absent."""

    return [f"{prefix}citation_urls must include {url}" for url in required if url not in citations]


def closed_catalog_failures(
    catalog_path: str, vocabulary_id: str, vocabulary: ControlledVocabularyDefinitionModel
) -> list[str]:
    """Require an optional source catalog with no governed scope and a closed extension policy."""

    failures: list[str] = []
    if vocabulary.governed_scopes != []:
        failures.append(
            f"{catalog_path}: {vocabulary_id}.governed_scopes is {vocabulary.governed_scopes!r}; expected {[]!r}"
        )
    if vocabulary.extension_policy != "closed":
        failures.append(f"{catalog_path}: {vocabulary_id} must remain a closed optional source catalog")
    return failures


def tactic_term_failures(
    catalog_path: str,
    vocabulary_id: str,
    vocabulary: ControlledVocabularyDefinitionModel,
    source_terms: list[dict[str, str]],
    authority: str,
) -> list[str]:
    """Compare the catalog terms with the pinned tactic snapshot of an ATT&CK-shaped matrix, in matrix order."""

    failures: list[str] = []
    expected_shortnames = [term["shortname"] for term in source_terms]
    actual_shortnames = list(vocabulary.terms)
    if actual_shortnames != expected_shortnames:
        failures.append(
            f"{catalog_path}: {vocabulary_id} term order/content differs from pinned {authority} matrix "
            f"order; actual={actual_shortnames!r} expected={expected_shortnames!r}"
        )
    for source_term in source_terms:
        shortname = source_term["shortname"]
        term = vocabulary.terms.get(shortname)
        if term is None:
            failures.append(f"{catalog_path}: missing {authority} tactic {shortname!r}")
            continue
        if term.title != source_term["name"]:
            failures.append(f"{catalog_path}: {shortname}.title is {term.title!r}; expected {source_term['name']!r}")
        if term.description != source_term["description"]:
            failures.append(f"{catalog_path}: {shortname}.description differs from pinned {authority} text")
        if term.source_id != source_term["tactic_id"]:
            failures.append(
                f"{catalog_path}: {shortname}.source_id is {term.source_id!r}; expected {source_term['tactic_id']!r}"
            )
        if term.source_url != source_term["url"]:
            failures.append(
                f"{catalog_path}: {shortname}.source_url is {term.source_url!r}; expected {source_term['url']!r}"
            )
    return failures


def select_snapshot(*, artifact_id: str, version: str, lock_name: str) -> LockedArtifactSelection:
    """Return the reviewed lock selection of one source snapshot: one source URL and one raw object."""

    from tools import tooling_policy_gate

    selection = tooling_policy_gate.load_tooling_artifact_selection(
        artifact_id=artifact_id,
        version=version,
        platform_id="source-any",
        profile_id="source-snapshot",
    )
    if len(selection.source_urls) != 1 or len(selection.raw_manifest) != 1:
        raise tooling_policy_gate.ArtifactPolicyError(
            f"{lock_name} lock selection must contain one source and raw snapshot"
        )
    return selection


def pinned_url_failure(url: str, allowed: Callable[[urllib.parse.ParseResult], bool], message: str) -> str | None:
    """Return ``message`` unless ``url`` parses as HTTPS and satisfies the source's ``allowed`` rule."""

    try:
        parsed = urllib.parse.urlparse(url)
    except ValueError:
        # urlparse refuses a malformed authority, such as an unclosed IPv6 bracket.
        return message
    return None if parsed.scheme == "https" and allowed(parsed) else message


def verify_snapshot(
    selection: LockedArtifactSelection,
    *,
    source_path: str,
    artifact_id: str,
    url_failure: str | None,
    acquire: Callable[..., bytes],
    compare: Callable[[bytes], list[str]],
    local_input: Path | None = None,
) -> list[str]:
    """Acquire the locked snapshot and compare it; a URL failure stops the check before any transport.

    ``acquire`` is the maintained-client acquirer. ``compare`` returns the
    source-specific differences between the snapshot bytes and the committed data.
    """

    from tools.maintained_client_acquisition import ArtifactAcquisitionError

    if url_failure is not None:
        return [url_failure]
    try:
        data = acquire(
            artifact_id=artifact_id,
            source_url=selection.source_urls[0],
            expected=selection.raw_manifest[0],
            local_input=local_input,
        )
    except ArtifactAcquisitionError as error:
        return [f"{source_path}: {error}"]
    return compare(data)


def require_verify_remote(parser: argparse.ArgumentParser, args: argparse.Namespace, *local_inputs: str) -> None:
    """Refuse an approved local input without ``--verify-remote``; ``local_inputs`` are the option names."""

    if any(getattr(args, option.removeprefix("--").replace("-", "_")) is not None for option in local_inputs):
        if not args.verify_remote:
            parser.error(
                f"{' and '.join(local_inputs)} {'require' if len(local_inputs) > 1 else 'requires'} --verify-remote"
            )


def run_snapshot_checker(
    label: str,
    failures: Callable[[], list[str]],
    expected_errors: tuple[type[Exception], ...],
) -> int:
    """Print each failure, or an expected error, as ``[<label>] <message>`` on stderr; return the exit code."""

    try:
        found = failures()
    except expected_errors as exc:
        print(f"[{label}] {exc}", file=sys.stderr)
        return 1
    for failure in found:
        print(f"[{label}] {failure}", file=sys.stderr)
    return 1 if found else 0
