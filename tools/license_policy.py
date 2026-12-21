"""Pinned permissive grants, recursive SPDX choices and consumer reachability."""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path

from packaging.licenses import InvalidLicenseExpression, canonicalize_license_expression
from packaging.utils import canonicalize_name
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError
from raes_contracts.json_serialization import sorted_json_text

from tools.license_grants import (
    OPTION_EXT_NOTICE_PATH as OPTION_EXT_NOTICE_PATH,
)
from tools.license_grants import (
    OPTION_EXT_NOTICE_SHA256 as OPTION_EXT_NOTICE_SHA256,
)
from tools.license_grants import (
    SNAPSHOT_PATH as SNAPSHOT_PATH,
)
from tools.license_grants import (
    TEMPORAL_MANIFEST_PATH as TEMPORAL_MANIFEST_PATH,
)
from tools.license_grants import (
    WEBPKI_NOTICE_PATH as WEBPKI_NOTICE_PATH,
)
from tools.license_grants import (
    WEBPKI_NOTICE_SHA256 as WEBPKI_NOTICE_SHA256,
)
from tools.license_grants import (
    AuthorizedException as AuthorizedException,
)
from tools.license_grants import (
    Expression as Expression,
)
from tools.license_grants import (
    Policy as Policy,
)
from tools.license_grants import (
    component_grants as component_grants,
)
from tools.license_grants import (
    data_grant_failures as data_grant_failures,
)
from tools.license_grants import (
    exception_failures as exception_failures,
)
from tools.license_grants import (
    license_failure as license_failure,
)
from tools.license_grants import (
    native_manifest_matches as native_manifest_matches,
)
from tools.license_grants import (
    parse_expression as parse_expression,
)
from tools.license_grants import (
    read_policy as read_policy,
)
from tools.license_grants import (
    selected_grants as selected_grants,
)
from tools.license_grants import (
    validate_build_grant as validate_build_grant,
)
from tools.license_inventory import (
    Component,
    Inventory,
    Observed,
    source_digest,
)
from tools.policy.common import PolicyFailure
from tools.release_evidence_sbom import ReconciledClosure
from tools.tooling_artifact_policy_common import (
    is_regular_repo_file,
)

__all__ = [
    "OPTION_EXT_NOTICE_PATH",
    "OPTION_EXT_NOTICE_SHA256",
    "SNAPSHOT_PATH",
    "TEMPORAL_MANIFEST_PATH",
    "WEBPKI_NOTICE_PATH",
    "WEBPKI_NOTICE_SHA256",
    "AuthorizedException",
    "Decision",
    "Evaluation",
    "Expression",
    "Policy",
    "component_grants",
    "data_grant_failures",
    "evaluate_licenses",
    "exception_failures",
    "license_failure",
    "native_manifest_matches",
    "parse_expression",
    "read_policy",
    "selected_grants",
    "validate_build_grant",
]

_GRANT = "grant"
_COMPONENT_ID = "component_id"
_THIRD_PARTY_NOTICES_MD = "THIRD_PARTY_NOTICES.md"
_VERSION = "version"
_TARGET = "target"
_ARTIFACT = "artifact"
_NATIVE_PROVENANCE = "native-provenance"
_INVENTORY = "inventory"
_TOOL_LEAKAGE = "tool-leakage"


@dataclass(frozen=True)
class Decision:
    profile: str
    configuration: str
    component_id: str
    grants: tuple[str, ...]


@dataclass(frozen=True)
class Evaluation:
    decisions: tuple[Decision, ...]
    failures: tuple[PolicyFailure, ...]

    def as_json(self) -> str:
        """Return deterministic, value-free policy evidence."""
        return sorted_json_text(
            {
                "decisions": [
                    {
                        "profile": d.profile,
                        "configuration": d.configuration,
                        _COMPONENT_ID: d.component_id,
                        "grants": list(d.grants),
                    }
                    for d in self.decisions
                ],
                "failures": [{"rule_id": f.rule_id, "path": f.path} for f in self.failures],
            }
        )


