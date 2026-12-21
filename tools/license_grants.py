"""Reviewed license grants, SPDX choices and native supplier verification."""

from __future__ import annotations

import base64
import csv
import fnmatch
import io
import re
from dataclasses import dataclass
from pathlib import Path

from packaging.licenses import canonicalize_license_expression
from packaging.utils import canonicalize_name, parse_wheel_filename
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError
from raes_contracts.json_serialization import sorted_json_text

from tools.license_inventory import (
    POLICY_PATH,
    Component,
    Inventory,
    Observed,
)
from tools.policy.common import PolicyFailure
from tools.release_evidence_sbom import ReconciledClosure
from tools.tooling_artifact_policy_common import (
    is_regular_repo_file,
    read_tooling_document,
    validate_tooling_record,
)

_GRANT = "grant"
_COMPONENT_ID = "component_id"
_THIRD_PARTY_NOTICES_MD = "THIRD_PARTY_NOTICES.md"
_SBOMS = "sboms"
_VERSION = "version"
_ATTRIBUTION = "attribution"
_RATINGS = "ratings"
_IDENTIFIERS = "identifiers"
_TARGET = "target"
_SHA256 = "sha256"
_INVALID_NATIVE_BINARY_OWNERSHIP = "invalid native binary ownership"
_NATIVE_INPUTS = "native_inputs"
_EXPRESSION = "expression"
_SELECTED = "selected"
_INVALID_SELECTED_NATIVE_MANIFEST = "invalid selected native manifest"
_FILENAME = "filename"


SNAPSHOT_PATH = "implementations/tooling/licenses/blueoak-v16.json"
OPTION_EXT_NOTICE_PATH = "implementations/tooling/licenses/notices/option-ext/NOTICE"
OPTION_EXT_NOTICE_SHA256 = "5458f438a0101b575928bae73f25c7f5824c58c0c60a7d6006b207b8d15d6faa"
WEBPKI_NOTICE_PATH = "implementations/tooling/licenses/notices/webpki-root-certs/NOTICE"
WEBPKI_NOTICE_SHA256 = "5735b4a1186da1a41fe4b00ae148198d3f9749570829e4f177fad5cc8b17f4cf"
TEMPORAL_MANIFEST_PATH = "implementations/tooling/licenses/native-builds/temporalio-1.38.0.json"


@dataclass(frozen=True)
class AuthorizedException:
    component_id: str
    name: str
    version: str
    parent_component_id: str
    allowed_configurations: tuple[str, ...]
    expression: str
    unmodified_required: bool
    expected_upstream_sha256: str
    source_url: str
    notice_required: bool
    authorization_ref: str


@dataclass(frozen=True)
class Policy:
    allowed: frozenset[str]
    aliases: tuple[tuple[str, str], ...]
    with_combinations: frozenset[str]
    prohibited: tuple[str, ...]
    sha256: str
    authorized_exceptions: tuple[AuthorizedException, ...] = ()


@dataclass(frozen=True)
class Expression:
    operator: str
    value: str = ""
    children: tuple[Expression, ...] = ()


def parse_expression(value: str) -> Expression:
    """Parse bounded SPDX expressions with WITH > AND > OR precedence."""
    if not value or len(value) > 8192:
        raise InvalidInputError("missing or oversized license expression")
    tokens = re.findall(r"[A-Za-z0-9][A-Za-z0-9.+:-]*|[()]", value)
    if "".join(tokens) != re.sub(r"\s+", "", value) or len(tokens) > 256:
        raise InvalidInputError("invalid license expression")
    parser = _ExpressionParser(tokens)
    result = parser.expression(0)
    if parser.position != len(tokens):
        raise InvalidInputError("unresolved license expression")
    return result


