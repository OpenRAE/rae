"""Offline, reproducible model bundles; no equivalence result is produced."""

from dataclasses import asdict
from pathlib import Path

from raes_contracts.behavioral_relation_profiles import ParticipantCrossingParametersModel
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.errors import InvalidInputError

from . import abstract, concrete
from .aut import parse_aut as parse_aut
from .aut import render_aut
from .ingress import MAX_BYTES, read_bytes
from .model_export import (
    admit_profile,
    check_independence,
    digest,
    executing_source_digests,
    json_line,
    profile_manifest_fields,
    read_sources,
    validate_graph,
)

PROFILE_PATH = "contracts/profiles/behavioral-relation/participant-crossing-dpbb-finite-v1.json"
_PACKAGE = "implementations/python/packages/"
SOURCE_PATHS = (
    "implementations/formal/participant_crossing/__init__.py",
    "implementations/formal/participant_crossing/__main__.py",
    "implementations/formal/participant_crossing/abstract.py",
    "implementations/formal/participant_crossing/concrete.py",
    "implementations/formal/participant_crossing/graph.py",
    "implementations/formal/participant_crossing/aut.py",
    "implementations/formal/participant_crossing/ingress.py",
    "implementations/formal/participant_crossing/export.py",
    "implementations/formal/participant_crossing/model_export.py",
    _PACKAGE + "raes_contracts/_participant_crossing_profile.py",
    _PACKAGE + "raes_contracts/behavioral_relation_profiles.py",
    _PACKAGE + "raes_contracts/canonical.py",
    _PACKAGE + "raes_contracts/_canonical.py",
    _PACKAGE + "raes_contracts/json_ingress.py",
    _PACKAGE + "raes_contracts/contracts/participant_crossing.py",
    _PACKAGE + "raes_contracts/contracts/participant_crossing_validation.py",
    _PACKAGE + "raes_runtime/participant_crossing_policy.py",
    _PACKAGE + "raes_runtime/participant_crossing_mediation.py",
    _PACKAGE + "raes_runtime/participant_crossing_records.py",
    _PACKAGE + "raes_runtime/participant_crossing_commit.py",
    _PACKAGE + "raes_runtime/participant_crossing_boundary.py",
    _PACKAGE + "raes_runtime/participant_crossing_egress.py",
    _PACKAGE + "raes_runtime/participant_crossing_state_cut.py",
    _PACKAGE + "raes_runtime/control_plane_store.py",
    "specs/formal/participant-semantics/participant-crossing-models.md",
    "specs/formal/participant-semantics/information-flow-control.md",
    "implementations/python/uv.lock",
)
# Construction reads and stability-checks SOURCE_PATHS. The manifest binds only
# the sources that define both graphs; replay detects any other effect on bytes.
SUBJECT_SOURCE_PATHS = (
    "implementations/formal/participant_crossing/abstract.py",
    "implementations/formal/participant_crossing/concrete.py",
    "implementations/formal/participant_crossing/graph.py",
    "implementations/formal/participant_crossing/aut.py",
    "implementations/formal/participant_crossing/export.py",
    "implementations/formal/participant_crossing/model_export.py",
    "specs/formal/participant-semantics/participant-crossing-models.md",
    "specs/formal/participant-semantics/information-flow-control.md",
)


_EXECUTING_SOURCE_DIGESTS = executing_source_digests(SOURCE_PATHS)
_MODEL_IMPORTS = frozenset({"collections", "dataclasses", "raes_contracts.behavioral_relation_profiles", "graph"})


def build_bundle(root: Path) -> dict[str, bytes]:
    profile_bytes = read_bytes(root, PROFILE_PATH)
    profile = admit_profile(
        profile_bytes,
        ParticipantCrossingParametersModel,
        contract_message="crossing profile does not satisfy its contract",
        parameters_message="expected crossing profile",
    )
    sources, identities = read_sources(root, SOURCE_PATHS, _EXECUTING_SOURCE_DIGESTS)
    check_independence(
        sources,
        abstract,
        concrete,
        allowed_modules=_MODEL_IMPORTS,
        static_message="models must use independent static transition dependencies",
    )
    result = {}
    counts = {}
    for name, module in (("abstract", abstract), ("concrete", concrete)):
        graph = module.build()
        validate_graph(graph, module)
        result[f"{name}.aut"] = render_aut(graph)
        result[f"{name}.json"] = json_line(
            {
                "initial": graph.initial,
                "states": [asdict(state) for state in graph.states],
                "semantic_edges": [list(edge) for edge in graph.edges],
            }
        )
        counts[name] = {
            "states": len(graph.states),
            "transitions": len(graph.edges),
            "initial_states": 1,
            "initial_state": asdict(graph.states[graph.initial]),
            "reachable_phases": sorted({state.phase for state in graph.states}),
        }
    subject = {path: identities[path] for path in SUBJECT_SOURCE_PATHS}
    manifest = {
        **profile_manifest_fields(profile, profile_bytes),
        "schema": "participant-crossing-model-bundle/v2",
        "projection": "participant-crossing-projection@rev1",
        "source_revision": canonical_json_digest(subject),
        "source_digests": subject,
        "models": counts,
        "artifact_digests": {key: digest(value) for key, value in result.items()},
    }
    result["manifest.json"] = json_line(manifest)
    if any(len(content) > MAX_BYTES for content in result.values()):
        raise InvalidInputError("model bundle exceeds resource limit")
    return result


def check(root: Path) -> None:
    """Build and validate the model bundle from the current sources; nothing is committed (issue #1929)."""
    build_bundle(root)
