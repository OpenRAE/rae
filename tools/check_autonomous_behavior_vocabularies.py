#!/usr/bin/env python3
"""Validate the ACT-611 autonomous behavior vocabulary source snapshots."""

from __future__ import annotations

if __spec__ is None:
    import direct_launch  # noqa: F401

import argparse
import json
import re
from pathlib import Path
from typing import TYPE_CHECKING

from pydantic import ValidationError
from raes_contracts.contracts import (
    ActivityStreamsActivityTypesSourceModel,
    FipaCommunicativeActsSourceModel,
)
from raes_contracts.digests import sha256_digest
from raes_contracts.errors import InvalidInputError, OperationalError
from raes_contracts.operational_logging import run_application

from tools import REPO_ROOT
from tools.vocabulary_snapshots import (
    URL_MISMATCH,
    citation_failures,
    field_failures,
    pinned_url_failure,
    require_verify_remote,
    run_snapshot_checker,
    select_snapshot,
    verify_snapshot,
)
from tools.vocabulary_snapshots import load_source_json as _load_json

if TYPE_CHECKING:
    from tools.tooling_policy_gate import LockedArtifactSelection

ACTIVITYSTREAMS_RELATIVE_PATH = "contracts/concept-authority/w3c-activitystreams-activity-types-source-v1.json"
ACTIVITYSTREAMS_AUTHORITY = "World Wide Web Consortium"
ACTIVITYSTREAMS_VERSION = "REC-activitystreams-vocabulary-20170523"
ACTIVITYSTREAMS_STATUS = "W3C Recommendation"
ACTIVITYSTREAMS_URL = "https://www.w3.org/TR/2017/REC-activitystreams-vocabulary-20170523/"
ACTIVITYSTREAMS_DIGEST = "sha256:1418443392160f4bb23dffb5727f5216d1f56d3430377dc67d364016521401db"
ACTIVITYSTREAMS_LATEST_URL = "https://www.w3.org/TR/activitystreams-vocabulary/"
ACTIVITYSTREAMS_CORE_URL = "https://www.w3.org/TR/2017/REC-activitystreams-core-20170523/"
ACTIVITYSTREAMS_LICENSE_URL = "https://www.w3.org/Consortium/Legal/2015/copyright-software-and-document"
ACTIVITYSTREAMS_LICENSE_NOTICE = (
    "Copyright © 2017 Activity Streams Working Group, IBM & SAP SE; W3C permissive document license applies."
)
ACTIVITYSTREAMS_ARTIFACT_ID = "w3c-activitystreams-activity-types-snapshot"
ACTIVITYSTREAMS_TYPES = (
    "Accept",
    "Add",
    "Announce",
    "Arrive",
    "Block",
    "Create",
    "Delete",
    "Dislike",
    "Flag",
    "Follow",
    "Ignore",
    "Invite",
    "Join",
    "Leave",
    "Like",
    "Listen",
    "Move",
    "Offer",
    "Question",
    "Reject",
    "Read",
    "Remove",
    "TentativeReject",
    "TentativeAccept",
    "Travel",
    "Undo",
    "Update",
    "View",
)

FIPA_RELATIVE_PATH = "contracts/concept-authority/fipa-communicative-acts-source-v1.json"
FIPA_AUTHORITY = "Foundation for Intelligent Physical Agents"
FIPA_VERSION = "SC00037J-2002-12-03"
FIPA_STATUS = "Standard"
FIPA_URL = "https://www.fipa.org/specs/fipa00037/SC00037J.html"
FIPA_ARTIFACT_URL = "https://www.fipa.org/specs/fipa00037/SC00037J.pdf"
FIPA_DIGEST = "sha256:90b3277247ef7e7f614ba4c0d58fb2b86aa53ff69036d27a731c09a26c605227"
FIPA_REPOSITORY_URL = "https://www.fipa.org/repository/aclspecs.html"
FIPA_LICENSE_NOTICE = (
    "Copyright © 1996-2002 Foundation for Intelligent Physical Agents. "
    "The specification notice grants no permission to use third-party intellectual property."
)
FIPA_ARTIFACT_ID = "fipa-communicative-acts-snapshot"
FIPA_ACTS = (
    "accept-proposal",
    "agree",
    "cancel",
    "cfp",
    "confirm",
    "disconfirm",
    "failure",
    "inform",
    "inform-if",
    "inform-ref",
    "not-understood",
    "propagate",
    "propose",
    "proxy",
    "query-if",
    "query-ref",
    "refuse",
    "reject-proposal",
    "request",
    "request-when",
    "request-whenever",
    "subscribe",
)