class _ExpressionParser:
    def __init__(self, tokens: list[str]) -> None:
        self.tokens = tokens
        self.position = 0

    def atom(self) -> Expression:
        if self.position >= len(self.tokens):
            raise InvalidInputError("incomplete license expression")
        operand = self.tokens[self.position]
        self.position += 1
        if operand == "(":
            result = self.expression(0)
            if self.position >= len(self.tokens) or self.tokens[self.position] != ")":
                raise InvalidInputError("unclosed license expression")
            self.position += 1
            return result
        if operand in {"OR", "AND", "WITH", ")"}:
            raise InvalidInputError("invalid license operand")
        result = Expression(_GRANT, operand)
        if self.position < len(self.tokens) and self.tokens[self.position] == "WITH":
            self.position += 1
            if self.position >= len(self.tokens) or self.tokens[self.position] in {
                "OR",
                "AND",
                "WITH",
                "(",
                ")",
            }:
                raise InvalidInputError("invalid license exception")
            result = Expression(_GRANT, f"{operand} WITH {self.tokens[self.position]}")
            self.position += 1
        return result

    def expression(self, level: int) -> Expression:
        if level == 2:
            return self.atom()
        operator = ("OR", "AND")[level]
        children = [self.expression(level + 1)]
        while self.position < len(self.tokens) and self.tokens[self.position] == operator:
            self.position += 1
            children.append(self.expression(level + 1))
        if len(children) == 1:
            return children[0]
        flattened = tuple(
            part for child in children for part in (child.children if child.operator == operator else (child,))
        )
        return Expression(operator, children=flattened)


def selected_grants(original: Expression, selected: Expression) -> set[str]:
    """Prove selected is one complete branch, retaining every AND obligation."""
    if original.operator == "OR":
        for branch in original.children:
            try:
                return selected_grants(branch, selected)
            except InvalidInputError:
                continue
        raise InvalidInputError("license OR choice does not select one branch")
    if original.operator == "AND":
        return _conjunctive_grants(original, selected)
    if original != selected:
        raise InvalidInputError("selected grant differs from original terms")
    return {original.value}


def read_policy(repo_root: Path, path: str = POLICY_PATH) -> Policy:
    """Validate the version-16 digest and the complete normalized identifier set."""
    data = read_tooling_document(repo_root, path)
    validate_tooling_record(repo_root, data, POLICY_PATH)
    snapshot = read_tooling_document(repo_root, SNAPSHOT_PATH)
    identifiers = _snapshot_identifiers(repo_root, snapshot, data)
    aliases = tuple((item["from"], item["to"]) for item in data["aliases"])
    if len(dict(aliases)) != len(aliases) or any(
        not (set(canonicalize_license_expression(target).replace("(", " ").replace(")", " ").split()) - {"AND", "OR"})
        <= set(identifiers)
        for _, target in aliases
    ):
        raise InvalidInputError("invalid reviewed license normalization")
    for alias in data["aliases"]:
        if (
            not is_regular_repo_file(repo_root, alias["evidence"])
            or sha256_hex((repo_root / alias["evidence"]).read_bytes()) != alias["evidence_sha256"]
        ):
            raise InvalidInputError("reviewed license normalization evidence drift")
    exceptions = tuple(
        AuthorizedException(**{**item, "allowed_configurations": tuple(item["allowed_configurations"])})
        for item in data["authorized_exceptions"]
    )
    return Policy(
        frozenset(identifiers),
        aliases,
        frozenset(data["allowed_with"]),
        tuple(data["prohibited_families"]),
        sha256_hex((repo_root / path).read_bytes()),
        exceptions,
    )


def license_failure(rule: str, component: str) -> PolicyFailure:
    # Never incorporate untrusted metadata or license text in operational errors.
    return PolicyFailure(
        f"license-{rule}",
        "consumer license evidence failed validation",
        component,
        waivable=False,
    )


def component_grants(policy: Policy, record: Component) -> set[str]:
    aliases = dict(policy.aliases)
    original = aliases.get(record.expression, record.expression)
    selected = aliases.get(record.selected, record.selected)
    grants = selected_grants(parse_expression(original), parse_expression(selected))
    for grant in grants:
        if any(fnmatch.fnmatchcase(grant.split(" WITH ")[0], pattern) for pattern in policy.prohibited):
            raise InvalidInputError("prohibited consumer grant")
        if grant not in policy.allowed and grant not in policy.with_combinations:
            raise InvalidInputError("unlisted consumer grant")
    if not grants <= set(record.obligations):
        raise InvalidInputError("unsatisfied license obligations")
    return grants


def _exception_supplier_matches(
    exception: AuthorizedException,
    record: Component,
    inventory: Inventory,
    profile: str,
) -> bool:
    """Check the containing version and actual supplier SBOM, not just inventory claims."""
    binding = _exception_manifest_path(exception, record, inventory, profile)
    if binding is None:
        return False
    parent, manifest_path, target, expected = binding
    try:
        manifest = read_tooling_document(inventory.repo_root, manifest_path)
        return _exception_manifest_identity(
            exception, record, parent, manifest, profile, target, expected
        ) and _exception_sboms_match(exception, manifest, expected)
    except (InvalidInputError, KeyError, TypeError, AttributeError):
        return False


