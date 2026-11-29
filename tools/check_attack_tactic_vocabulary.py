#!/usr/bin/env python3
"""Validate the ACT-609 offensive behavior vocabulary against pinned ATT&CK data."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import json
from pathlib import Path
from typing import Any

from pydantic import ValidationError
from raes_contracts.contracts import (
    AttackEnterpriseTacticsSourceModel,
    ControlledVocabularyCatalogModel,
)
from raes_contracts.digests import sha256_digest
from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.vocabulary_snapshots import (
    LOCAL_INPUT_HELP,
    URL_MISMATCH,
    closed_catalog_failures,
    field_failures,
    pinned_url_failure,
    require_verify_remote,
    run_snapshot_checker,
    select_snapshot,
    tactic_term_failures,
    verify_snapshot,
)
from tools.vocabulary_snapshots import load_source_json as _load_json

VOCABULARY_ID = "participant-offensive-behavior-activities"
CATALOG_RELATIVE_PATH = "contracts/concept-authority/controlled-vocabularies-v1.json"
SOURCE_RELATIVE_PATH = "contracts/concept-authority/attack-enterprise-tactics-source-v1.json"
SOURCE_AUTHORITY = "MITRE ATT&CK"
SOURCE_DOMAIN = "enterprise-attack"
SOURCE_VERSION = "v19.1"
SOURCE_URL = (
    "https://raw.githubusercontent.com/mitre-attack/attack-stix-data/"
    "v19.1/enterprise-attack/enterprise-attack-19.1.json"
)
SOURCE_DIGEST = "sha256:bdf1ce86a4e604214c5076d37ae4dcb322678afc528df8492e6fdc1b554f5da3"
LICENSE_URL = "https://attack.mitre.org/resources/legal-and-branding/terms-of-use/"
LICENSE_NOTICE = (
    "\u00a9 2026 The MITRE Corporation. This work is reproduced and distributed with the permission "
    "of The MITRE Corporation."
)
MATRIX_NAME = "Enterprise ATT&CK"
ARTIFACT_ID = "attack-enterprise-tactics-snapshot"


def _mitre_reference(stix_object: dict[str, Any]) -> dict[str, Any]:
    for reference in stix_object.get("external_references", []):
        if reference.get("source_name") == "mitre-attack":
            return reference
    raise InvalidInputError(f"STIX object {stix_object.get('id')} is missing a mitre-attack external reference")


def _extract_enterprise_tactics(stix_payload: dict[str, Any]) -> list[dict[str, str]]:
    objects = stix_payload.get("objects", [])
    tactics_by_stix_id = {
        item["id"]: item
        for item in objects
        if item.get("type") == "x-mitre-tactic"
        and not item.get("revoked", False)
        and not item.get("x_mitre_deprecated", False)
    }
    matrix = next(
        (item for item in objects if item.get("type") == "x-mitre-matrix" and item.get("name") == MATRIX_NAME),
        None,
    )
    if matrix is None:
        raise InvalidInputError(f"STIX payload is missing matrix {MATRIX_NAME!r}")

    extracted: list[dict[str, str]] = []
    for tactic_ref in matrix.get("tactic_refs", []):
        tactic = tactics_by_stix_id.get(tactic_ref)
        if tactic is None:
            raise InvalidInputError(f"matrix references missing active tactic {tactic_ref!r}")
        reference = _mitre_reference(tactic)
        extracted.append(
            {
                "tactic_id": str(reference["external_id"]),
                "shortname": str(tactic["x_mitre_shortname"]),
                "name": str(tactic["name"]),
                "description": str(tactic["description"]),
                "url": str(reference["url"]),
                "stix_id": str(tactic["id"]),
            }
        )
    return extracted


def _source_tactics(source: AttackEnterpriseTacticsSourceModel) -> list[dict[str, str]]:
    return [
        {
            "tactic_id": tactic.tactic_id,
            "shortname": tactic.shortname,
            "name": tactic.name,
            "description": tactic.description,
            "url": tactic.url,
            "stix_id": tactic.stix_id,
        }
        for tactic in source.tactics
    ]


def _source_tactics(source: AttackEnterpriseTacticsSourceModel) -> list[dict[str, str]]:
    return [
        {
            "tactic_id": tactic.tactic_id,
            "shortname": tactic.shortname,
            "name": tactic.name,
            "description": tactic.description,
            "url": tactic.url,
            "stix_id": tactic.stix_id,
        }
        for tactic in source.tactics
    ]


def _check_source_metadata(source: AttackEnterpriseTacticsSourceModel) -> list[str]:
    expected = {
        "source_authority": SOURCE_AUTHORITY,
        "source_domain": SOURCE_DOMAIN,
        "source_version": SOURCE_VERSION,
        "source_url": SOURCE_URL,
        "source_digest": SOURCE_DIGEST,
        "license_url": LICENSE_URL,
        "license_notice": LICENSE_NOTICE,
    }
    failures = field_failures(f"{SOURCE_RELATIVE_PATH}: ", source.model_dump(), expected)
    if SOURCE_URL not in source.citation_urls:
        failures.append(f"{SOURCE_RELATIVE_PATH}: citation_urls must include the pinned STIX bundle URL")
    if LICENSE_URL not in source.citation_urls:
        failures.append(f"{SOURCE_RELATIVE_PATH}: citation_urls must include the MITRE terms URL")
    return failures


def _check_catalog(
    catalog: ControlledVocabularyCatalogModel,
    source: AttackEnterpriseTacticsSourceModel,
) -> list[str]:
    failures: list[str] = []
    vocabulary = catalog.vocabularies.get(VOCABULARY_ID)
    if vocabulary is None:
        return [f"{CATALOG_RELATIVE_PATH}: missing vocabulary {VOCABULARY_ID!r}"]

    if vocabulary.source is None:
        failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID} must declare adopted ATT&CK source metadata")
    else:
        source_fields = {
            "provenance": "adopted",
            "authority": "MITRE ATT&CK Enterprise",
            "authority_version": SOURCE_VERSION,
            "source_artifact_ref": SOURCE_RELATIVE_PATH,
            "source_url": SOURCE_URL,
            "source_digest": SOURCE_DIGEST,
            "license_url": LICENSE_URL,
            "license_notice": LICENSE_NOTICE,
        }
        prefix = f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID}.source."
        failures.extend(field_failures(prefix, vocabulary.source.model_dump(), source_fields))
        if SOURCE_URL not in vocabulary.source.citation_urls:
            failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID}.source.citation_urls omits STIX URL")
        if LICENSE_URL not in vocabulary.source.citation_urls:
            failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID}.source.citation_urls omits terms URL")

    failures.extend(closed_catalog_failures(CATALOG_RELATIVE_PATH, VOCABULARY_ID, vocabulary))
    failures.extend(
        tactic_term_failures(CATALOG_RELATIVE_PATH, VOCABULARY_ID, vocabulary, _source_tactics(source), "ATT&CK")
    )
    return failures


def _remote_url_failure(source: AttackEnterpriseTacticsSourceModel, selected_url: str) -> str | None:
    if source.source_url != selected_url:
        return f"{SOURCE_RELATIVE_PATH}: {URL_MISMATCH}"
    return pinned_url_failure(
        selected_url,
        lambda url: url.netloc == "raw.githubusercontent.com",
        f"{SOURCE_RELATIVE_PATH}: remote verification URL must stay pinned to raw.githubusercontent.com HTTPS",
    )


def _compare_snapshot(source: AttackEnterpriseTacticsSourceModel, data: bytes) -> list[str]:
    failures: list[str] = []
    if sha256_digest(data) != source.source_digest:
        failures.append(f"{SOURCE_RELATIVE_PATH}: source_digest differs from the reviewed lock manifest")
    remote_tactics = _extract_enterprise_tactics(json.loads(data.decode("utf-8")))
    if remote_tactics != _source_tactics(source):
        failures.append(f"{SOURCE_RELATIVE_PATH}: tactic snapshot differs from pinned upstream STIX bundle")
    return failures


def _check_remote(
    source: AttackEnterpriseTacticsSourceModel,
    *,
    local_input: Path | None = None,
) -> list[str]:
    from tools.maintained_client_acquisition import acquire_locked_bytes

    selection = select_snapshot(artifact_id=ARTIFACT_ID, version=SOURCE_VERSION, lock_name="ATT&CK")
    return verify_snapshot(
        selection,
        source_path=SOURCE_RELATIVE_PATH,
        artifact_id=ARTIFACT_ID,
        url_failure=_remote_url_failure(source, selection.source_urls[0]),
        acquire=acquire_locked_bytes,
        compare=lambda data: _compare_snapshot(source, data),
        local_input=local_input,
    )


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--verify-remote",
        action="store_true",
        help="Fetch the pinned upstream STIX bundle and verify digest plus tactic extraction.",
    )
    parser.add_argument("--local-input", type=Path, default=None, help=LOCAL_INPUT_HELP)
    args = parser.parse_args()
    require_verify_remote(parser, args, "--local-input")
    return args


def _failures(args: argparse.Namespace) -> list[str]:
    source = AttackEnterpriseTacticsSourceModel.model_validate(_load_json(REPO_ROOT / SOURCE_RELATIVE_PATH))
    catalog = ControlledVocabularyCatalogModel.model_validate(_load_json(REPO_ROOT / CATALOG_RELATIVE_PATH))

    failures = _check_source_metadata(source)
    failures.extend(_check_catalog(catalog, source))
    if args.verify_remote:
        failures.extend(_check_remote(source, local_input=args.local_input))
    return failures


def main() -> int:
    args = parse_args()
    return run_snapshot_checker(
        "attack-tactic-vocabulary",
        lambda: _failures(args),
        (OSError, UnicodeDecodeError, json.JSONDecodeError, ValidationError, InvalidInputError, OperationalError),
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