def _check_activitystreams_source(
    source: ActivityStreamsActivityTypesSourceModel,
) -> list[str]:
    prefix = f"{ACTIVITYSTREAMS_RELATIVE_PATH}: "
    expected = {
        "source_authority": ACTIVITYSTREAMS_AUTHORITY,
        "source_version": ACTIVITYSTREAMS_VERSION,
        "source_status": ACTIVITYSTREAMS_STATUS,
        "source_url": ACTIVITYSTREAMS_URL,
        "source_digest": ACTIVITYSTREAMS_DIGEST,
        "license_url": ACTIVITYSTREAMS_LICENSE_URL,
        "license_notice": ACTIVITYSTREAMS_LICENSE_NOTICE,
    }
    failures = field_failures(prefix, source.model_dump(), expected)
    failures.extend(
        citation_failures(
            prefix,
            source.citation_urls,
            (ACTIVITYSTREAMS_URL, ACTIVITYSTREAMS_LATEST_URL, ACTIVITYSTREAMS_CORE_URL, ACTIVITYSTREAMS_LICENSE_URL),
        )
    )
    actual_types = [term.type_name for term in source.activity_types]
    if actual_types != list(ACTIVITYSTREAMS_TYPES):
        failures.append(
            f"{ACTIVITYSTREAMS_RELATIVE_PATH}: activity type order/content differs from the dated Recommendation"
        )
    expected_ids = [f"https://www.w3.org/ns/activitystreams#{name}" for name in ACTIVITYSTREAMS_TYPES]
    if [term.concept_id for term in source.activity_types] != expected_ids:
        failures.append(f"{ACTIVITYSTREAMS_RELATIVE_PATH}: concept ids differ from the normative Activity type IRIs")
    return failures


def _check_fipa_source(source: FipaCommunicativeActsSourceModel) -> list[str]:
    prefix = f"{FIPA_RELATIVE_PATH}: "
    expected = {
        "source_authority": FIPA_AUTHORITY,
        "source_version": FIPA_VERSION,
        "source_status": FIPA_STATUS,
        "source_url": FIPA_URL,
        "source_artifact_url": FIPA_ARTIFACT_URL,
        "source_digest": FIPA_DIGEST,
        "license_url": FIPA_URL,
        "license_notice": FIPA_LICENSE_NOTICE,
    }
    failures = field_failures(prefix, source.model_dump(), expected)
    failures.extend(citation_failures(prefix, source.citation_urls, (FIPA_URL, FIPA_ARTIFACT_URL, FIPA_REPOSITORY_URL)))
    if [act.concept_id for act in source.communicative_acts] != list(FIPA_ACTS):
        failures.append(f"{FIPA_RELATIVE_PATH}: communicative act order/content differs from SC00037J")
    return failures


def _remote_host_failure(url: str, *, allowed_host: str, relative_path: str) -> str | None:
    return pinned_url_failure(
        url,
        lambda parsed: parsed.hostname == allowed_host,
        f"{relative_path}: remote verification URL must stay on the allowlisted official HTTPS host",
    )


def _extract_activitystreams_type_names(data: bytes) -> list[str]:
    document = data.decode("utf-8")
    start = document.index('<section id="activity-types"')
    list_start = document.index("<ul>", start)
    list_end = document.index("</ul>", list_start)
    source_list = document[list_start:list_end]
    return re.findall(r'data-link-type="dfn">([A-Za-z]+)</a>', source_list)


def _compare_activitystreams(source: ActivityStreamsActivityTypesSourceModel, data: bytes) -> list[str]:
    failures: list[str] = []
    if sha256_digest(data) != source.source_digest:
        failures.append(f"{ACTIVITYSTREAMS_RELATIVE_PATH}: retrieved Recommendation bytes differ from source_digest")
    if _extract_activitystreams_type_names(data) != list(ACTIVITYSTREAMS_TYPES):
        failures.append(f"{ACTIVITYSTREAMS_RELATIVE_PATH}: retrieved Activity type order/content differs from snapshot")
    return failures


def _compare_fipa(source: FipaCommunicativeActsSourceModel, data: bytes) -> list[str]:
    if sha256_digest(data) != source.source_digest:
        return [f"{FIPA_RELATIVE_PATH}: retrieved specification artifact bytes differ from source_digest"]
    return []