def _exception_notice_matches(exception: AuthorizedException, record: Component, inventory: Inventory) -> bool:
    """Require the entire digest-pinned notice, including source availability, in both locations."""
    notice_path, notice_sha256 = (
        (WEBPKI_NOTICE_PATH, WEBPKI_NOTICE_SHA256)
        if exception.component_id == "native:temporalio:webpki-root-certs"
        else (OPTION_EXT_NOTICE_PATH, OPTION_EXT_NOTICE_SHA256)
    )
    if (
        record.source_url != exception.source_url
        or not any(
            e.path == notice_path and e.sha256 == notice_sha256 and e.kind == "supplier-license" for e in record.notices
        )
        or not is_regular_repo_file(inventory.repo_root, notice_path)
        or not is_regular_repo_file(inventory.repo_root, _THIRD_PARTY_NOTICES_MD)
    ):
        return False
    notice = (inventory.repo_root / notice_path).read_bytes()
    return (
        sha256_hex(notice) == notice_sha256 and notice in (inventory.repo_root / _THIRD_PARTY_NOTICES_MD).read_bytes()
    )


def exception_failures(
    exception: AuthorizedException,
    record: Component,
    inventory: Inventory,
    configuration: str,
    profile: str,
) -> set[PolicyFailure]:
    failures = set()
    if configuration not in exception.allowed_configurations:
        failures.add(license_failure("exception-configuration", record.component_id))
    failures.update(_exception_identity_failures(exception, record))
    if exception.unmodified_required and record.unmodified is not True:
        failures.add(license_failure("exception-modified", record.component_id))
    if not _exception_supplier_matches(exception, record, inventory, profile):
        failures.add(license_failure("exception-drift", record.component_id))
    if exception.notice_required and not _exception_notice_matches(exception, record, inventory):
        failures.add(license_failure("exception-notice", record.component_id))
    return failures


def _check_supplier_sboms(
    policy: Policy,
    manifest: dict[str, object],
    inventory: Inventory,
    profile: str,
    configuration: str,
) -> None:
    """Evaluate every supplier component, including explicit reviewed OR choices."""
    for sbom in manifest[_SBOMS]:
        seen = set()
        for component in sbom["document"]["components"]:
            identity = component.get("purl") or f"{component['name']}@{component[_VERSION]}"
            if identity in seen:
                raise InvalidInputError("duplicate supplier component")
            seen.add(identity)
            _check_supplier_component(policy, manifest, inventory, profile, configuration, component, identity)


def native_manifest_matches(
    policy: Policy,
    record: Component,
    inventory: Inventory,
    profile: str,
    configuration: str,
    observed: Observed | ReconciledClosure | None,
) -> bool:
    """Bind target wheel and binary evidence to the selected locked artifact."""
    match = re.fullmatch(
        r"public-(linux-x86_64-cp314|linux-arm64-cp314|macos-arm64-cp314)-all-extras",
        profile,
    )
    if match is None:
        return False
    target = match[1]
    try:
        manifest, artifact = _selected_native_manifest(inventory, record, target)
        _check_supplier_sboms(policy, manifest, inventory, profile, configuration)
        binaries = _native_binary_records(manifest)
        return _native_observation_matches(observed, record, artifact, binaries)
    except (
        InvalidInputError,
        OSError,
        KeyError,
        TypeError,
        ValueError,
        AttributeError,
        csv.Error,
    ):
        return False


def _conjunctive_grants(original: Expression, selected: Expression) -> set[str]:
    if selected.operator != "AND" or len(original.children) != len(selected.children):
        raise InvalidInputError("missing conjunctive license obligations")
    # A bipartite matching handles overlapping OR alternatives without
    # greedy choices or factorial enumeration of AND permutations.
    options = _grant_matching_options(original, selected)
    matched: dict[int, int] = {}

    for branch_index in range(len(original.children)):
        if not _assign_grant(branch_index, set(), len(selected.children), options, matched):
            raise InvalidInputError("invalid conjunctive license selection")
    return set().union(*(options[branch_index, choice_index] for choice_index, branch_index in matched.items()))


