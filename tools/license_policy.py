"""Pinned permissive grants, recursive SPDX choices and consumer reachability."""

from __future__ import annotations

import base64
import csv
import fnmatch
import io
import json
import re
from dataclasses import dataclass
from pathlib import Path

from packaging.licenses import InvalidLicenseExpression, canonicalize_license_expression
from packaging.utils import canonicalize_name, parse_wheel_filename
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError
from raes_contracts.json_serialization import sorted_json_text

from tools.license_inventory import (
    POLICY_PATH,
    Component,
    Inventory,
    Observed,
    source_digest,
)
from tools.policy.common import PolicyFailure
from tools.release_evidence_sbom import ReconciledClosure
from tools.tooling_artifact_policy_common import (
    is_regular_repo_file,
    read_tooling_document,
    validate_tooling_record,
)

SNAPSHOT_PATH = "implementations/tooling/licenses/blueoak-v16.json"
OPTION_EXT_NOTICE_PATH = "implementations/tooling/licenses/notices/option-ext/NOTICE"
OPTION_EXT_NOTICE_SHA256 = (
    "5458f438a0101b575928bae73f25c7f5824c58c0c60a7d6006b207b8d15d6faa"
)
WEBPKI_NOTICE_PATH = "implementations/tooling/licenses/notices/webpki-root-certs/NOTICE"
WEBPKI_NOTICE_SHA256 = (
    "5735b4a1186da1a41fe4b00ae148198d3f9749570829e4f177fad5cc8b17f4cf"
)
TEMPORAL_MANIFEST_PATH = (
    "implementations/tooling/licenses/native-builds/temporalio-1.38.0.json"
)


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
    position = 0

    def atom() -> Expression:
        nonlocal position
        if position >= len(tokens):
            raise InvalidInputError("incomplete license expression")
        operand = tokens[position]
        position += 1
        if operand == "(":
            result = expression(0)
            if position >= len(tokens) or tokens[position] != ")":
                raise InvalidInputError("unclosed license expression")
            position += 1
            return result
        if operand in {"OR", "AND", "WITH", ")"}:
            raise InvalidInputError("invalid license operand")
        result = Expression("grant", operand)
        if position < len(tokens) and tokens[position] == "WITH":
            position += 1
            if position >= len(tokens) or tokens[position] in {
                "OR",
                "AND",
                "WITH",
                "(",
                ")",
            }:
                raise InvalidInputError("invalid license exception")
            result = Expression("grant", f"{operand} WITH {tokens[position]}")
            position += 1
        return result

    def expression(level: int) -> Expression:
        if level == 2:
            return atom()
        operator = ("OR", "AND")[level]
        children = [expression(level + 1)]
        nonlocal position
        while position < len(tokens) and tokens[position] == operator:
            position += 1
            children.append(expression(level + 1))
        if len(children) == 1:
            return children[0]
        flattened = tuple(
            part
            for child in children
            for part in (child.children if child.operator == operator else (child,))
        )
        return Expression(operator, children=flattened)

    result = expression(0)
    if position != len(tokens):
        raise InvalidInputError("unresolved license expression")
    return result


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
        if selected.operator != "AND" or len(original.children) != len(
            selected.children
        ):
            raise InvalidInputError("missing conjunctive license obligations")
        # A bipartite matching handles overlapping OR alternatives without
        # greedy choices or factorial enumeration of AND permutations.
        options: dict[tuple[int, int], set[str]] = {}
        for branch_index, branch in enumerate(original.children):
            for choice_index, choice in enumerate(selected.children):
                try:
                    result = selected_grants(branch, choice)
                except InvalidInputError:
                    continue
                options[branch_index, choice_index] = result
        matched: dict[int, int] = {}

        def assign(branch_index: int, visited: set[int]) -> bool:
            for choice_index in range(len(selected.children)):
                if (
                    choice_index in visited
                    or (branch_index, choice_index) not in options
                ):
                    continue
                visited.add(choice_index)
                if choice_index not in matched or assign(
                    matched[choice_index], visited
                ):
                    matched[choice_index] = branch_index
                    return True
            return False

        for branch_index in range(len(original.children)):
            if not assign(branch_index, set()):
                raise InvalidInputError("invalid conjunctive license selection")
        return set().union(
            *(
                options[branch_index, choice_index]
                for choice_index, branch_index in matched.items()
            )
        )
    if original != selected:
        raise InvalidInputError("selected grant differs from original terms")
    return {original.value}


