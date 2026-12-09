#!/usr/bin/env python3
"""Validate the ACT-610 defensive vocabulary against the pinned NIST CSF 2.0 Core."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import io
import json
import re
import zipfile
from pathlib import Path

from defusedxml import ElementTree
from pydantic import ValidationError
from raes_contracts.contracts import (
    ControlledVocabularyCatalogModel,
    NistCsfDefensiveCategorySourceModel,
)
from raes_contracts.digests import sha256_digest
from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.json_serialization import sorted_json_text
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
    verify_snapshot,
)
from tools.vocabulary_snapshots import load_source_json as _load_json

VOCABULARY_ID = "participant-defensive-behavior-activities"
CATALOG_RELATIVE_PATH = "contracts/concept-authority/controlled-vocabularies-v1.json"
SOURCE_RELATIVE_PATH = "contracts/concept-authority/nist-csf-defensive-categories-source-v1.json"
SOURCE_AUTHORITY = "NIST Cybersecurity Framework"
SOURCE_VERSION = "2.0"
SOURCE_URL = "https://csrc.nist.gov/extensions/nudp/services/json/csf/download?"
SOURCE_DIGEST = "sha256:014492980e87f8ce2c98d80ea040540392de96a08980c2f9901114ad4108b2c3"
PUBLICATION_URL = "https://www.nist.gov/publications/nist-cybersecurity-framework-csf-20"
PUBLICATION_DOI = "https://doi.org/10.6028/NIST.CSWP.29"
LICENSE_URL = "https://www.nist.gov/copyrights-disclaimers"
LICENSE_NOTICE = (
    "Adapted from NIST CSF 2.0. Except for material marked as copyrighted, NIST site information is public "
    "information that may be distributed or copied; appropriate source credit is requested."
)
_CATEGORY_TERM_IDS = {
    "DE.CM": "continuous-monitoring",
    "DE.AE": "adverse-event-analysis",
    "RS.MA": "incident-management",
    "RS.AN": "incident-analysis",
    "RS.CO": "incident-response-reporting-and-communication",
    "RS.MI": "incident-mitigation",
    "RC.RP": "incident-recovery-plan-execution",
    "RC.CO": "incident-recovery-communication",
}
_CATEGORY_RE = re.compile(r"^(.+) \(((?:DE|RS|RC)\.[A-Z]{2})\): (.+)$")
ARTIFACT_ID = "nist-csf-defensive-categories-snapshot"
_SPREADSHEET_NS = {"x": "http://schemas.openxmlformats.org/spreadsheetml/2006/main"}


def _canonical_digest(categories: list[dict[str, str]]) -> str:
    payload = sorted_json_text(categories).encode()
    return sha256_digest(payload)


def _xlsx_rows(data: bytes) -> list[dict[str, str]]:
    with zipfile.ZipFile(io.BytesIO(data)) as workbook:
        shared_root = ElementTree.fromstring(workbook.read("xl/sharedStrings.xml"))
        shared = [
            "".join(text.text or "" for text in item.findall(".//x:t", _SPREADSHEET_NS))
            for item in shared_root.findall("x:si", _SPREADSHEET_NS)
        ]
        sheet_root = ElementTree.fromstring(workbook.read("xl/worksheets/sheet2.xml"))

    rows: list[dict[str, str]] = []
    for row in sheet_root.findall(".//x:row", _SPREADSHEET_NS):
        values: dict[str, str] = {}
        for cell in row.findall("x:c", _SPREADSHEET_NS):
            coordinate = cell.get("r", "")
            value_node = cell.find("x:v", _SPREADSHEET_NS)
            value = "" if value_node is None else value_node.text or ""
            if cell.get("t") == "s" and value:
                value = shared[int(value)]
            if coordinate:
                values[coordinate[0]] = value
        rows.append(values)
    return rows


def _extract_defensive_categories(data: bytes) -> list[dict[str, str]]:
    function = ""
    categories: list[dict[str, str]] = []
    for row in _xlsx_rows(data):
        if row.get("A"):
            function = row["A"].split(" (", 1)[0].title()
        match = _CATEGORY_RE.fullmatch(row.get("B", ""))
        if match is None or match.group(2) not in _CATEGORY_TERM_IDS:
            continue
        categories.append(
            {
                "category_id": match.group(2),
                "term_id": _CATEGORY_TERM_IDS[match.group(2)],
                "title": match.group(1),
                "description": match.group(3),
                "function": function,
            }
        )
    return categories


def _source_categories(
    source: NistCsfDefensiveCategorySourceModel,
) -> list[dict[str, str]]:
    return [category.model_dump() for category in source.categories]


def _check_source_metadata(source: NistCsfDefensiveCategorySourceModel) -> list[str]:
    expected = {
        "source_authority": SOURCE_AUTHORITY,
        "source_version": SOURCE_VERSION,
        "source_url": SOURCE_URL,
        "source_digest": SOURCE_DIGEST,
        "license_url": LICENSE_URL,
        "license_notice": LICENSE_NOTICE,
    }
    failures = field_failures(f"{SOURCE_RELATIVE_PATH}: ", source.model_dump(), expected)
    failures.extend(
        citation_failures(
            f"{SOURCE_RELATIVE_PATH}: ",
            source.citation_urls,
            (SOURCE_URL, PUBLICATION_URL, PUBLICATION_DOI, LICENSE_URL),
        )
    )
    if _canonical_digest(_source_categories(source)) != source.source_digest:
        failures.append(f"{SOURCE_RELATIVE_PATH}: source_digest does not match the canonical category snapshot")
    return failures


def _check_catalog(
    catalog: ControlledVocabularyCatalogModel,
    source: NistCsfDefensiveCategorySourceModel,
) -> list[str]:
    failures: list[str] = []
    vocabulary = catalog.vocabularies.get(VOCABULARY_ID)
    if vocabulary is None:
        return [f"{CATALOG_RELATIVE_PATH}: missing vocabulary {VOCABULARY_ID!r}"]
    if vocabulary.source is None:
        failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID} must declare adapted NIST source metadata")
    else:
        expected_source = {
            "provenance": "adapted",
            "authority": SOURCE_AUTHORITY,
            "authority_version": SOURCE_VERSION,
            "source_artifact_ref": SOURCE_RELATIVE_PATH,
            "source_url": SOURCE_URL,
            "source_digest": SOURCE_DIGEST,
            "license_url": LICENSE_URL,
            "license_notice": LICENSE_NOTICE,
        }
        prefix = f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID}.source."
        failures.extend(field_failures(prefix, vocabulary.source.model_dump(), expected_source))
    failures.extend(closed_catalog_failures(CATALOG_RELATIVE_PATH, VOCABULARY_ID, vocabulary))

    expected_term_ids = [category.term_id for category in source.categories]
    if list(vocabulary.terms) != expected_term_ids:
        failures.append(f"{CATALOG_RELATIVE_PATH}: {VOCABULARY_ID} term order/content differs from NIST source")
    for category in source.categories:
        term = vocabulary.terms.get(category.term_id)
        if term is None:
            continue
        if term.title != category.title or term.source_id != category.category_id:
            failures.append(f"{CATALOG_RELATIVE_PATH}: {category.term_id} title or source_id differs from NIST source")
        if term.source_url != PUBLICATION_DOI:
            failures.append(f"{CATALOG_RELATIVE_PATH}: {category.term_id}.source_url must cite NIST CSWP 29")
    return failures


def _remote_url_failure(source: NistCsfDefensiveCategorySourceModel, selected_url: str) -> str | None:
    if source.source_url != selected_url:
        return f"{SOURCE_RELATIVE_PATH}: {URL_MISMATCH}"
    return pinned_url_failure(
        selected_url,
        lambda url: url.netloc == "csrc.nist.gov",
        f"{SOURCE_RELATIVE_PATH}: remote verification URL must stay on csrc.nist.gov HTTPS",
    )


def _compare_snapshot(source: NistCsfDefensiveCategorySourceModel, data: bytes) -> list[str]:
    categories = _extract_defensive_categories(data)
    failures: list[str] = []
    if categories != _source_categories(source):
        failures.append(f"{SOURCE_RELATIVE_PATH}: category snapshot differs from the current NIST CSF 2.0 Core export")
    if _canonical_digest(categories) != source.source_digest:
        failures.append(f"{SOURCE_RELATIVE_PATH}: canonical remote digest differs from source_digest")
    return failures


def _check_remote(
    source: NistCsfDefensiveCategorySourceModel,
    *,
    local_input: Path | None = None,
) -> list[str]:
    from tools.maintained_client_acquisition import acquire_locked_bytes

    selection = select_snapshot(artifact_id=ARTIFACT_ID, version=SOURCE_VERSION, lock_name="NIST CSF")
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
        help="Fetch the official NIST CSF 2.0 Core export and verify the canonical defensive-category snapshot.",
    )
    parser.add_argument("--local-input", type=Path, default=None, help=LOCAL_INPUT_HELP)
    args = parser.parse_args()
    require_verify_remote(parser, args, "--local-input")
    return args


def _failures(args: argparse.Namespace) -> list[str]:
    source = NistCsfDefensiveCategorySourceModel.model_validate(_load_json(REPO_ROOT / SOURCE_RELATIVE_PATH))
    catalog = ControlledVocabularyCatalogModel.model_validate(_load_json(REPO_ROOT / CATALOG_RELATIVE_PATH))
    failures = _check_source_metadata(source)
    failures.extend(_check_catalog(catalog, source))
    if args.verify_remote:
        failures.extend(_check_remote(source, local_input=args.local_input))
    return failures


def main() -> int:
    args = parse_args()
    return run_snapshot_checker(
        "nist-csf-defensive-vocabulary",
        lambda: _failures(args),
        (
            OSError,
            UnicodeDecodeError,
            json.JSONDecodeError,
            zipfile.BadZipFile,
            ElementTree.ParseError,
            ValidationError,
            InvalidInputError,
            OperationalError,
        ),
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
