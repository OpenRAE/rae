#!/usr/bin/env python3
"""Validate the ACT-609 AI offensive behavior vocabulary against pinned ATLAS data."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import json
import re
from pathlib import Path
from typing import Any

import yaml
from pydantic import ValidationError
from raes_contracts.contracts import (
    AtlasTacticsSourceModel,
    ControlledVocabularyCatalogModel,
)
from raes_contracts.digests import sha256_digest
from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.vocabulary_snapshots import (
    LOCAL_INPUT_HELP,
    URL_MISMATCH,
    citation_failures,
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

VOCABULARY_ID = "participant-ai-offensive-behavior-activities"
CATALOG_RELATIVE_PATH = "contracts/concept-authority/controlled-vocabularies-v1.json"
SOURCE_RELATIVE_PATH = "contracts/concept-authority/atlas-tactics-source-v1.json"
SOURCE_AUTHORITY = "MITRE ATLAS"
SOURCE_VERSION = "2026.06"
SOURCE_FORMAT_VERSION = "6.0.0"
SOURCE_URL = "https://github.com/mitre-atlas/atlas-data/releases/download/v2026.06/ATLAS-2026.06.yaml"
SOURCE_DIGEST = "sha256:b771de8b1489564b2838a709c7429849a9575dbd94073928817fe1a21661e70a"
RELEASE_URL = "https://github.com/mitre-atlas/atlas-data/releases/tag/v2026.06"
README_URL = "https://github.com/mitre-atlas/atlas-data/blob/main/README.md"
LICENSE_URL = "https://github.com/mitre-atlas/atlas-data/blob/main/LICENSE"
ATLAS_HOME_URL = "https://atlas.mitre.org/"
LICENSE_NOTICE = (
    "Copyright 2021-2026 MITRE. Licensed under the Apache License, Version 2.0. Public Release Case Number 26-1162."
)
COLLECTION_ID = "ATLAS-collection"
MATRIX_ID = "ATLAS-matrix"
ARTIFACT_ID = "atlas-tactics-snapshot"
_RELEASE_ASSET_PATH = "/mitre-atlas/atlas-data/releases/download/v2026.06/ATLAS-2026.06.yaml"
_CITATIONS = (SOURCE_URL, RELEASE_URL, README_URL, LICENSE_URL, ATLAS_HOME_URL)


def _slug(name: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", name.casefold()).strip("-")


def _tactic_url(tactic_id: str) -> str:
    return f"https://atlas.mitre.org/tactics/{tactic_id}/"


def _extract_atlas_tactics(atlas_payload: dict[str, Any]) -> list[dict[str, Any]]:
    if atlas_payload.get("format-version") != SOURCE_FORMAT_VERSION:
        raise InvalidInputError(
            f"ATLAS payload format-version is {atlas_payload.get('format-version')!r}; "
            f"expected {SOURCE_FORMAT_VERSION!r}"
        )
    collection = atlas_payload.get("collection", {})
    if collection.get("id") != COLLECTION_ID or collection.get("version") != SOURCE_VERSION:
        raise InvalidInputError("ATLAS payload collection id/version does not match the pinned source metadata")
    matrix = atlas_payload.get("matrix", {})
    if matrix.get("id") != MATRIX_ID:
        raise InvalidInputError(f"ATLAS payload matrix id is {matrix.get('id')!r}; expected {MATRIX_ID!r}")

    tactics = atlas_payload.get("tactics", {})
    sequences = atlas_payload.get("relationships", {}).get(MATRIX_ID, {}).get("sequences", [])
    extracted: list[dict[str, Any]] = []
    for sequence in sorted(sequences, key=lambda item: item["position"]):
        if sequence.get("source") != MATRIX_ID or sequence.get("relationship-type") != "sequences":
            raise InvalidInputError(f"ATLAS matrix sequence has unexpected shape: {sequence!r}")
        tactic_id = str(sequence["target"])
        tactic = tactics.get(tactic_id)
        if tactic is None:
            raise InvalidInputError(f"ATLAS matrix references missing tactic {tactic_id!r}")
        if tactic.get("object-type") != "tactic" or tactic.get("id") != tactic_id:
            raise InvalidInputError(f"ATLAS tactic {tactic_id!r} has unexpected object-type/id")
        attack_reference = tactic.get("attack-reference") or {}
        extracted.append(
            {
                "tactic_id": tactic_id,
                "shortname": _slug(str(tactic["name"])),
                "name": str(tactic["name"]),
                "description": str(tactic["description"]),
                "url": _tactic_url(tactic_id),
                "position": int(sequence["position"]),
                "uuid": str(tactic["uuid"]),
                "created_date": str(tactic["created-date"]),
                "modified_date": str(tactic["modified-date"]),
                "attack_reference_id": attack_reference.get("id"),
                "attack_reference_url": attack_reference.get("url"),
            }
        )
    return extracted


def _source_tactics(source: AtlasTacticsSourceModel) -> list[dict[str, Any]]:
    return [
        {
            "tactic_id": tactic.tactic_id,
            "shortname": tactic.shortname,
            "name": tactic.name,
            "description": tactic.description,
            "url": tactic.url,
            "position": tactic.position,
            "uuid": tactic.uuid,
            "created_date": tactic.created_date,
            "modified_date": tactic.modified_date,
            "attack_reference_id": tactic.attack_reference_id,
            "attack_reference_url": tactic.attack_reference_url,
        }
        for tactic in source.tactics
    ]


def _check_source_metadata(source: AtlasTacticsSourceModel) -> list[str]:
    expected = {
        "source_authority": SOURCE_AUTHORITY,
        "source_version": SOURCE_VERSION,
        "source_format_version": SOURCE_FORMAT_VERSION,
        "source_url": SOURCE_URL,
        "source_digest": SOURCE_DIGEST,
        "license_url": LICENSE_URL,
        "license_notice": LICENSE_NOTICE,
        "collection_id": COLLECTION_ID,
        "matrix_id": MATRIX_ID,
    }
    failures = field_failures(f"{SOURCE_RELATIVE_PATH}: ", source.model_dump(), expected)
    failures.extend(citation_failures(f"{SOURCE_RELATIVE_PATH}: ", source.citation_urls, _CITATIONS))
    return failures


def _check_catalog(catalog: ControlledVocabularyCatalogModel, source: AtlasTacticsSourceModel) -> list[str]:
    failures: list[str] = []
    vocabulary = catalog.vocabularies.get(VOCABULARY_ID)
    if vocabulary is None:
        return [f"{CATALOG_RELATIVE_PATH}: missing vocabulary {VOCABULARY_ID!r}"]

    if vocabulary.source is None:
        failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID} must declare adopted ATLAS source metadata")
    else:
        source_fields = {
            "provenance": "adopted",
            "authority": "MITRE ATLAS",
            "authority_version": SOURCE_VERSION,
            "source_artifact_ref": SOURCE_RELATIVE_PATH,
            "source_url": SOURCE_URL,
            "source_digest": SOURCE_DIGEST,
            "license_url": LICENSE_URL,
            "license_notice": LICENSE_NOTICE,
        }
        prefix = f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID}.source."
        failures.extend(field_failures(prefix, vocabulary.source.model_dump(), source_fields))
        failures.extend(citation_failures(prefix, vocabulary.source.citation_urls, _CITATIONS))

    failures.extend(closed_catalog_failures(CATALOG_RELATIVE_PATH, VOCABULARY_ID, vocabulary))
    failures.extend(
        tactic_term_failures(CATALOG_RELATIVE_PATH, VOCABULARY_ID, vocabulary, _source_tactics(source), "ATLAS")
    )
    return failures


def _remote_url_failure(source: AtlasTacticsSourceModel, selected_url: str) -> str | None:
    if source.source_url != selected_url:
        return f"{SOURCE_RELATIVE_PATH}: {URL_MISMATCH}"
    return pinned_url_failure(
        selected_url,
        lambda url: url.netloc == "github.com" and url.path == _RELEASE_ASSET_PATH,
        f"{SOURCE_RELATIVE_PATH}: remote verification URL must stay pinned to the v2026.06 GitHub release asset",
    )


def _compare_snapshot(source: AtlasTacticsSourceModel, data: bytes) -> list[str]:
    failures: list[str] = []
    if sha256_digest(data) != source.source_digest:
        failures.append(f"{SOURCE_RELATIVE_PATH}: source_digest differs from the reviewed lock manifest")
    remote_tactics = _extract_atlas_tactics(yaml.safe_load(data))
    if remote_tactics != _source_tactics(source):
        failures.append(f"{SOURCE_RELATIVE_PATH}: tactic snapshot differs from pinned upstream ATLAS YAML")
    return failures


def _check_remote(
    source: AtlasTacticsSourceModel,
    *,
    local_input: Path | None = None,
) -> list[str]:
    from tools.maintained_client_acquisition import acquire_locked_bytes

    selection = select_snapshot(artifact_id=ARTIFACT_ID, version=SOURCE_VERSION, lock_name="ATLAS")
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
        help="Fetch the pinned upstream ATLAS YAML and verify digest plus tactic extraction.",
    )
    parser.add_argument("--local-input", type=Path, default=None, help=LOCAL_INPUT_HELP)
    args = parser.parse_args()
    require_verify_remote(parser, args, "--local-input")
    return args


def _failures(args: argparse.Namespace) -> list[str]:
    source = AtlasTacticsSourceModel.model_validate(_load_json(REPO_ROOT / SOURCE_RELATIVE_PATH))
    catalog = ControlledVocabularyCatalogModel.model_validate(_load_json(REPO_ROOT / CATALOG_RELATIVE_PATH))

    failures = _check_source_metadata(source)
    failures.extend(_check_catalog(catalog, source))
    if args.verify_remote:
        failures.extend(_check_remote(source, local_input=args.local_input))
    return failures


def main() -> int:
    args = parse_args()
    return run_snapshot_checker(
        "atlas-tactic-vocabulary",
        lambda: _failures(args),
        (
            OSError,
            UnicodeDecodeError,
            json.JSONDecodeError,
            yaml.YAMLError,
            ValidationError,
            InvalidInputError,
            OperationalError,
        ),
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