def _snapshot_identifiers(repo_root: Path, snapshot: dict[str, object], data: dict[str, object]) -> list[str]:
    if (
        set(snapshot) != {_VERSION, "source_uri", _ATTRIBUTION, _RATINGS}
        or not isinstance(snapshot[_RATINGS], list)
        or not isinstance(snapshot[_ATTRIBUTION], str)
        or not snapshot[_ATTRIBUTION]
    ):
        raise InvalidInputError("invalid Blue Oak snapshot shape")
    ratings = snapshot[_RATINGS]
    if len(ratings) != 5:
        raise InvalidInputError("invalid Blue Oak ratings")
    _validate_ratings(ratings)
    identifiers = [identifier for rating in snapshot[_RATINGS] for identifier in rating[_IDENTIFIERS]]
    _validate_snapshot_binding(repo_root, snapshot, data, identifiers)
    return identifiers


def _validate_ratings(ratings: list[dict[str, object]]) -> None:
    for rating, name in zip(ratings, ("Model", "Gold", "Silver", "Bronze", "Lead"), strict=True):
        if (
            not isinstance(rating, dict)
            or set(rating) != {"name", _IDENTIFIERS}
            or rating["name"] != name
            or not isinstance(rating[_IDENTIFIERS], list)
            or not rating[_IDENTIFIERS]
            or any(not isinstance(i, str) or not i for i in rating[_IDENTIFIERS])
        ):
            raise InvalidInputError("invalid Blue Oak rating identifiers")


def _exception_sboms_match(exception: AuthorizedException, manifest: dict[str, object], expected: str) -> bool:
    purl = f"pkg:cargo/{exception.name}@{exception.version}"
    for sbom in manifest[_SBOMS]:
        components = [
            c for c in sbom["document"]["components"] if c.get("name") == exception.name or c.get("purl") == purl
        ]
        if len(components) != 1:
            return False
        if not _exception_sbom_component_matches(exception, components[0], purl, expected):
            return False
    return True


def _exception_manifest_identity(
    exception: AuthorizedException,
    record: Component,
    parent: Component,
    manifest: dict[str, object],
    profile: str,
    target: str,
    expected: str,
) -> bool:
    if (
        manifest[_COMPONENT_ID] != parent.component_id
        or manifest[_VERSION] != parent.version
        or profile.startswith("public-")
        and manifest.get(_TARGET) != target
    ):
        return False
    if not _exception_native_identity(exception, record, manifest, expected):
        return False
    return bool(manifest[_SBOMS])


def _exception_manifest_path(
    exception: AuthorizedException, record: Component, inventory: Inventory, profile: str
) -> tuple[Component, str, str, str] | None:
    parent = _exception_parent(exception, record, inventory)
    if parent is None:
        return None
    expected = exception.expected_upstream_sha256
    target = profile.removeprefix("public-").removesuffix("-all-extras")
    manifest_path = TEMPORAL_MANIFEST_PATH
    if target in {"linux-arm64-cp314", "macos-arm64-cp314"}:
        manifest_path = str(Path(TEMPORAL_MANIFEST_PATH).parent / target / Path(TEMPORAL_MANIFEST_PATH).name)
    if not is_regular_repo_file(inventory.repo_root, manifest_path):
        return None
    binding = None
    if _manifest_provenance_matches(inventory, parent, record, manifest_path):
        binding = parent, manifest_path, target, expected
    return binding


def _check_supplier_component(
    policy: Policy,
    manifest: dict[str, object],
    inventory: Inventory,
    profile: str,
    configuration: str,
    component: dict[str, object],
    identity: str,
) -> None:
    selections = manifest.get("sbom_grant_selections", {})
    reviews = manifest.get("sbom_license_reviews", {})
    expression = _supplier_expression(component, reviews, identity)
    original = parse_expression(expression)
    selected = parse_expression(selections.get(identity, expression))
    grants = selected_grants(original, selected)
    exclusion = manifest.get("sbom_exclusions", {}).get(identity, {})
    if exclusion:
        digest = sha256_hex(sorted_json_text(component).encode())
        if (
            component.get("scope") != "excluded"
            or exclusion.get("component_sha256") != digest
            or not exclusion.get("basis")
        ):
            raise InvalidInputError("invalid supplier exclusion evidence")
        return
    if grants <= policy.allowed | policy.with_combinations:
        return
    _check_supplier_exception(policy, manifest, inventory, profile, configuration, component, expression)