def _build_grant_failures(policy: Policy, inventory: Inventory, profile: str | None) -> set[PolicyFailure]:
    """Reconcile actual build requirements and locked build inputs to approved grants."""
    import tomllib

    from packaging.requirements import Requirement

    project_path = inventory.repo_root / "implementations/python/pyproject.toml"
    if not project_path.is_file() or not any(
        path == "implementations/python/pyproject.toml" for path, _, _ in inventory.files
    ):
        return set()
    project = tomllib.loads(project_path.read_text())
    requirements = [Requirement(r) for r in project["build-system"]["requires"]]
    targets = [profile] if profile else list(inventory.profiles)
    from tools.generate_python_closures import reviewed_python_full_version
    from tools.generate_python_closures_locks import locked_closure, target_environment
    from tools.python_closure_profiles import load_python_closure_profile

    lock = tomllib.loads((inventory.repo_root / "implementations/tooling/python/uv.lock").read_text())
    inputs = {(canonicalize_name(r.name), str(r.specifier)) for r in requirements}
    for target in targets:
        selected_profile = load_python_closure_profile(inventory.repo_root, target)
        markers = target_environment(
            selected_profile.python_version,
            selected_profile.platform,
            full_version=reviewed_python_full_version(selected_profile.python_version, repo_root=inventory.repo_root),
        )
        for item in locked_closure(
            lock,
            markers,
            root_name="raes-development-tools",
            include_root_optional=False,
            initial_dependencies=[{"name": canonicalize_name(r.name), "extra": sorted(r.extras)} for r in requirements],
        ):
            inputs.add((canonicalize_name(item["name"]), "==" + item[_VERSION]))
    failures = _build_input_failures(policy, inventory, inputs)
    return failures


def evaluate_licenses(
    policy: Policy,
    inventory: Inventory,
    observed: Observed | ReconciledClosure | None = None,
    *,
    profile: str | None = None,
    configuration: str | None = None,
) -> Evaluation:
    """Evaluate every reachable consumer, including embedded and tool-origin code."""
    failures: set[PolicyFailure] = set()
    decisions = []
    records = {record.component_id: record for record in inventory.components}
    failures.update(_binding_failures(policy, inventory, profile, configuration))
    failures.update(_build_grant_failures(policy, inventory, profile))

    locked_native = _locked_native_names(inventory, profile, failures)
    decisions, reached = _evaluate_graph(policy, inventory, observed, profile, configuration, locked_native, failures)

    failures.update(_inventory_evidence_failures(policy, inventory, observed))
    for path, digest, owner in inventory.files:
        if not is_regular_repo_file(inventory.repo_root, path) or source_digest(inventory.repo_root, path) != digest:
            failures.add(license_failure("source-digest", owner))
    if isinstance(observed, ReconciledClosure):
        from tools.license_runtime import runtime_graph_failures

        failures.update(runtime_graph_failures(inventory, observed, profile, configuration))
    elif observed is not None:
        failures.update(_artifact_failures(policy, inventory, observed, reached, records, profile, configuration))
    # Canonical ordering makes edge order and cyclic walks immaterial to results.
    return Evaluation(
        tuple(sorted(decisions, key=lambda d: (d.profile, d.configuration, d.component_id))),
        tuple(sorted(failures, key=lambda f: (f.path or "", f.rule_id))),
    )


_failure = license_failure

_native_manifest_matches = native_manifest_matches


def _build_input_failures(policy: Policy, inventory: Inventory, inputs: set[tuple[str, str]]) -> set[PolicyFailure]:
    failures = set()
    from packaging.requirements import Requirement

    for name, specifier in inputs:
        requirement = Requirement(name + specifier)
        candidates = [
            c
            for c in inventory.components
            if canonicalize_name(c.name.removeprefix("tooling-python/")) == name and c.version in requirement.specifier
        ]
        if not candidates:
            failures.add(license_failure("tool-build-grant", name))
        for record in candidates:
            try:
                validate_build_grant(policy, record)
            except (InvalidInputError, InvalidLicenseExpression):
                failures.add(license_failure("tool-build-grant", record.component_id))
    return failures


def _inventory_evidence_failures(
    policy: Policy, inventory: Inventory, observed: Observed | ReconciledClosure | None
) -> set[PolicyFailure]:

    failures = set()
    for record in inventory.components:
        failures.update(_supplier_evidence_failures(policy, inventory, record))
        for evidence in (*record.notices, *record.provenance):
            if (
                not is_regular_repo_file(inventory.repo_root, evidence.path)
                or sha256_hex((inventory.repo_root / evidence.path).read_bytes()) != evidence.sha256
            ):
                failures.add(license_failure("evidence-digest", record.component_id))
        failures.update(_tool_evidence_failures(record, inventory, observed))
    return failures


def _artifact_failures(
    policy: Policy,
    inventory: Inventory,
    observed: Observed,
    reached: set[str],
    records: dict[str, Component],
    profile: str | None,
    configuration: str | None,
) -> set[PolicyFailure]:
    failures = set()
    expected = {(path, digest) for path, digest, _ in inventory.files}
    if set(observed.files) != expected:
        failures.add(license_failure("file-reconciliation", _ARTIFACT))
    consumer_records = [records[identity] for identity in reached if records[identity].kind == "software"]
    expected_components = {(record.name.lower().replace("_", "-"), record.version) for record in consumer_records}
    if {(c.name.lower().replace("_", "-"), c.version) for c in observed.components} != expected_components:
        failures.add(license_failure("component-reconciliation", _ARTIFACT))
    failures.update(
        _artifact_component_failures(inventory, observed, consumer_records, records, profile, configuration)
    )
    failures.update(_artifact_notice_failures(inventory, observed, records))
    failures.update(_artifact_exception_failures(policy, inventory, observed, reached))
    return failures


