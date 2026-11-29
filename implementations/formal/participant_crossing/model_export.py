"""Export mechanics that the single-operation and multi-operation model bundles share (ADR-123).

The model files keep their own transitions: the published profile names each
file as the source of its model. This module admits the profile, binds the
source identities to the executing checkout, checks that the abstract and
concrete models stay independent, validates each graph and resolves the
catalog revision. Each exporter keeps its own manifest format and limits.
"""

import ast
from pathlib import Path
from types import ModuleType

from pydantic import ValidationError
from raes_contracts.behavioral_authority_errors import BehavioralAuthorityUnsupportedError
from raes_contracts.behavioral_relation_profiles import BehavioralRelationProfileModel
from raes_contracts.behavioral_relations import load_behavioral_relation_catalog_revision
from raes_contracts.canonical import canonical_json_bytes, canonical_json_digest
from raes_contracts.digests import sha256_digest as digest
from raes_contracts.errors import EvidenceIntegrityError, InvalidInputError
from raes_contracts.json_ingress import parse_bounded_json_object

from .ingress import read_bytes

__all__ = (
    "admit_profile",
    "check_independence",
    "digest",
    "executing_source_digests",
    "json_line",
    "profile_catalog",
    "profile_manifest_fields",
    "read_sources",
    "validate_graph",
)

_MODULE_DIRECTORY = "implementations/formal/participant_crossing/"


def executing_source_digests(source_paths: tuple[str, ...]) -> dict[str, str]:
    """Return the digests of the Python sources in the checkout that executes this module.

    The CLI starts a fresh interpreter in this checkout. A caller may export a
    copied tree only when its Python sources match that executing checkout.
    """

    root = Path(__file__).resolve().parents[3]
    return {path: digest(read_bytes(root, path)) for path in source_paths if path.endswith(".py")}


def json_line(value: object) -> bytes:
    return canonical_json_bytes(value) + b"\n"


def admit_profile(
    profile_bytes: bytes, parameters_type: type[object], *, contract_message: str, parameters_message: str
) -> BehavioralRelationProfileModel:
    """Admit the profile bytes; refuse a profile whose parameters are not ``parameters_type``."""

    payload = parse_bounded_json_object(profile_bytes, max_bytes=256 * 1024, max_depth=32)
    try:
        profile = BehavioralRelationProfileModel.model_validate(payload)
    except ValidationError as exc:
        raise InvalidInputError(contract_message) from exc
    if not isinstance(profile.parameters, parameters_type):
        raise InvalidInputError(parameters_message)
    return profile


def read_sources(
    root: Path, source_paths: tuple[str, ...], executing: dict[str, str]
) -> tuple[dict[str, bytes], dict[str, str]]:
    """Read every source and its digest; refuse a Python source that differs from the executing one."""

    sources = {path: read_bytes(root, path) for path in source_paths}
    identities = {path: digest(content) for path, content in sources.items()}
    if any(identities[path] != expected for path, expected in executing.items()):
        raise EvidenceIntegrityError("executing source identity drift")
    return sources, identities


def check_independence(
    sources: dict[str, bytes],
    abstract: ModuleType,
    concrete: ModuleType,
    *,
    allowed_modules: frozenset[str],
    static_message: str,
) -> None:
    """Require two transition authorities with static, independent dependencies."""

    for module in (abstract, concrete):
        if module.successors.__module__ != module.__name__:
            raise InvalidInputError("models must use independent transition authorities")
        path = _MODULE_DIRECTORY + module.__name__.rsplit(".", 1)[1] + ".py"
        for node in ast.walk(ast.parse(sources[path])):
            _check_static_dependency(node, allowed_modules, static_message)
    if abstract.successors is concrete.successors or abstract.build is concrete.build:
        raise InvalidInputError("models must use independent transition authorities")


def _check_static_dependency(node: ast.AST, allowed_modules: frozenset[str], static_message: str) -> None:
    if isinstance(node, ast.Import) or isinstance(node, ast.ImportFrom) and node.module not in allowed_modules:
        raise InvalidInputError("models must use independent transition dependencies")
    if (
        isinstance(node, ast.Call)
        and isinstance(node.func, ast.Name)
        and node.func.id in {"eval", "exec", "__import__"}
    ):
        raise InvalidInputError(static_message)


def validate_graph(graph, module) -> None:
    """Require the complete reachable transition closure of the model from its initial state."""

    if not graph.states or graph.states[graph.initial] != module.INITIAL:
        raise InvalidInputError("invalid model initial state")
    index = {state: ordinal for ordinal, state in enumerate(graph.states)}
    if len(index) != len(graph.states):
        raise InvalidInputError("duplicate model states")
    expected = set()
    for ordinal, state in enumerate(graph.states):
        for label, target in module.successors(state):
            if target not in index:
                raise InvalidInputError("incomplete model transition closure")
            expected.add((ordinal, label, index[target]))
    if expected != set(graph.edges) or len(graph.edges) != len(expected):
        raise InvalidInputError("incomplete model transition closure")
    reachable = {graph.initial}
    while True:
        expanded = reachable | {target for source, _, target in graph.edges if source in reachable}
        if expanded == reachable:
            break
        reachable = expanded
    if len(reachable) != len(graph.states):
        raise InvalidInputError("unreachable model states")


def profile_catalog(taxonomy_revision: str):
    """Resolve the catalog revision that a crossing profile names."""
    try:
        return load_behavioral_relation_catalog_revision(taxonomy_revision)
    except BehavioralAuthorityUnsupportedError as exc:
        # A damaged packaged catalog is an OperationalError and propagates unchanged.
        raise InvalidInputError("crossing profile catalog revision does not resolve") from exc


def profile_manifest_fields(profile: BehavioralRelationProfileModel, profile_bytes: bytes) -> dict[str, object]:
    """Return the manifest fields that bind the profile, its catalog and its claim limits."""

    catalog = profile_catalog(profile.taxonomy_revision)
    return {
        "profile_id": profile.profile_id,
        "profile_revision": profile.profile_revision,
        "profile_digest": profile.canonical_digest,
        "profile_file_digest": digest(profile_bytes),
        "catalog_revision": profile.taxonomy_revision,
        "catalog_digest": canonical_json_digest(catalog.model_dump(mode="json")),
        "domain_counts": {key: len(values) for key, values in profile.parameters.domains.model_dump().items()},
        "complete_reachable_fixed_point": True,
        "equivalence_result": "not-established",
        "runtime_realization": "not-established",
        "limitations": list(profile.limitations),
        "explicit_non_claims": list(profile.explicit_non_claims),
    }