def _native_binary_records(manifest: dict[str, object]) -> dict[str, dict[str, object]]:
    supplier_record = manifest["supplier_record"]
    if sha256_hex(supplier_record["text"].encode()) != supplier_record[_SHA256]:
        raise InvalidInputError(_INVALID_NATIVE_BINARY_OWNERSHIP)
    rows = list(csv.reader(io.StringIO(supplier_record["text"])))
    owned = {name: (digest, size) for name, digest, size in rows}
    if len(rows) != len(owned):
        raise InvalidInputError(_INVALID_NATIVE_BINARY_OWNERSHIP)
    binaries = {b["record_member"]: b for b in manifest["binaries"]}
    if not binaries or len(binaries) != len(manifest["binaries"]):
        raise InvalidInputError(_INVALID_NATIVE_BINARY_OWNERSHIP)
    _validate_binary_ownership(owned, binaries)
    return binaries


def _native_observation_matches(
    observed: Observed | ReconciledClosure | None,
    record: Component,
    artifact: dict[str, object],
    binaries: dict[str, dict[str, object]],
) -> bool:
    if isinstance(observed, Observed):
        if not _observed_wheels_match(observed, record, artifact):
            return False
        if observed.provenance:
            return _observed_binaries_match(observed, artifact, binaries)
    return True


def _native_inputs_match(inventory: Inventory, manifest: dict[str, object]) -> bool:
    records = {c.component_id: c for c in inventory.components}
    for native_input in manifest[_NATIVE_INPUTS]:
        child = records[native_input[_COMPONENT_ID]]
        if (
            parse_expression(child.expression) != parse_expression(native_input[_EXPRESSION])
            or _SELECTED in native_input
            and parse_expression(child.selected) != parse_expression(native_input[_SELECTED])
        ):
            return False
    return True


def _selected_native_manifest(
    inventory: Inventory, record: Component, target: str
) -> tuple[dict[str, object], dict[str, object]]:
    lock = read_tooling_document(
        inventory.repo_root,
        f"implementations/tooling/python/smoke/{target}.wheelhouse-manifest.json",
    )
    artifacts = [a for a in lock["artifacts"] if a["name"] == record.name and a[_VERSION] == record.version]
    if len(artifacts) != 1:
        raise InvalidInputError(_INVALID_SELECTED_NATIVE_MANIFEST)
    manifests = _target_native_manifests(inventory, record, target)
    manifest = manifests[0]
    artifact = artifacts[0]
    _validate_native_identity(inventory, record, manifest, artifact)
    return manifest, artifact


def _observed_wheels_match(observed: Observed, record: Component, artifact: dict[str, object]) -> bool:
    for filename, digest in observed.artifacts:
        if filename.endswith(".whl"):
            name, version, _build, _tags = parse_wheel_filename(filename)
            if name == canonicalize_name(record.name) and (
                str(version) != record.version or filename != artifact[_FILENAME] or digest != artifact[_SHA256]
            ):
                return False
    return True


def _observed_binaries_match(
    observed: Observed, artifact: dict[str, object], binaries: dict[str, dict[str, object]]
) -> bool:
    actual = dict(observed.provenance)
    if len(actual) != len(observed.provenance):
        return False
    prefix = artifact[_FILENAME] + "/"
    owned_observed = {key.removeprefix(prefix) for key in actual if key.startswith(prefix)}
    if owned_observed and owned_observed != binaries.keys():
        return False
    return _binary_digests_match(actual, artifact, binaries)


def validate_build_grant(policy: Policy, record: Component) -> None:
    if record.scope == "tool":
        # Executed build tools retain their own grants. Their code or
        # outputs entering the product must meet consumer policy.
        canonicalize_license_expression(record.expression)
        grants = selected_grants(
            parse_expression(record.expression),
            parse_expression(record.selected),
        )
        if (
            not record.notices
            or not record.provenance
            or not record.execution_boundary
            or not grants <= set(record.obligations)
        ):
            raise InvalidInputError("unapproved build tool grant")
        if record.outputs or record.paths:
            component_grants(policy, record)
    else:
        component_grants(policy, record)


def _exception_identity_failures(exception: AuthorizedException, record: Component) -> set[PolicyFailure]:
    failures = set()
    certificate_data = exception.component_id == "native:temporalio:webpki-root-certs"
    if (
        (
            record.component_id,
            record.name,
            record.version,
            record.expression,
            record.selected,
        )
        != (
            exception.component_id,
            exception.name,
            exception.version,
            exception.expression,
            exception.expression,
        )
        or record.kind != ("data" if certificate_data else "software")
        or exception.expression not in record.obligations
        or certificate_data
        and _invalid_certificate_record(record)
    ):
        failures.add(license_failure("exception-identity", record.component_id))
    return failures