def _reachable_record_decision(
    policy: Policy,
    inventory: Inventory,
    observed: Observed | ReconciledClosure | None,
    record: Component,
    target: str,
    config: str,
    locked_native: dict[str, set[str]],
) -> tuple[Decision, set[PolicyFailure]]:
    failures = set()
    identity = record.component_id
    exception = next(
        (e for e in policy.authorized_exceptions if e.component_id == identity),
        None,
    )
    if exception is not None:
        exception_results = exception_failures(exception, record, inventory, config, target)
        failures.update(exception_results)
        grants = set() if exception_results else {exception.expression}
    elif record.kind == "data":
        failures.update(data_grant_failures(record))
        grants = set()
    else:
        try:
            grants = component_grants(policy, record)
        except InvalidInputError:
            failures.add(license_failure(_GRANT, identity))
            grants = set()
        if not record.notices:
            failures.add(license_failure("notice", identity))
    failures.update(_reachable_native_failures(policy, inventory, observed, record, target, config, locked_native))
    return Decision(target, config, identity, tuple(sorted(grants))), failures


def _locked_native_names(
    inventory: Inventory, profile: str | None, failures: set[PolicyFailure]
) -> dict[str, set[str]]:
    from tools.license_runtime import locked_platform_dependencies

    locked_native = {}
    for target in inventory.profiles:
        if profile is not None and target != profile:
            continue
        try:
            locked_native[target] = locked_platform_dependencies(inventory, target)
        except (InvalidInputError, OSError):
            failures.add(license_failure(_NATIVE_PROVENANCE, _INVENTORY))
            locked_native[target] = set()
    return locked_native


def _evaluate_graph(
    policy: Policy,
    inventory: Inventory,
    observed: Observed | ReconciledClosure | None,
    profile: str | None,
    configuration: str | None,
    locked_native: dict[str, set[str]],
    failures: set[PolicyFailure],
) -> tuple[list[Decision], set[str]]:
    records = {record.component_id: record for record in inventory.components}
    decisions = []
    reached: set[str] = set()
    for target, config, roots in inventory.roots:
        if _target_excluded(target, config, profile, configuration):
            continue
        pending, visited = list(roots), set()
        while pending:
            identity = pending.pop()
            if identity in visited:
                continue
            visited.add(identity)
            record = records.get(identity)
            if record is None:
                failures.add(license_failure("graph", identity))
                continue
            reached.add(identity)
            pending.extend(record.native_inputs)
            _extend_runtime_children(inventory, identity, target, config, pending)
            decision, record_failures = _reachable_record_decision(
                policy, inventory, observed, record, target, config, locked_native
            )
            failures.update(record_failures)
            decisions.append(decision)
    return decisions, reached


def _tool_evidence_failures(
    record: Component, inventory: Inventory, observed: Observed | ReconciledClosure | None
) -> set[PolicyFailure]:
    failures = set()
    if record.scope == "tool" and (record.outputs or not record.execution_boundary):
        failures.add(license_failure("tool-boundary", record.component_id))
    if record.scope == "tool":
        try:
            canonicalize_license_expression(record.expression)
            selected_grants(
                parse_expression(record.expression),
                parse_expression(record.selected),
            )
        except (InvalidInputError, InvalidLicenseExpression):
            failures.add(license_failure("tool-grant-evidence", record.component_id))
        if _tool_leaks(record, inventory, observed):
            failures.add(license_failure(_TOOL_LEAKAGE, record.component_id))
    return failures


def _supplier_evidence_failures(policy: Policy, inventory: Inventory, record: Component) -> set[PolicyFailure]:
    failures = set()
    from tools.license_runtime import reviewed_legal_evidence, supplier_grant_matches

    if record.scope == "consumer" and any(e.kind == "supplier-metadata" for e in record.provenance):
        try:
            if not supplier_grant_matches(policy, inventory, record):
                failures.add(license_failure("supplier-mismatch", record.component_id))
            reviewed_legal_evidence(inventory, record, policy)
        except (InvalidInputError, OSError, ValueError):
            failures.add(license_failure("supplier-legal-evidence", record.component_id))
    return failures