def read_policy(repo_root: Path, path: str = POLICY_PATH) -> Policy:
    """Validate the version-16 digest and the complete normalized identifier set."""
    data = read_tooling_document(repo_root, path)
    validate_tooling_record(repo_root, data, POLICY_PATH)
    snapshot = read_tooling_document(repo_root, SNAPSHOT_PATH)
    if (
        set(snapshot) != {"version", "source_uri", "attribution", "ratings"}
        or not isinstance(snapshot["ratings"], list)
        or not isinstance(snapshot["attribution"], str)
        or not snapshot["attribution"]
    ):
        raise InvalidInputError("invalid Blue Oak snapshot shape")
    ratings = snapshot["ratings"]
    if len(ratings) != 5:
        raise InvalidInputError("invalid Blue Oak ratings")
    for rating, name in zip(
        ratings, ("Model", "Gold", "Silver", "Bronze", "Lead"), strict=True
    ):
        if (
            not isinstance(rating, dict)
            or set(rating) != {"name", "identifiers"}
            or rating["name"] != name
            or not isinstance(rating["identifiers"], list)
            or not rating["identifiers"]
            or any(not isinstance(i, str) or not i for i in rating["identifiers"])
        ):
            raise InvalidInputError("invalid Blue Oak rating identifiers")
    identifiers = [
        identifier
        for rating in snapshot["ratings"]
        for identifier in rating["identifiers"]
    ]
    if (
        snapshot.get("version") != "16"
        or snapshot.get("source_uri") != "https://blueoakcouncil.org/list"
        or data["snapshot_path"] != SNAPSHOT_PATH
        or sha256_hex((repo_root / SNAPSHOT_PATH).read_bytes())
        != data["snapshot_sha256"]
        or len(identifiers) != len(set(identifiers))
        or set(identifiers) != set(data["allowed_spdx"])
    ):
        raise InvalidInputError("Blue Oak version, digest or identifier set drift")
    aliases = tuple((item["from"], item["to"]) for item in data["aliases"])
    if len(dict(aliases)) != len(aliases) or any(
        not (
            set(
                canonicalize_license_expression(target)
                .replace("(", " ")
                .replace(")", " ")
                .split()
            )
            - {"AND", "OR"}
        )
        <= set(identifiers)
        for _, target in aliases
    ):
        raise InvalidInputError("invalid reviewed license normalization")
    for alias in data["aliases"]:
        if (
            not is_regular_repo_file(repo_root, alias["evidence"])
            or sha256_hex((repo_root / alias["evidence"]).read_bytes())
            != alias["evidence_sha256"]
        ):
            raise InvalidInputError("reviewed license normalization evidence drift")
    exceptions = tuple(
        AuthorizedException(
            **{**item, "allowed_configurations": tuple(item["allowed_configurations"])}
        )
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
                        "component_id": d.component_id,
                        "grants": list(d.grants),
                    }
                    for d in self.decisions
                ],
                "failures": [
                    {"rule_id": f.rule_id, "path": f.path} for f in self.failures
                ],
            }
        )


def _failure(rule: str, component: str) -> PolicyFailure:
    # Never incorporate untrusted metadata or license text in operational errors.
    return PolicyFailure(
        f"license-{rule}",
        "consumer license evidence failed validation",
        component,
        waivable=False,
    )