def _grant_matching_options(original: Expression, selected: Expression) -> dict[tuple[int, int], set[str]]:
    options: dict[tuple[int, int], set[str]] = {}
    for branch_index, branch in enumerate(original.children):
        for choice_index, choice in enumerate(selected.children):
            try:
                result = selected_grants(branch, choice)
            except InvalidInputError:
                continue
            options[branch_index, choice_index] = result
    return options


def _validate_snapshot_binding(
    repo_root: Path, snapshot: dict[str, object], data: dict[str, object], identifiers: list[str]
) -> None:
    if (
        snapshot.get(_VERSION) != "16"
        or snapshot.get("source_uri") != "https://blueoakcouncil.org/list"
        or data["snapshot_path"] != SNAPSHOT_PATH
        or sha256_hex((repo_root / SNAPSHOT_PATH).read_bytes()) != data["snapshot_sha256"]
        or len(identifiers) != len(set(identifiers))
        or set(identifiers) != set(data["allowed_spdx"])
    ):
        raise InvalidInputError("Blue Oak version, digest or identifier set drift")


def _exception_sbom_component_matches(
    exception: AuthorizedException, component: dict[str, object], purl: str, expected: str
) -> bool:
    return not (
        component["name"] != exception.name
        or component[_VERSION] != exception.version
        or component["purl"] != purl
        or component["licenses"] != [{_EXPRESSION: exception.expression}]
        or [h["content"] for h in component["hashes"] if h["alg"] == "SHA-256"] != [expected]
    )


def _exception_native_identity(
    exception: AuthorizedException, record: Component, manifest: dict[str, object], expected: str
) -> bool:
    native = [c for c in manifest[_NATIVE_INPUTS] if c[_COMPONENT_ID] == record.component_id]
    return not (
        len(native) != 1
        or native[0]["name"] != exception.name
        or native[0]["upstream_version"] != exception.version
        or native[0][_EXPRESSION] != exception.expression
        or native[0][_SELECTED] != exception.expression
        or native[0]["upstream_sha256"] != expected
    )


def _manifest_provenance_matches(
    inventory: Inventory, parent: Component, record: Component, manifest_path: str
) -> bool:
    digest = sha256_hex((inventory.repo_root / manifest_path).read_bytes())
    for component in (parent, record):
        if not any(
            e.path == manifest_path and e.kind == "native-build-manifest" and e.sha256 == digest
            for e in component.provenance
        ):
            return False
    return True


def _exception_parent(exception: AuthorizedException, record: Component, inventory: Inventory) -> Component | None:
    parent = next(
        (c for c in inventory.components if c.component_id == exception.parent_component_id),
        None,
    )
    expected = exception.expected_upstream_sha256
    if (
        parent is None
        or parent.name != "temporalio"
        or parent.version != "1.38.0"
        or record.component_id not in parent.native_inputs
        or record.sha256 != expected
        or record.upstream_sha256 != expected
    ):
        return None
    return parent


def _supplier_expression(component: dict[str, object], reviews: dict[str, object], identity: str) -> str:
    licenses = component.get("licenses", [])
    if len(licenses) == 1 and _EXPRESSION in licenses[0]:
        expression = licenses[0][_EXPRESSION]
    else:
        # Suppliers sometimes provide license text rather than SPDX. The
        # reviewed normalization is bound to the entire supplier record.
        review = reviews.get(identity, {})
        digest = sha256_hex(sorted_json_text(component).encode())
        if review.get("component_sha256") != digest or not review.get("basis"):
            raise InvalidInputError("unreviewed supplier license")
        expression = review[_EXPRESSION]
    return expression


def _check_supplier_exception(
    policy: Policy,
    manifest: dict[str, object],
    inventory: Inventory,
    profile: str,
    configuration: str,
    component: dict[str, object],
    expression: str,
) -> None:
    exception = _supplier_exception(policy, manifest, component, expression)
    record = next(
        (c for c in inventory.components if exception and c.component_id == exception.component_id),
        None,
    )
    if exception is None or record is None or exception_failures(exception, record, inventory, configuration, profile):
        raise InvalidInputError("unapproved supplier grant")