def _artifact_exception_failures(
    policy: Policy, inventory: Inventory, observed: Observed, reached: set[str]
) -> set[PolicyFailure]:
    failures = set()
    for exception in policy.authorized_exceptions:
        if exception.component_id not in reached:
            continue
        shipped_notices = [digest for path, digest in observed.notices if Path(path).name == _THIRD_PARTY_NOTICES_MD]
        if (
            not is_regular_repo_file(inventory.repo_root, _THIRD_PARTY_NOTICES_MD)
            or not shipped_notices
            or any(
                digest != sha256_hex((inventory.repo_root / _THIRD_PARTY_NOTICES_MD).read_bytes())
                for digest in shipped_notices
            )
        ):
            failures.add(license_failure("exception-notice", exception.component_id))
    return failures


def _artifact_component_failures(
    inventory: Inventory,
    observed: Observed,
    consumer_records: list[Component],
    records: dict[str, Component],
    profile: str | None,
    configuration: str | None,
) -> set[PolicyFailure]:
    failures = set()
    for component in observed.components:
        candidates = [
            r
            for r in consumer_records
            if r.name.lower().replace("_", "-") == component.name.lower().replace("_", "-")
            and r.version == component.version
        ]
        if len(candidates) != 1 or candidates[0].expression != component.expression:
            failures.add(license_failure("metadata", _ARTIFACT))
        else:
            expected_edges = _expected_component_edges(inventory, records, candidates, profile, configuration)
            if set(component.dependencies) != expected_edges:
                failures.add(license_failure("edge-reconciliation", _ARTIFACT))
    return failures


def _expected_component_edges(
    inventory: Inventory,
    records: dict[str, Component],
    candidates: list[Component],
    profile: str | None,
    configuration: str | None,
) -> set[str]:
    expected_edges = {
        records[e.child].name
        for e in inventory.edges
        if e.parent == candidates[0].component_id
        and (profile is None or e.profile == profile)
        and (configuration is None or e.configuration == configuration)
    }
    return expected_edges


def _reachable_native_failures(
    policy: Policy,
    inventory: Inventory,
    observed: Observed | ReconciledClosure | None,
    record: Component,
    target: str,
    config: str,
    locked_native: dict[str, set[str]],
) -> set[PolicyFailure]:
    failures = set()
    identity = record.component_id
    requires_native = canonicalize_name(record.name) in locked_native[target]
    if requires_native and not record.native:
        failures.add(license_failure(_NATIVE_PROVENANCE, identity))
    if (record.native or requires_native) and (
        not record.native_inputs
        or record.component_id in record.native_inputs
        or not native_manifest_matches(policy, record, inventory, target, config, observed)
    ):
        failures.add(license_failure(_NATIVE_PROVENANCE, identity))
    if record.scope == "tool":
        failures.add(license_failure(_TOOL_LEAKAGE, identity))
    return failures


def _target_excluded(target: str, config: str, profile: str | None, configuration: str | None) -> bool:
    return profile is not None and target != profile or configuration is not None and config != configuration


def _extend_runtime_children(inventory: Inventory, identity: str, target: str, config: str, pending: list[str]) -> None:
    pending.extend(
        edge.child
        for edge in inventory.edges
        if edge.parent == identity and edge.profile == target and edge.configuration == config
    )


def _binding_failures(
    policy: Policy, inventory: Inventory, profile: str | None, configuration: str | None
) -> set[PolicyFailure]:
    failures = set()
    if inventory.policy_sha256 and inventory.policy_sha256 != policy.sha256:
        failures.add(license_failure("policy-binding", _INVENTORY))
    if (
        profile is not None
        and profile not in inventory.profiles
        or configuration is not None
        and configuration not in inventory.configurations
    ):
        failures.add(license_failure(_TARGET, _INVENTORY))
    return failures


def _artifact_notice_failures(
    inventory: Inventory, observed: Observed, records: dict[str, Component]
) -> set[PolicyFailure]:
    failures = set()
    for path, _digest, owner in inventory.files:
        if records[owner].scope == "tool":
            failures.add(license_failure(_TOOL_LEAKAGE, owner))
        if path.lower().endswith("sc00037j.pdf"):
            failures.add(license_failure("excluded-pdf", owner))
    # Required distribution notices must exist in the observed bytes.
    for name in ("LICENSE", _THIRD_PARTY_NOTICES_MD):
        if not any(Path(path).name == name for path, _ in observed.notices):
            failures.add(license_failure("artifact-notice", name))
    return failures


def _tool_leaks(record: Component, inventory: Inventory, observed: Observed | ReconciledClosure | None) -> bool:
    consumer_paths = {path for path, _, _ in inventory.files}
    if isinstance(observed, Observed):
        consumer_paths.update(path for path, _ in observed.files)
    return bool(
        any(
            path == output or path.startswith(output.rstrip("/") + "/")
            for path in consumer_paths
            for output in (*record.outputs, *record.paths)
        )
    )