def _component_grants(policy: Policy, record: Component) -> set[str]:
    aliases = dict(policy.aliases)
    original = aliases.get(record.expression, record.expression)
    selected = aliases.get(record.selected, record.selected)
    grants = selected_grants(parse_expression(original), parse_expression(selected))
    for grant in grants:
        if any(
            fnmatch.fnmatchcase(grant.split(" WITH ")[0], pattern)
            for pattern in policy.prohibited
        ):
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
    parent = next(
        (
            c
            for c in inventory.components
            if c.component_id == exception.parent_component_id
        ),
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
        return False
    target = profile.removeprefix("public-").removesuffix("-all-extras")
    manifest_path = TEMPORAL_MANIFEST_PATH
    if target in {"linux-arm64-cp314", "macos-arm64-cp314"}:
        manifest_path = str(
            Path(TEMPORAL_MANIFEST_PATH).parent
            / target
            / Path(TEMPORAL_MANIFEST_PATH).name
        )
    if not is_regular_repo_file(inventory.repo_root, manifest_path):
        return False
    digest = sha256_hex((inventory.repo_root / manifest_path).read_bytes())
    for component in (parent, record):
        if not any(
            e.path == manifest_path
            and e.kind == "native-build-manifest"
            and e.sha256 == digest
            for e in component.provenance
        ):
            return False
    try:
        manifest = read_tooling_document(inventory.repo_root, manifest_path)
        if (
            manifest["component_id"] != parent.component_id
            or manifest["version"] != parent.version
            or profile.startswith("public-")
            and manifest.get("target") != target
        ):
            return False
        native = [
            c
            for c in manifest["native_inputs"]
            if c["component_id"] == record.component_id
        ]
        if (
            len(native) != 1
            or native[0]["name"] != exception.name
            or native[0]["upstream_version"] != exception.version
            or native[0]["expression"] != exception.expression
            or native[0]["selected"] != exception.expression
            or native[0]["upstream_sha256"] != expected
        ):
            return False
        if not manifest["sboms"]:
            return False
        purl = f"pkg:cargo/{exception.name}@{exception.version}"
        for sbom in manifest["sboms"]:
            components = [
                c
                for c in sbom["document"]["components"]
                if c.get("name") == exception.name or c.get("purl") == purl
            ]
            if len(components) != 1:
                return False
            component = components[0]
            if (
                component["name"] != exception.name
                or component["version"] != exception.version
                or component["purl"] != purl
                or component["licenses"] != [{"expression": exception.expression}]
                or [h["content"] for h in component["hashes"] if h["alg"] == "SHA-256"]
                != [expected]
            ):
                return False
    except (InvalidInputError, KeyError, TypeError, AttributeError):
        return False
    return True


def _exception_notice_matches(
    exception: AuthorizedException, record: Component, inventory: Inventory
) -> bool:
    """Require the entire digest-pinned notice, including source availability, in both locations."""
    notice_path, notice_sha256 = (
        (WEBPKI_NOTICE_PATH, WEBPKI_NOTICE_SHA256)
        if exception.component_id == "native:temporalio:webpki-root-certs"
        else (OPTION_EXT_NOTICE_PATH, OPTION_EXT_NOTICE_SHA256)
    )
    if (
        record.source_url != exception.source_url
        or not any(
            e.path == notice_path
            and e.sha256 == notice_sha256
            and e.kind == "supplier-license"
            for e in record.notices
        )
        or not is_regular_repo_file(inventory.repo_root, notice_path)
        or not is_regular_repo_file(inventory.repo_root, "THIRD_PARTY_NOTICES.md")
    ):
        return False
    notice = (inventory.repo_root / notice_path).read_bytes()
    return (
        sha256_hex(notice) == notice_sha256
        and notice in (inventory.repo_root / "THIRD_PARTY_NOTICES.md").read_bytes()
    )


def _exception_failures(
    exception: AuthorizedException,
    record: Component,
    inventory: Inventory,
    configuration: str,
    profile: str,
) -> set[PolicyFailure]:
    failures = set()
    if configuration not in exception.allowed_configurations:
        failures.add(_failure("exception-configuration", record.component_id))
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
        and (
            not record.attribution
            or record.paths
            or record.native_inputs
            or record.outputs
            or record.native
        )
    ):
        failures.add(_failure("exception-identity", record.component_id))
    if exception.unmodified_required and record.unmodified is not True:
        failures.add(_failure("exception-modified", record.component_id))
    if not _exception_supplier_matches(exception, record, inventory, profile):
        failures.add(_failure("exception-drift", record.component_id))
    if exception.notice_required and not _exception_notice_matches(
        exception, record, inventory
    ):
        failures.add(_failure("exception-notice", record.component_id))
    return failures


