"""Whole-bundle validation joining protocol, corpus, snapshot, and analysis."""

from __future__ import annotations

from pathlib import Path

from tools.formal_semantic_validation._analysis import AnalysisContext, validate_analysis
from tools.formal_semantic_validation._corpus import validate_corpus
from tools.formal_semantic_validation._protocol import validate_protocol
from tools.formal_semantic_validation._shape import closed_object
from tools.formal_semantic_validation._snapshot import SnapshotScope, validate_snapshot
from tools.formal_semantic_validation._types import MANIFEST_KEYS, MANIFEST_PATH, JsonObject
from tools.policy.common import PolicyFailure


def validate_bundle(
    repo_root: Path,
    manifest: JsonObject,
    protocol: JsonObject,
    corpus: JsonObject,
    snapshot: JsonObject,
    analysis: JsonObject,
    *,
    replay_cases: bool = True,
) -> list[PolicyFailure]:
    failures: list[PolicyFailure] = []
    if not closed_object(
        manifest,
        MANIFEST_KEYS,
        rule_id="formal-validation-manifest-shape",
        label="manifest",
        failures=failures,
        path=MANIFEST_PATH,
    ):
        return failures
    protocol_path = str(manifest.get("protocol_path"))
    corpus_path = str(manifest.get("corpus_path"))
    snapshot_path = str(manifest.get("snapshot_path"))
    analysis_path = str(manifest.get("analysis_path"))
    validate_protocol(repo_root, protocol, failures, protocol_path)
    cases_by_id = validate_corpus(repo_root, protocol, corpus, failures, corpus_path)
    validate_snapshot(
        SnapshotScope(
            repo_root=repo_root,
            protocol=protocol,
            corpus=corpus,
            snapshot=snapshot,
            cases_by_id=cases_by_id,
        ),
        failures,
        snapshot_path,
        replay_cases=replay_cases,
    )
    validate_analysis(AnalysisContext(repo_root, analysis_path), protocol, corpus, snapshot, analysis, failures)
    return failures