def _validate_binary_ownership(owned: dict[str, tuple[str, str]], binaries: dict[str, dict[str, object]]) -> None:
    required = {name for name in owned if _binary_name(name)}
    if required != {name for name in binaries if _binary_name(name)}:
        raise InvalidInputError(_INVALID_NATIVE_BINARY_OWNERSHIP)
    for name, binary in binaries.items():
        digest, size = owned[name]
        encoded = base64.urlsafe_b64encode(bytes.fromhex(binary[_SHA256])).rstrip(b"=").decode()
        if digest != "sha256=" + encoded or size != str(binary["size"]):
            raise InvalidInputError(_INVALID_NATIVE_BINARY_OWNERSHIP)


def _binary_name(name: str) -> bool:
    return name.endswith((".so", ".dylib", ".dll", ".a", ".pyd")) or ".so." in name


def _target_native_manifests(inventory: Inventory, record: Component, target: str) -> list[dict[str, object]]:
    manifests = []
    for evidence in record.provenance:
        if evidence.kind != "native-build-manifest":
            continue
        if (
            not is_regular_repo_file(inventory.repo_root, evidence.path)
            or sha256_hex((inventory.repo_root / evidence.path).read_bytes()) != evidence.sha256
        ):
            raise InvalidInputError(_INVALID_SELECTED_NATIVE_MANIFEST)
        manifest = read_tooling_document(inventory.repo_root, evidence.path)
        if manifest.get(_TARGET) == target:
            manifests.append(manifest)
    if len(manifests) != 1:
        raise InvalidInputError(_INVALID_SELECTED_NATIVE_MANIFEST)
    return manifests


def _binary_digests_match(
    actual: dict[str, str], artifact: dict[str, object], binaries: dict[str, dict[str, object]]
) -> bool:
    for name, binary in binaries.items():
        # Multi-wheel observations retain the archive filename prefix.
        values = [actual[key] for key in (name, artifact[_FILENAME] + "/" + name) if key in actual]
        if values != [binary[_SHA256]]:
            return False
    return True


def data_grant_failures(record: Component) -> set[PolicyFailure]:
    identity = record.component_id
    failures = set()
    # This grant needs the exact certificate-data authorization even
    # when another record claims to contain only non-code material.
    if "CDLA-Permissive-2.0" in record.expression or "CDLA-Permissive-2.0" in record.selected:
        failures.add(license_failure(_GRANT, identity))
    if not record.attribution or not record.notices:
        failures.add(license_failure(_ATTRIBUTION, identity))
    if any(
        Path(path).suffix.lower() in {".py", ".js", ".rs", ".so", ".dll", ".exe", ".pyd", ".a"} for path in record.paths
    ):
        failures.add(license_failure("executable-data", identity))
    return failures


def _assign_grant(
    branch_index: int, visited: set[int], count: int, options: dict[tuple[int, int], set[str]], matched: dict[int, int]
) -> bool:
    for choice_index in range(count):
        if choice_index in visited or (branch_index, choice_index) not in options:
            continue
        visited.add(choice_index)
        if choice_index not in matched or _assign_grant(matched[choice_index], visited, count, options, matched):
            matched[choice_index] = branch_index
            return True
    return False


def _validate_native_identity(
    inventory: Inventory, record: Component, manifest: dict[str, object], artifact: dict[str, object]
) -> None:
    if (
        manifest[_COMPONENT_ID] != record.component_id
        or manifest[_VERSION] != record.version
        or any(manifest["wheel_artifact"][key] != artifact[key] for key in (_FILENAME, _SHA256))
        or set(record.native_inputs) != {n[_COMPONENT_ID] for n in manifest[_NATIVE_INPUTS]}
    ):
        raise InvalidInputError(_INVALID_SELECTED_NATIVE_MANIFEST)
    if not _native_inputs_match(inventory, manifest):
        raise InvalidInputError(_INVALID_SELECTED_NATIVE_MANIFEST)


def _invalid_certificate_record(record: Component) -> bool:
    return bool(not record.attribution or record.paths or record.native_inputs or record.outputs or record.native)


def _supplier_exception(
    policy: Policy, manifest: dict[str, object], component: dict[str, object], expression: str
) -> AuthorizedException | None:
    exception = next(
        (
            e
            for e in policy.authorized_exceptions
            if e.parent_component_id == manifest[_COMPONENT_ID]
            and e.name == component["name"]
            and e.version == component[_VERSION]
            and e.expression == expression
        ),
        None,
    )
    return exception