def _check_supplier_sboms(
    policy: Policy,
    manifest: dict,
    inventory: Inventory,
    profile: str,
    configuration: str,
) -> None:
    """Evaluate every supplier component, including explicit reviewed OR choices."""
    selections = manifest.get("sbom_grant_selections", {})
    reviews = manifest.get("sbom_license_reviews", {})
    for sbom in manifest["sboms"]:
        seen = set()
        for component in sbom["document"]["components"]:
            identity = (
                component.get("purl") or f"{component['name']}@{component['version']}"
            )
            if identity in seen:
                raise InvalidInputError("duplicate supplier component")
            seen.add(identity)
            licenses = component.get("licenses", [])
            if len(licenses) == 1 and "expression" in licenses[0]:
                expression = licenses[0]["expression"]
            else:
                # Suppliers sometimes provide license text rather than SPDX. The
                # reviewed normalization is bound to the entire supplier record.
                review = reviews.get(identity, {})
                digest = sha256_hex(
                    json.dumps(
                        component, sort_keys=True, separators=(",", ":")
                    ).encode()
                )
                if review.get("component_sha256") != digest or not review.get("basis"):
                    raise InvalidInputError("unreviewed supplier license")
                expression = review["expression"]
            original = parse_expression(expression)
            selected = parse_expression(selections.get(identity, expression))
            grants = selected_grants(original, selected)
            exclusion = manifest.get("sbom_exclusions", {}).get(identity, {})
            if exclusion:
                digest = sha256_hex(
                    json.dumps(
                        component, sort_keys=True, separators=(",", ":")
                    ).encode()
                )
                if (
                    component.get("scope") != "excluded"
                    or exclusion.get("component_sha256") != digest
                    or not exclusion.get("basis")
                ):
                    raise InvalidInputError("invalid supplier exclusion evidence")
                continue
            if grants <= policy.allowed | policy.with_combinations:
                continue
            exception = next(
                (
                    e
                    for e in policy.authorized_exceptions
                    if e.parent_component_id == manifest["component_id"]
                    and e.name == component["name"]
                    and e.version == component["version"]
                    and e.expression == expression
                ),
                None,
            )
            record = next(
                (
                    c
                    for c in inventory.components
                    if exception and c.component_id == exception.component_id
                ),
                None,
            )
            if (
                exception is None
                or record is None
                or _exception_failures(
                    exception, record, inventory, configuration, profile
                )
            ):
                raise InvalidInputError("unapproved supplier grant")