def _check_activitystreams_remote(
    source: ActivityStreamsActivityTypesSourceModel,
    selection: LockedArtifactSelection,
    *,
    local_input: Path | None = None,
) -> list[str]:
    from tools.maintained_client_acquisition import acquire_locked_bytes

    selected_url = selection.source_urls[0]
    return verify_snapshot(
        selection,
        source_path=ACTIVITYSTREAMS_RELATIVE_PATH,
        artifact_id=ACTIVITYSTREAMS_ARTIFACT_ID,
        url_failure=(
            f"{ACTIVITYSTREAMS_RELATIVE_PATH}: {URL_MISMATCH}"
            if source.source_url != selected_url
            else _remote_host_failure(
                selected_url, allowed_host="www.w3.org", relative_path=ACTIVITYSTREAMS_RELATIVE_PATH
            )
        ),
        acquire=acquire_locked_bytes,
        compare=lambda data: _compare_activitystreams(source, data),
        local_input=local_input,
    )


def _check_fipa_remote(
    source: FipaCommunicativeActsSourceModel,
    selection: LockedArtifactSelection,
    *,
    local_input: Path | None = None,
) -> list[str]:
    from tools.maintained_client_acquisition import acquire_locked_bytes

    selected_url = selection.source_urls[0]
    return verify_snapshot(
        selection,
        source_path=FIPA_RELATIVE_PATH,
        artifact_id=FIPA_ARTIFACT_ID,
        url_failure=(
            f"{FIPA_RELATIVE_PATH}: source artifact URL differs from the reviewed lock selection"
            if source.source_artifact_url != selected_url
            else _remote_host_failure(selected_url, allowed_host="www.fipa.org", relative_path=FIPA_RELATIVE_PATH)
        ),
        acquire=acquire_locked_bytes,
        compare=lambda data: _compare_fipa(source, data),
        local_input=local_input,
    )


def _check_remote(
    activitystreams: ActivityStreamsActivityTypesSourceModel,
    fipa: FipaCommunicativeActsSourceModel,
    *,
    activitystreams_local_input: Path | None = None,
    fipa_local_input: Path | None = None,
) -> list[str]:
    # Both lock selections are admitted before any source is checked.
    activitystreams_selection = select_snapshot(
        artifact_id=ACTIVITYSTREAMS_ARTIFACT_ID, version=ACTIVITYSTREAMS_VERSION, lock_name="ActivityStreams"
    )
    fipa_selection = select_snapshot(artifact_id=FIPA_ARTIFACT_ID, version=FIPA_VERSION, lock_name="FIPA")
    activitystreams_failures = _check_activitystreams_remote(
        activitystreams,
        activitystreams_selection,
        local_input=activitystreams_local_input,
    )
    if activitystreams_failures:
        return activitystreams_failures
    return _check_fipa_remote(fipa, fipa_selection, local_input=fipa_local_input)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--verify-remote",
        action="store_true",
        help="Fetch the two allowlisted official sources and verify their exact bytes and identifier sets.",
    )
    parser.add_argument(
        "--activitystreams-local-input",
        type=Path,
        default=None,
        help="Admit an approved local ActivityStreams raw object instead of a network transfer (no fallback).",
    )
    parser.add_argument(
        "--fipa-local-input",
        type=Path,
        default=None,
        help="Admit an approved local FIPA raw object instead of a network transfer (no fallback).",
    )
    args = parser.parse_args()
    require_verify_remote(parser, args, "--activitystreams-local-input", "--fipa-local-input")
    return args


def _failures(args: argparse.Namespace) -> list[str]:
    activitystreams = ActivityStreamsActivityTypesSourceModel.model_validate(
        _load_json(REPO_ROOT / ACTIVITYSTREAMS_RELATIVE_PATH)
    )
    fipa = FipaCommunicativeActsSourceModel.model_validate(_load_json(REPO_ROOT / FIPA_RELATIVE_PATH))
    failures = _check_activitystreams_source(activitystreams)
    failures.extend(_check_fipa_source(fipa))
    if args.verify_remote:
        failures.extend(
            _check_remote(
                activitystreams,
                fipa,
                activitystreams_local_input=args.activitystreams_local_input,
                fipa_local_input=args.fipa_local_input,
            )
        )
    return failures


def main() -> int:
    args = parse_args()
    return run_snapshot_checker(
        "autonomous-behavior-vocabularies",
        lambda: _failures(args),
        (OSError, UnicodeDecodeError, json.JSONDecodeError, ValidationError, InvalidInputError, OperationalError),
    )


if __name__ == "__main__":
    raise SystemExit(run_application(main))