def _native_manifest_matches(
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
        lock = read_tooling_document(
            inventory.repo_root,
            f"implementations/tooling/python/smoke/{target}.wheelhouse-manifest.json",
        )
        artifacts = [
            a
            for a in lock["artifacts"]
            if a["name"] == record.name and a["version"] == record.version
        ]
        if len(artifacts) != 1:
            return False
        manifests = []
        for evidence in record.provenance:
            if evidence.kind != "native-build-manifest":
                continue
            if (
                not is_regular_repo_file(inventory.repo_root, evidence.path)
                or sha256_hex((inventory.repo_root / evidence.path).read_bytes())
                != evidence.sha256
            ):
                return False
            manifest = read_tooling_document(inventory.repo_root, evidence.path)
            if manifest.get("target") == target:
                manifests.append(manifest)
        if len(manifests) != 1:
            return False
        manifest = manifests[0]
        artifact = artifacts[0]
        if (
            manifest["component_id"] != record.component_id
            or manifest["version"] != record.version
            or any(
                manifest["wheel_artifact"][key] != artifact[key]
                for key in ("filename", "sha256")
            )
            or set(record.native_inputs)
            != {n["component_id"] for n in manifest["native_inputs"]}
        ):
            return False
        records = {c.component_id: c for c in inventory.components}
        for native_input in manifest["native_inputs"]:
            child = records[native_input["component_id"]]
            if (
                parse_expression(child.expression)
                != parse_expression(native_input["expression"])
                or "selected" in native_input
                and parse_expression(child.selected)
                != parse_expression(native_input["selected"])
            ):
                return False
        _check_supplier_sboms(policy, manifest, inventory, profile, configuration)
        supplier_record = manifest["supplier_record"]
        if sha256_hex(supplier_record["text"].encode()) != supplier_record["sha256"]:
            return False
        rows = list(csv.reader(io.StringIO(supplier_record["text"])))
        owned = {name: (digest, size) for name, digest, size in rows}
        if len(rows) != len(owned):
            return False
        binaries = {b["record_member"]: b for b in manifest["binaries"]}
        if not binaries or len(binaries) != len(manifest["binaries"]):
            return False
        required = {
            name
            for name in owned
            if name.endswith((".so", ".dylib", ".dll", ".a", ".pyd")) or ".so." in name
        }
        if required != {
            name
            for name in binaries
            if name.endswith((".so", ".dylib", ".dll", ".a", ".pyd")) or ".so." in name
        }:
            return False
        for name, binary in binaries.items():
            digest, size = owned[name]
            encoded = (
                base64.urlsafe_b64encode(bytes.fromhex(binary["sha256"]))
                .rstrip(b"=")
                .decode()
            )
            if digest != "sha256=" + encoded or size != str(binary["size"]):
                return False
        if isinstance(observed, Observed):
            for filename, digest in observed.artifacts:
                if filename.endswith(".whl"):
                    name, version, _build, _tags = parse_wheel_filename(filename)
                    if name == canonicalize_name(record.name) and (
                        str(version) != record.version
                        or filename != artifact["filename"]
                        or digest != artifact["sha256"]
                    ):
                        return False
            if observed.provenance:
                actual = dict(observed.provenance)
                if len(actual) != len(observed.provenance):
                    return False
                prefix = artifact["filename"] + "/"
                owned_observed = {
                    key.removeprefix(prefix) for key in actual if key.startswith(prefix)
                }
                if owned_observed and owned_observed != binaries.keys():
                    return False
                for name, binary in binaries.items():
                    # Multi-wheel observations retain the archive filename prefix.
                    values = [
                        actual[key]
                        for key in (name, artifact["filename"] + "/" + name)
                        if key in actual
                    ]
                    if values != [binary["sha256"]]:
                        return False
        return True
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


def _build_grant_failures(
    policy: Policy, inventory: Inventory, profile: str | None
) -> set[PolicyFailure]:
    """Reconcile actual build requirements and locked build inputs to approved grants."""
    import tomllib
    from packaging.requirements import Requirement

    project_path = inventory.repo_root / "implementations/python/pyproject.toml"
    if not project_path.is_file() or not any(
        path == "implementations/python/pyproject.toml"
        for path, _, _ in inventory.files
    ):
        return set()
    project = tomllib.loads(project_path.read_text())
    requirements = [Requirement(r) for r in project["build-system"]["requires"]]
    failures = set()
    targets = [profile] if profile else list(inventory.profiles)
    from tools.generate_python_closures import reviewed_python_full_version
    from tools.generate_python_closures_locks import locked_closure, target_environment
    from tools.python_closure_profiles import load_python_closure_profile

    lock = tomllib.loads(
        (inventory.repo_root / "implementations/tooling/python/uv.lock").read_text()
    )
    inputs = {(canonicalize_name(r.name), str(r.specifier)) for r in requirements}
    for target in targets:
        selected_profile = load_python_closure_profile(inventory.repo_root, target)
        markers = target_environment(
            selected_profile.python_version,
            selected_profile.platform,
            full_version=reviewed_python_full_version(
                selected_profile.python_version, repo_root=inventory.repo_root
            ),
        )
        for item in locked_closure(
            lock,
            markers,
            root_name="raes-development-tools",
            include_root_optional=False,
            initial_dependencies=[
                {"name": canonicalize_name(r.name), "extra": sorted(r.extras)}
                for r in requirements
            ],
        ):
            inputs.add((canonicalize_name(item["name"]), "==" + item["version"]))
    for name, specifier in inputs:
        requirement = Requirement(name + specifier)
        candidates = [
            c
            for c in inventory.components
            if canonicalize_name(c.name.removeprefix("tooling-python/")) == name
            and c.version in requirement.specifier
        ]
        if not candidates:
            failures.add(_failure("tool-build-grant", name))
        for record in candidates:
            try:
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
                        _component_grants(policy, record)
                else:
                    _component_grants(policy, record)
            except (InvalidInputError, InvalidLicenseExpression):
                failures.add(_failure("tool-build-grant", record.component_id))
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
    if inventory.policy_sha256 and inventory.policy_sha256 != policy.sha256:
        failures.add(_failure("policy-binding", "inventory"))
    if (
        profile is not None
        and profile not in inventory.profiles
        or configuration is not None
        and configuration not in inventory.configurations
    ):
        failures.add(_failure("target", "inventory"))
    failures.update(_build_grant_failures(policy, inventory, profile))
    from tools.license_runtime import (
        locked_platform_dependencies,
        supplier_grant_matches,
    )

    locked_native = {}
    for target in inventory.profiles:
        if profile is not None and target != profile:
            continue
        try:
            locked_native[target] = locked_platform_dependencies(inventory, target)
        except (InvalidInputError, OSError):
            failures.add(_failure("native-provenance", "inventory"))
            locked_native[target] = set()
    reached: set[str] = set()
    for target, config, roots in inventory.roots:
        if (
            profile is not None
            and target != profile
            or configuration is not None
            and config != configuration
        ):
            continue
        pending, visited = list(roots), set()
        while pending:
            identity = pending.pop()
            if identity in visited:
                continue
            visited.add(identity)
            record = records.get(identity)
            if record is None:
                failures.add(_failure("graph", identity))
                continue
            reached.add(identity)
            pending.extend(record.native_inputs)
            pending.extend(
                edge.child
                for edge in inventory.edges
                if edge.parent == identity
                and edge.profile == target
                and edge.configuration == config
            )
            exception = next(
                (e for e in policy.authorized_exceptions if e.component_id == identity),
                None,
            )
            if exception is not None:
                exception_failures = _exception_failures(
                    exception, record, inventory, config, target
                )
                failures.update(exception_failures)
                grants = set() if exception_failures else {exception.expression}
            elif record.kind == "data":
                # This grant needs the exact certificate-data authorization even
                # when another record claims to contain only non-code material.
                if (
                    "CDLA-Permissive-2.0" in record.expression
                    or "CDLA-Permissive-2.0" in record.selected
                ):
                    failures.add(_failure("grant", identity))
                if not record.attribution or not record.notices:
                    failures.add(_failure("attribution", identity))
                if any(
                    Path(path).suffix.lower()
                    in {".py", ".js", ".rs", ".so", ".dll", ".exe", ".pyd", ".a"}
                    for path in record.paths
                ):
                    failures.add(_failure("executable-data", identity))
                grants = set()
            else:
                try:
                    grants = _component_grants(policy, record)
                except InvalidInputError:
                    failures.add(_failure("grant", identity))
                    grants = set()
                if not record.notices:
                    failures.add(_failure("notice", identity))
            requires_native = canonicalize_name(record.name) in locked_native[target]
            if requires_native and not record.native:
                failures.add(_failure("native-provenance", identity))
            if (record.native or requires_native) and (
                not record.native_inputs
                or record.component_id in record.native_inputs
                or not _native_manifest_matches(
                    policy, record, inventory, target, config, observed
                )
            ):
                failures.add(_failure("native-provenance", identity))
            if record.scope == "tool":
                failures.add(_failure("tool-leakage", identity))
            decisions.append(Decision(target, config, identity, tuple(sorted(grants))))
    from tools.license_runtime import reviewed_legal_evidence

    for record in inventory.components:
        if record.scope == "consumer" and any(
            e.kind == "supplier-metadata" for e in record.provenance
        ):
            try:
                if not supplier_grant_matches(policy, inventory, record):
                    failures.add(_failure("supplier-mismatch", record.component_id))
                reviewed_legal_evidence(inventory, record, policy)
            except (InvalidInputError, OSError, ValueError):
                failures.add(_failure("supplier-legal-evidence", record.component_id))
        for evidence in (*record.notices, *record.provenance):
            if (
                not is_regular_repo_file(inventory.repo_root, evidence.path)
                or sha256_hex((inventory.repo_root / evidence.path).read_bytes())
                != evidence.sha256
            ):
                failures.add(_failure("evidence-digest", record.component_id))
        if record.scope == "tool" and (record.outputs or not record.execution_boundary):
            failures.add(_failure("tool-boundary", record.component_id))
        if record.scope == "tool":
            try:
                canonicalize_license_expression(record.expression)
                selected_grants(
                    parse_expression(record.expression),
                    parse_expression(record.selected),
                )
            except (InvalidInputError, InvalidLicenseExpression):
                failures.add(_failure("tool-grant-evidence", record.component_id))
            consumer_paths = {path for path, _, _ in inventory.files}
            if isinstance(observed, Observed):
                consumer_paths.update(path for path, _ in observed.files)
            if any(
                path == output or path.startswith(output.rstrip("/") + "/")
                for path in consumer_paths
                for output in (*record.outputs, *record.paths)
            ):
                failures.add(_failure("tool-leakage", record.component_id))
    for path, digest, owner in inventory.files:
        if (
            not is_regular_repo_file(inventory.repo_root, path)
            or source_digest(inventory.repo_root, path) != digest
        ):
            failures.add(_failure("source-digest", owner))
    if isinstance(observed, ReconciledClosure):
        from tools.license_runtime import runtime_graph_failures

        failures.update(
            runtime_graph_failures(inventory, observed, profile, configuration)
        )
    elif observed is not None:
        expected = {(path, digest) for path, digest, _ in inventory.files}
        if set(observed.files) != expected:
            failures.add(_failure("file-reconciliation", "artifact"))
        consumer_records = [
            records[identity]
            for identity in reached
            if records[identity].kind == "software"
        ]
        expected_components = {
            (record.name.lower().replace("_", "-"), record.version)
            for record in consumer_records
        }
        if {
            (c.name.lower().replace("_", "-"), c.version) for c in observed.components
        } != expected_components:
            failures.add(_failure("component-reconciliation", "artifact"))
        for component in observed.components:
            candidates = [
                r
                for r in consumer_records
                if r.name.lower().replace("_", "-")
                == component.name.lower().replace("_", "-")
                and r.version == component.version
            ]
            if len(candidates) != 1 or candidates[0].expression != component.expression:
                failures.add(_failure("metadata", "artifact"))
            else:
                expected_edges = {
                    records[e.child].name
                    for e in inventory.edges
                    if e.parent == candidates[0].component_id
                    and (profile is None or e.profile == profile)
                    and (configuration is None or e.configuration == configuration)
                }
                if set(component.dependencies) != expected_edges:
                    failures.add(_failure("edge-reconciliation", "artifact"))
        for path, _digest, owner in inventory.files:
            if records[owner].scope == "tool":
                failures.add(_failure("tool-leakage", owner))
            if path.lower().endswith("sc00037j.pdf"):
                failures.add(_failure("excluded-pdf", owner))
        # Required distribution notices must exist in the observed bytes.
        for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
            if not any(Path(path).name == name for path, _ in observed.notices):
                failures.add(_failure("artifact-notice", name))
        for exception in policy.authorized_exceptions:
            if exception.component_id not in reached:
                continue
            shipped_notices = [
                digest
                for path, digest in observed.notices
                if Path(path).name == "THIRD_PARTY_NOTICES.md"
            ]
            if (
                not is_regular_repo_file(inventory.repo_root, "THIRD_PARTY_NOTICES.md")
                or not shipped_notices
                or any(
                    digest
                    != sha256_hex(
                        (inventory.repo_root / "THIRD_PARTY_NOTICES.md").read_bytes()
                    )
                    for digest in shipped_notices
                )
            ):
                failures.add(_failure("exception-notice", exception.component_id))
    # Canonical ordering makes edge order and cyclic walks immaterial to results.
    return Evaluation(
        tuple(
            sorted(
                decisions, key=lambda d: (d.profile, d.configuration, d.component_id)
            )
        ),
        tuple(sorted(failures, key=lambda f: (f.path or "", f.rule_id))),
    )
