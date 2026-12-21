"""Fail-closed grant selection and consumer graph checks (issue 2180)."""

import json
import shutil
from collections.abc import Callable, Iterable
from dataclasses import replace
from pathlib import Path

import pytest
from hypothesis import given, settings
from hypothesis import strategies as st
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError

from tools.license_inventory import Component, Edge, Evidence, Inventory, Observed, read_inventory
from tools.license_policy import evaluate_licenses, parse_expression, read_policy, selected_grants
from tools.tooling_artifact_policy_common import validate_tooling_record

ROOT = Path(__file__).resolve().parents[3]


def component(expression: str = "MIT", selected: str = "MIT", **kw: object) -> Component:
    return Component("root", "example", "1", "software", expression, selected, ("MIT",), (), (), (), **kw)


def inventory(*components: Component, edges: Iterable[Edge] = ()) -> Inventory:
    return Inventory(
        ROOT,
        "",
        ("test",),
        ("base", "distributed"),
        (("test", "base", ("root",)), ("test", "distributed", ("root",))),
        tuple(components),
        tuple(edges),
        (),
        (),
    )


@pytest.mark.parametrize(
    "expression,choice,grants",
    [
        ("MIT OR Apache-2.0", "MIT", {"MIT"}),
        ("MIT AND BSD-3-Clause", "MIT AND BSD-3-Clause", {"MIT", "BSD-3-Clause"}),
        ("MIT OR Apache-2.0 AND BSD-3-Clause", "Apache-2.0 AND BSD-3-Clause", {"Apache-2.0", "BSD-3-Clause"}),
        ("(MIT OR Apache-2.0) AND BSD-3-Clause", "MIT AND BSD-3-Clause", {"MIT", "BSD-3-Clause"}),
    ],
)
def test_expression_choices(expression: str, choice: str, grants: set[str]) -> None:
    assert selected_grants(parse_expression(expression), parse_expression(choice)) == grants


@pytest.mark.parametrize(
    "expression,choice",
    [
        ("MIT OR Apache-2.0", "BSD-3-Clause"),
        ("MIT AND Apache-2.0", "MIT"),
        ("MIT", "MIT OR Apache-2.0"),
        ("MIT WITH LLVM-exception", "MIT"),
    ],
)
def test_invalid_choice(expression: str, choice: str) -> None:
    with pytest.raises(InvalidInputError):
        selected_grants(parse_expression(expression), parse_expression(choice))


@pytest.mark.parametrize("expression", ["", "MIT trailing", "MIT OR", "(MIT", "MIT WITH", "MIT AND ()"])
def test_malformed(expression: str) -> None:
    with pytest.raises(InvalidInputError):
        parse_expression(expression)


def test_policy_retains_grants() -> None:
    assert {"MIT", "Apache-2.0", "CC0-1.0", "PSF-2.0"} <= read_policy(ROOT).allowed


@pytest.mark.parametrize(
    "grant",
    ["LGPL-3.0-only", "GPL-2.0-only", "AGPL-3.0-only", "MPL-2.0", "CDLA-Permissive-2.0", "UNKNOWN", "NOASSERTION", ""],
)
def test_recursive_prohibited_and_unknown(grant: str) -> None:
    child = replace(component(grant, grant), component_id="child")
    graph = inventory(component(), child, edges=(Edge("root", "child", "test", "base", "runtime"),))
    assert any(
        f.rule_id == "license-grant" and f.path == "child" for f in evaluate_licenses(read_policy(ROOT), graph).failures
    )


def test_and_obligations_and_with_approval() -> None:
    policy = read_policy(ROOT)
    record = component("MIT AND Apache-2.0", "MIT AND Apache-2.0")
    assert any(f.rule_id == "license-grant" for f in evaluate_licenses(policy, inventory(record)).failures)
    result = evaluate_licenses(policy, inventory(component("MIT WITH LLVM-exception", "MIT WITH LLVM-exception")))
    assert any(f.rule_id == "license-grant" for f in result.failures)


@settings(max_examples=20, deadline=None)
@given(st.permutations([("root", "b"), ("b", "c"), ("c", "root")]))
def test_cycles_and_edge_order(edges: list[tuple[str, str]]) -> None:
    records = [replace(component(), component_id=name) for name in ("root", "b", "c")]
    graph = inventory(*records, edges=[Edge(a, b, "test", "base", "runtime") for a, b in edges])
    result = evaluate_licenses(read_policy(ROOT), graph)
    assert [d.component_id for d in result.decisions if d.configuration == "base"] == ["b", "c", "root"]
    assert [d.component_id for d in result.decisions if d.configuration == "distributed"] == ["root"]


def test_original_terms_cannot_be_waived() -> None:
    policy = read_policy(ROOT)
    graph = inventory(component())
    with pytest.raises(TypeError):
        evaluate_licenses(policy, graph, waiver=True)


def test_required_notice_and_native_provenance() -> None:
    record = component()
    result = evaluate_licenses(read_policy(ROOT), inventory(record))
    assert {f.rule_id for f in result.failures} == {"license-notice"}
    result = evaluate_licenses(read_policy(ROOT), inventory(replace(record, native=True)))
    assert "license-native-provenance" in {f.rule_id for f in result.failures}
    assert all(not f.waivable for f in result.failures)


def test_tool_reachability_overrides_tool_classification() -> None:
    record = replace(component(), scope="tool", execution_boundary="CI only")
    result = evaluate_licenses(read_policy(ROOT), inventory(record))
    assert "license-tool-leakage" in {f.rule_id for f in result.failures}


def test_unreachable_copyleft_is_not_a_consumer_grant() -> None:
    child = replace(component("LGPL-3.0-only", "LGPL-3.0-only"), component_id="isolated")
    result = evaluate_licenses(read_policy(ROOT), inventory(component(), child))
    assert not any(f.rule_id == "license-grant" for f in result.failures)


@settings(max_examples=20, deadline=None)
@given(st.integers(min_value=1, max_value=12), st.booleans())
def test_arbitrary_chain_reachability(length: int, close_cycle: bool) -> None:
    ids = ["root", *(f"child-{i}" for i in range(length))]
    records = [replace(component(), component_id=name) for name in ids]
    edges = [Edge(a, b, "test", "base", "runtime") for a, b in zip(ids, ids[1:], strict=False)]
    if close_cycle:
        edges.append(Edge(ids[-1], "root", "test", "base", "runtime"))
    result = evaluate_licenses(read_policy(ROOT), inventory(*records, edges=edges), configuration="base")
    assert {d.component_id for d in result.decisions} == set(ids)
    assert len(result.decisions) == len(ids)


def test_conjunction_matching_preserves_overlapping_choices() -> None:
    original = parse_expression("(MIT OR Apache-2.0) AND MIT")
    assert selected_grants(original, parse_expression("MIT AND Apache-2.0")) == {"MIT", "Apache-2.0"}
    original = parse_expression("(MIT AND Apache-2.0) AND BSD-3-Clause")
    assert selected_grants(original, parse_expression("BSD-3-Clause AND MIT AND Apache-2.0")) == {
        "MIT",
        "Apache-2.0",
        "BSD-3-Clause",
    }


OPTION_EXT = "native:temporalio:option-ext"
WEBPKI = "native:temporalio:webpki-root-certs"
WEBPKI_SHA256 = "293198dcebfb821155b5092ab94b5a82ff180eddd7241df3bd6e66a4ffd1a585"
NATIVE_MANIFEST = "implementations/tooling/licenses/native-builds/temporalio-1.38.0.json"
POLICY_PATH = "implementations/tooling/license-policy.json"


def make_exception_graph(tmp_path: Path, identity: str) -> Inventory:
    original = read_inventory(ROOT)
    parent = next(c for c in original.components if c.component_id == "temporalio")
    child = next(c for c in original.components if c.component_id == identity)
    parent = replace(
        parent,
        native=False,
        native_inputs=(identity,),
        provenance=tuple(e for e in parent.provenance if e.kind == "native-build-manifest"),
    )
    for path in {"THIRD_PARTY_NOTICES.md", *(e.path for c in (parent, child) for e in (*c.notices, *c.provenance))}:
        destination = tmp_path / path
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(ROOT / path, destination)
    return Inventory(
        tmp_path,
        "",
        ("test",),
        ("base", "distributed"),
        (("test", "base", ("temporalio",)), ("test", "distributed", ("temporalio",))),
        (parent, child),
        (),
        (),
        (),
    )


@pytest.fixture
def exception_graph(tmp_path: Path) -> Inventory:
    return make_exception_graph(tmp_path, OPTION_EXT)


@pytest.fixture
def certificate_graph(tmp_path: Path) -> Inventory:
    return make_exception_graph(tmp_path, WEBPKI)


def exception_rules(graph: Inventory, configuration: str = "distributed") -> set[str]:
    return {f.rule_id for f in evaluate_licenses(read_policy(ROOT), graph, configuration=configuration).failures}


def test_pinned_exception_passes_distributed(exception_graph: Inventory) -> None:
    assert exception_rules(exception_graph) == set()
    decisions = evaluate_licenses(read_policy(ROOT), exception_graph, configuration="distributed").decisions
    assert next(d.grants for d in decisions if d.component_id == OPTION_EXT) == ("MPL-2.0",)


def test_pinned_exception_rejects_base(exception_graph: Inventory) -> None:
    assert "license-exception-configuration" in exception_rules(exception_graph, "base")


def test_pinned_certificate_data_passes_distributed(certificate_graph: Inventory) -> None:
    policy = read_policy(ROOT)
    child = certificate_graph.components[1]
    assert child.sha256 == child.upstream_sha256
    assert child.upstream_sha256 == WEBPKI_SHA256
    assert child.kind == "data"
    assert child.unmodified is True
    assert "CDLA-Permissive-2.0" not in policy.allowed
    result = evaluate_licenses(policy, certificate_graph, configuration="distributed")
    assert result.failures == ()
    assert next(d.grants for d in result.decisions if d.component_id == WEBPKI) == ("CDLA-Permissive-2.0",)


def test_pinned_certificate_data_rejects_base(certificate_graph: Inventory) -> None:
    assert "license-exception-configuration" in exception_rules(certificate_graph, "base")


@pytest.mark.parametrize(
    "field,value,rule",
    [
        ("sha256", "0" * 64, "drift"),
        ("upstream_sha256", "0" * 64, "drift"),
        ("upstream_sha256", "", "drift"),
        ("version", "1.0.13", "identity"),
        ("name", "lookalike", "identity"),
        ("expression", "MIT", "identity"),
        ("expression", "CDLA-Permissive-1.0", "identity"),
        ("selected", "MIT", "identity"),
        ("obligations", (), "identity"),
        ("unmodified", False, "modified"),
        ("kind", "software", "identity"),
        ("paths", ("payload.py",), "identity"),
        ("native_inputs", (OPTION_EXT,), "identity"),
        ("outputs", ("payload.py",), "identity"),
        ("native", True, "identity"),
        ("attribution", "", "identity"),
        ("source_url", "", "notice"),
        ("notices", (), "notice"),
        ("provenance", (), "drift"),
    ],
)
def test_pinned_certificate_data_rejects_drift(
    certificate_graph: Inventory, field: str, value: object, rule: str
) -> None:
    parent, child = certificate_graph.components
    graph = replace(certificate_graph, components=(parent, replace(child, **{field: value})))
    assert f"license-exception-{rule}" in exception_rules(graph)


@pytest.mark.parametrize(
    "mutation", ["digest", "missing-hash", "version", "license", "purl", "missing-component", "parent"]
)
def test_certificate_data_checks_supplier_sbom(certificate_graph: Inventory, mutation: str) -> None:
    path = certificate_graph.repo_root / NATIVE_MANIFEST
    document = json.loads(path.read_text())
    for sbom in document["sboms"]:
        records = sbom["document"]["components"]
        child = next(c for c in records if c.get("name") == "webpki-root-certs")
        if mutation == "digest":
            child["hashes"][0]["content"] = "0" * 64
        elif mutation == "missing-hash":
            child.pop("hashes")
        elif mutation == "version":
            child["version"] = "1.0.13"
        elif mutation == "license":
            child["licenses"] = [{"expression": "MIT"}]
        elif mutation == "purl":
            child["purl"] = "pkg:cargo/other@1.0.12"
        elif mutation == "missing-component":
            records.remove(child)
        else:
            document["version"] = "1.39.0"
    graph = refresh_manifest(certificate_graph, path, document)
    assert "license-exception-drift" in exception_rules(graph)


@pytest.mark.parametrize("location", ["component", "distribution"])
@pytest.mark.parametrize(
    "fragment",
    [
        "Community Data License Agreement",
        "https://github.com/rustls/webpki-roots",
        "Mozilla trusted certificate authorities",
    ],
)
def test_certificate_data_requires_complete_notice(certificate_graph: Inventory, location: str, fragment: str) -> None:
    parent, child = certificate_graph.components
    path = certificate_graph.repo_root / (
        child.notices[0].path if location == "component" else "THIRD_PARTY_NOTICES.md"
    )
    text = path.read_text()
    assert fragment in text
    path.write_text(text.replace(fragment, "removed"))
    child = replace(
        child,
        notices=tuple(
            replace(e, sha256=sha256_hex(path.read_bytes())) if location == "component" else e for e in child.notices
        ),
    )
    assert "license-exception-notice" in exception_rules(replace(certificate_graph, components=(parent, child)))


@pytest.mark.parametrize("kind", ["software", "data"])
@pytest.mark.parametrize("expression", ["CDLA-Permissive-2.0", "MIT AND CDLA-Permissive-2.0"])
def test_certificate_authorization_does_not_cover_other_components(
    certificate_graph: Inventory, kind: str, expression: str
) -> None:
    parent, child = certificate_graph.components
    child = replace(
        child,
        component_id="unapproved",
        kind=kind,
        expression=expression,
        selected=expression,
        obligations=("MIT", "CDLA-Permissive-2.0"),
    )
    parent = replace(parent, native_inputs=(child.component_id,))
    assert "license-grant" in exception_rules(replace(certificate_graph, components=(parent, child)))


@pytest.mark.parametrize(
    "field,value,rule",
    [
        ("sha256", "0" * 64, "drift"),
        ("upstream_sha256", "0" * 64, "drift"),
        ("upstream_sha256", "", "drift"),
        ("unmodified", False, "modified"),
        ("version", "0.2.1", "identity"),
        ("name", "lookalike", "identity"),
        ("expression", "MIT", "identity"),
        ("expression", "MPL-1.1", "identity"),
        ("selected", "MIT", "identity"),
        ("source_url", "", "notice"),
        ("obligations", (), "identity"),
        ("notices", (), "notice"),
        ("kind", "data", "identity"),
    ],
)
def test_pinned_exception_rejects_component_drift(
    exception_graph: Inventory, field: str, value: object, rule: str
) -> None:
    parent, child = exception_graph.components
    child = replace(child, **{field: value})
    graph = replace(exception_graph, components=(parent, child))
    assert f"license-exception-{rule}" in exception_rules(graph)


@pytest.mark.parametrize("mutation", ["digest", "missing-hash", "version", "license", "missing-component", "parent"])
def test_pinned_exception_checks_supplier_sbom(exception_graph: Inventory, mutation: str) -> None:
    path = exception_graph.repo_root / NATIVE_MANIFEST
    data = json.loads(path.read_text())
    for sbom in data["sboms"]:
        records = sbom["document"]["components"]
        _mutate_exception_sbom(records, data, mutation)
    path.write_text(json.dumps(data))
    # Refresh the evidence digest: supplier content must be checked independently.
    components = tuple(
        replace(
            c,
            provenance=tuple(
                replace(e, sha256=sha256_hex(path.read_bytes())) if e.path == NATIVE_MANIFEST else e
                for e in c.provenance
            ),
        )
        for c in exception_graph.components
    )
    assert "license-exception-drift" in exception_rules(replace(exception_graph, components=components))


@pytest.mark.parametrize(
    "mutation", ["missing-parent", "wrong-parent-version", "missing-native-input", "missing-provenance"]
)
def test_pinned_exception_requires_temporal_parent(exception_graph: Inventory, mutation: str) -> None:
    parent, child = exception_graph.components
    if mutation == "missing-parent":
        parent = replace(parent, component_id="other")
        exception_graph = replace(exception_graph, roots=(("test", "distributed", ("other",)),))
    elif mutation == "wrong-parent-version":
        parent = replace(parent, version="1.39.0")
    elif mutation == "missing-native-input":
        parent = replace(parent, native_inputs=())
        exception_graph = replace(exception_graph, roots=(("test", "distributed", ("temporalio", OPTION_EXT)),))
    else:
        child = replace(child, provenance=())
    assert "license-exception-drift" in exception_rules(replace(exception_graph, components=(parent, child)))


@pytest.mark.parametrize("location", ["component", "distribution"])
@pytest.mark.parametrize("missing", ["license", "source", "version-source", "copyright"])
def test_pinned_exception_requires_full_shipped_notice(exception_graph: Inventory, location: str, missing: str) -> None:
    parent, child = exception_graph.components
    path = exception_graph.repo_root / (child.notices[0].path if location == "component" else "THIRD_PARTY_NOTICES.md")
    text = path.read_text()
    fragment = {
        "license": "Mozilla Public License",
        "source": "https://github.com/soc/option-ext",
        "version-source": "https://crates.io/crates/option-ext/0.2.0",
        "copyright": "Simon Ochsenreither",
    }[missing]
    assert fragment in text
    path.write_text(text.replace(fragment, "removed"))
    if location == "component":
        child = replace(
            child,
            notices=tuple(
                replace(e, sha256=sha256_hex(path.read_bytes())) if e.path == child.notices[0].path else e
                for e in child.notices
            ),
        )
    assert "license-exception-notice" in exception_rules(replace(exception_graph, components=(parent, child)))


@pytest.mark.parametrize("grant", ["MPL-2.0", "LGPL-3.0-only", "GPL-2.0-only", "AGPL-3.0-only"])
def test_exception_does_not_authorize_other_components(exception_graph: Inventory, grant: str) -> None:
    parent, child = exception_graph.components
    child = replace(child, component_id="unapproved", expression=grant, selected=grant, obligations=(grant,))
    parent = replace(parent, native_inputs=("unapproved",))
    assert "license-grant" in exception_rules(replace(exception_graph, components=(parent, child)))


@pytest.mark.parametrize(
    "mutation",
    [
        "unknown",
        "base",
        "id",
        "name",
        "version",
        "parent",
        "expression",
        "modified",
        "digest",
        "source",
        "notice",
        "authorization",
        "missing",
        "duplicate",
    ],
)
@pytest.mark.parametrize("index", [0, 1])
def test_exception_contract_is_closed_and_pinned(mutation: str, index: int) -> None:
    data = json.loads((ROOT / POLICY_PATH).read_text())
    assert len(data.get("authorized_exceptions", [])) == 2
    entry = data["authorized_exceptions"][index]
    changes = {
        "unknown": ("waiver", True),
        "base": ("allowed_configurations", ["base", "distributed"]),
        "id": ("component_id", "unapproved"),
        "name": ("name", "unapproved"),
        "version": ("version", "0.2.1"),
        "parent": ("parent_component_id", "other"),
        "expression": ("expression", "LGPL-3.0-only"),
        "modified": ("unmodified_required", False),
        "digest": ("expected_upstream_sha256", "0" * 64),
        "source": ("source_url", "https://example.com"),
        "notice": ("notice_required", False),
        "authorization": ("authorization_ref", "other"),
    }
    if mutation == "missing":
        del entry["unmodified_required"]
    elif mutation == "duplicate":
        data["authorized_exceptions"].append(dict(entry))
    else:
        field, value = changes[mutation]
        entry[field] = value
    with pytest.raises(InvalidInputError):
        validate_tooling_record(ROOT, data, POLICY_PATH)


def test_exception_requires_notice_bytes_in_observed_artifact(exception_graph: Inventory) -> None:
    from tools.license_inventory import Observed, ObservedComponent

    components = tuple(ObservedComponent(c.name, c.version, c.expression, ()) for c in exception_graph.components)
    # Presence alone is insufficient: this artifact contains a different notice.
    observed = Observed((), components, (("LICENSE", "0" * 64), ("THIRD_PARTY_NOTICES.md", "0" * 64)), ())
    result = evaluate_licenses(read_policy(ROOT), exception_graph, observed, configuration="distributed")
    assert "license-exception-notice" in {f.rule_id for f in result.failures}


@pytest.mark.parametrize("mutation", ["version", "edge", "project"])
def test_production_policy_reconciles_resolved_graph(monkeypatch: pytest.MonkeyPatch, mutation: str) -> None:
    from tools import check_tooling_artifact_policy as checker

    lock_path = ROOT / "implementations/python/uv.lock"
    project_path = ROOT / "implementations/python/pyproject.toml"
    original = Path.read_text
    lock_text = original(lock_path)
    project_text = original(project_path)
    if mutation == "version":
        lock_text = lock_text.replace('name = "typer"\nversion = "0.24.1"', 'name = "typer"\nversion = "0.24.2"')
    elif mutation == "edge":
        start = lock_text.index('name = "typer"\nversion =')
        lock_text = lock_text[:start] + lock_text[start:].replace('    { name = "click" },\n', "", 1)
    else:
        project_text = project_text.replace("dependencies = [", 'dependencies = [\n    "iniconfig",', 1)

    def read(path: Path, *args: object, **kwargs: object) -> str:
        if path == lock_path:
            return lock_text
        if path == project_path:
            return project_text
        return original(path, *args, **kwargs)

    monkeypatch.setattr(Path, "read_text", read)
    failures = checker.evaluate_tooling_artifact_policy(ROOT)
    assert any(
        f.rule_id in {"license-component-reconciliation", "license-edge-reconciliation", "license-authority"}
        for f in failures
    )


def test_lock_root_dependency_drift_is_refused(monkeypatch: pytest.MonkeyPatch) -> None:
    from tools.check_tooling_artifact_policy import evaluate_tooling_artifact_policy

    lock_path = ROOT / "implementations/python/uv.lock"
    original = Path.read_text
    text = original(lock_path)
    start = text.index('name = "openrae-sdl"\n')
    changed = text[:start] + text[start:].replace(
        "dependencies = [", 'dependencies = [\n    { name = "iniconfig" },', 1
    )

    def read(path: Path, *args: object, **kwargs: object) -> str:
        return changed if path == lock_path else original(path, *args, **kwargs)

    monkeypatch.setattr(Path, "read_text", read)
    assert any(f.rule_id.startswith("license-") for f in evaluate_tooling_artifact_policy(ROOT))


TARGETS = ("linux-x86_64-cp314", "linux-arm64-cp314", "macos-arm64-cp314")


@pytest.fixture
def native_graph(tmp_path: Path) -> Inventory:
    graph = read_inventory(ROOT)
    parent = next(c for c in graph.components if c.component_id == "cffi")
    records = (parent, *(c for c in graph.components if c.component_id in parent.native_inputs))
    paths = {e.path for c in records for e in (*c.notices, *c.provenance)}
    paths.update(f"implementations/tooling/python/smoke/{t}.wheelhouse-manifest.json" for t in TARGETS)
    for relative in paths:
        destination = tmp_path / relative
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(ROOT / relative, destination)
    return replace(
        graph,
        repo_root=tmp_path,
        components=records,
        edges=(),
        files=(),
        configurations=("base",),
        roots=tuple((p, "base", ("cffi",)) for p in graph.profiles),
    )


def native_rules(graph: Inventory, target: str, observed: Observed | None = None) -> set[str]:
    result = evaluate_licenses(
        read_policy(ROOT), graph, observed, profile=f"public-{target}-all-extras", configuration="base"
    )
    return {f.rule_id for f in result.failures}


def mutate_native_manifest(graph: Inventory, target: str, mutate: Callable[[dict[str, object]], None]) -> Inventory:
    parent = graph.components[0]
    for evidence in parent.provenance:
        if evidence.kind != "native-build-manifest":
            continue
        path = graph.repo_root / evidence.path
        data = json.loads(path.read_text())
        if data["target"] == target:
            mutate(data)
            path.write_text(json.dumps(data))
            return replace(
                graph,
                components=tuple(
                    replace(
                        c,
                        **{
                            field: tuple(
                                replace(e, sha256=sha256_hex(path.read_bytes())) if e.path == evidence.path else e
                                for e in getattr(c, field)
                            )
                            for field in ("notices", "provenance")
                        },
                    )
                    for c in graph.components
                ),
            )
    pytest.fail("missing target evidence")


@pytest.mark.parametrize("target", TARGETS[1:])
def test_native_x86_only_manifest_rejects_other_targets(native_graph: Inventory, target: str) -> None:
    records = tuple(
        replace(
            c,
            provenance=tuple(
                e
                for e in c.provenance
                if e.kind != "native-build-manifest"
                or json.loads((native_graph.repo_root / e.path).read_text())["target"] == TARGETS[0]
            ),
        )
        for c in native_graph.components
    )
    assert "license-native-provenance" in native_rules(replace(native_graph, components=records), target)


@pytest.mark.parametrize("target", TARGETS)
def test_native_complete_target_evidence_passes(native_graph: Inventory, target: str) -> None:
    assert native_rules(native_graph, target) == set()


@pytest.mark.parametrize("mutation", ["wheel", "binary", "missing-binary", "identity"])
def test_native_digest_drift_fails_closed(native_graph: Inventory, mutation: str) -> None:
    def mutate(data: dict[str, object]) -> None:
        if mutation == "wheel":
            data.setdefault("wheel_artifact", {})["sha256"] = "0" * 64
        elif mutation == "binary":
            data["binaries"][0]["sha256"] = "0" * 64
        elif mutation == "missing-binary":
            data["binaries"] = []
        else:
            data["component_id"] = "other"

    graph = mutate_native_manifest(native_graph, TARGETS[0], mutate)
    assert "license-native-provenance" in native_rules(graph, TARGETS[0])


@pytest.mark.parametrize("target", TARGETS)
@pytest.mark.parametrize("bad_digest", [False, True])
def test_native_observed_binary_digest_is_reconciled(native_graph: Inventory, target: str, bad_digest: bool) -> None:
    from tools.license_inventory import Observed

    for e in native_graph.components[0].provenance:
        if e.kind == "native-build-manifest":
            data = json.loads((native_graph.repo_root / e.path).read_text())
            if data["target"] == target:
                binaries = tuple(
                    (b["record_member"], "0" * 64 if bad_digest else b["sha256"]) for b in data["binaries"]
                )
                observed = Observed((), (), (), binaries)
                assert ("license-native-provenance" in native_rules(native_graph, target, observed)) == bad_digest
                return
    pytest.fail("missing target evidence")


@pytest.mark.parametrize("target", TARGETS)
@pytest.mark.parametrize("mutation", ["none", "digest", "other-platform"])
def test_native_observed_wheel_digest_is_reconciled(native_graph: Inventory, target: str, mutation: str) -> None:
    from tools.license_inventory import Observed

    lock = json.loads(
        (native_graph.repo_root / f"implementations/tooling/python/smoke/{target}.wheelhouse-manifest.json").read_text()
    )
    wheel = next(a for a in lock["artifacts"] if a["name"] == "cffi")
    filename = wheel["filename"]
    if mutation == "other-platform":
        other = TARGETS[0] if target != TARGETS[0] else TARGETS[1]
        other_lock = json.loads(
            (
                native_graph.repo_root / f"implementations/tooling/python/smoke/{other}.wheelhouse-manifest.json"
            ).read_text()
        )
        filename = next(a["filename"] for a in other_lock["artifacts"] if a["name"] == "cffi")
    observed = Observed((), (), (), (), ((filename, "0" * 64 if mutation == "digest" else wheel["sha256"]),))
    assert ("license-native-provenance" in native_rules(native_graph, target, observed)) == (mutation != "none")


@pytest.mark.parametrize("target", TARGETS)
def test_all_reviewed_native_components_pass_for_target(target: str) -> None:
    graph = read_inventory(ROOT)
    result = evaluate_licenses(
        read_policy(ROOT), graph, profile=f"public-{target}-all-extras", configuration="distributed"
    )
    assert result.failures == ()
    from tools.tooling_artifact_policy_common import MAX_JSON_BYTES

    manifests = {e.path for c in graph.components for e in c.provenance if e.kind == "native-build-manifest"}
    assert len(manifests) == 39
    assert all((ROOT / path).stat().st_size <= MAX_JSON_BYTES for path in manifests)


@pytest.mark.parametrize("expression", ["NOASSERTION", "NONE", "UNKNOWN", "MIT OR", "MIT AND NOASSERTION"])
def test_isolated_tool_requires_resolved_grant(expression: str) -> None:
    tool = replace(
        component(expression, expression), component_id="isolated", scope="tool", execution_boundary="CI only"
    )
    result = evaluate_licenses(read_policy(ROOT), inventory(component(), tool))
    assert "license-tool-grant-evidence" in {f.rule_id for f in result.failures}


def test_tool_output_overlapping_consumer_source_is_rejected() -> None:
    tool = replace(
        component(), component_id="isolated", scope="tool", execution_boundary="CI only", outputs=("packages/runtime",)
    )
    graph = replace(inventory(component(), tool), files=(("packages/runtime/startup.pth", "0" * 64, "root"),))
    result = evaluate_licenses(read_policy(ROOT), graph)
    assert "license-tool-leakage" in {f.rule_id for f in result.failures}


def test_build_tool_without_reviewed_grant_fails_even_with_empty_outputs() -> None:
    graph = read_inventory(ROOT)
    graph = replace(
        graph,
        components=tuple(
            replace(c, notices=(), provenance=(), outputs=()) if c.component_id == "tooling-python:hatchling" else c
            for c in graph.components
        ),
    )
    result = evaluate_licenses(read_policy(ROOT), graph, profile=graph.profiles[0], configuration="base")
    assert "license-tool-build-grant" in {f.rule_id for f in result.failures}


@pytest.fixture
def supplier_checkout(tmp_path: Path) -> Inventory:
    graph = read_inventory(ROOT)
    for directory in ("licenses", "python/smoke"):
        shutil.copytree(ROOT / "implementations/tooling" / directory, tmp_path / "implementations/tooling" / directory)
    shutil.copyfile(ROOT / "THIRD_PARTY_NOTICES.md", tmp_path / "THIRD_PARTY_NOTICES.md")
    return replace(graph, repo_root=tmp_path, files=())


def refresh_manifest(graph: Inventory, path: Path, document: dict[str, object]) -> Inventory:
    path.write_text(json.dumps(document))
    relative = path.relative_to(graph.repo_root).as_posix()

    def refreshed(entries: tuple[Evidence, ...]) -> tuple[Evidence, ...]:
        return tuple(replace(e, sha256=sha256_hex(path.read_bytes())) if e.path == relative else e for e in entries)

    return replace(
        graph,
        components=tuple(
            replace(c, provenance=refreshed(c.provenance), notices=refreshed(c.notices)) for c in graph.components
        ),
    )


@pytest.mark.parametrize("target", ["linux-x86_64-cp314", "linux-arm64-cp314", "macos-arm64-cp314"])
@pytest.mark.parametrize(
    "expression",
    ["LGPL-3.0-only", "GPL-2.0-only", "MPL-2.0", "Apache-2.0 OR GPL-2.0-only", "MIT OR Apache-2.0", "UNKNOWN", None],
)
def test_every_supplier_sbom_component_requires_review(
    supplier_checkout: Inventory, target: str, expression: str | None
) -> None:
    graph = supplier_checkout
    profile = f"public-{target}-all-extras"
    assert not any(
        f.path == "blake3"
        for f in evaluate_licenses(read_policy(ROOT), graph, profile=profile, configuration="distributed").failures
    )
    directory = graph.repo_root / "implementations/tooling/licenses/native-builds"
    path = directory / ("blake3-1.0.9.json" if target == "linux-x86_64-cp314" else target + "/blake3-1.0.9.json")
    document = json.loads(path.read_text())
    component = {"name": "unreviewed", "version": "1", "purl": "pkg:cargo/unreviewed@1"}
    if expression is not None:
        component["licenses"] = [{"expression": expression}]
    document["sboms"][0]["document"]["components"].append(component)
    graph = refresh_manifest(graph, path, document)
    failures = evaluate_licenses(read_policy(ROOT), graph, profile=profile, configuration="distributed").failures
    assert any(f.rule_id == "license-native-provenance" and f.path == "blake3" for f in failures)


@pytest.mark.parametrize("target", ["linux-x86_64-cp314", "linux-arm64-cp314", "macos-arm64-cp314"])
@pytest.mark.parametrize("name", ["option-ext", "webpki-root-certs"])
def test_exception_binds_exact_evaluated_target(supplier_checkout: Inventory, target: str, name: str) -> None:
    graph = supplier_checkout
    profile = f"public-{target}-all-extras"
    assert not any(
        f.rule_id.startswith("license-exception-")
        for f in evaluate_licenses(read_policy(ROOT), graph, profile=profile, configuration="distributed").failures
    )
    directory = graph.repo_root / "implementations/tooling/licenses/native-builds"
    path = directory / (
        "temporalio-1.38.0.json" if target == "linux-x86_64-cp314" else target + "/temporalio-1.38.0.json"
    )
    document = json.loads(path.read_text())
    child = next(c for c in document["sboms"][0]["document"]["components"] if c["name"] == name)
    child["hashes"][0]["content"] = "0" * 64
    graph = refresh_manifest(graph, path, document)
    assert "license-exception-drift" in {
        f.rule_id
        for f in evaluate_licenses(read_policy(ROOT), graph, profile=profile, configuration="distributed").failures
    }


@pytest.mark.parametrize("name", ["cffi", "pygments", "python-dateutil", "sse-starlette", "univers"])
def test_all_declared_legal_files_required_by_policy(name: str) -> None:
    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == name)
    missing = replace(record, notices=tuple(e for e in record.notices if "AUTHOR" not in e.path))
    graph = replace(graph, components=tuple(missing if c == record else c for c in graph.components))
    assert any(
        f.rule_id == "license-supplier-legal-evidence" and f.path == name
        for f in evaluate_licenses(read_policy(ROOT), graph).failures
    )


@pytest.mark.parametrize(
    "mutation",
    ["license", "legacy-license", "classifier", "declaration", "missing-authors", "missing-license", "altered"],
)
def test_same_version_wheel_legal_evidence_fails_closed(tmp_path: Path, mutation: str) -> None:
    import zipfile

    from tools.license_runtime import reconcile_dependency_wheels

    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == "pygments")
    metadata_path = next(e.path for e in record.provenance if e.kind == "supplier-metadata")
    base = Path(metadata_path).parent
    files = {Path(e.path).relative_to(base).as_posix(): (ROOT / e.path).read_bytes() for e in record.notices}
    files["METADATA"] = (ROOT / metadata_path).read_bytes()
    wheel = tmp_path / f"pygments-{record.version}-py3-none-any.whl"

    def write() -> None:
        with zipfile.ZipFile(wheel, "w") as archive:
            for name, payload in files.items():
                archive.writestr(f"pygments-{record.version}.dist-info/" + name, payload)

    write()
    assert reconcile_dependency_wheels(graph, [wheel])
    if mutation in {"license", "legacy-license", "classifier", "declaration"}:
        field = {
            "license": b"License-Expression",
            "legacy-license": b"License",
            "classifier": b"Classifier",
            "declaration": b"License-File",
        }[mutation]
        files["METADATA"] = field + b": LGPL-3.0-only\n" + files["METADATA"]
    elif mutation.startswith("missing"):
        del files["licenses/AUTHORS" if mutation == "missing-authors" else "licenses/LICENSE"]
    else:
        files["licenses/AUTHORS"] += b"altered notice"
    write()
    with pytest.raises(InvalidInputError):
        reconcile_dependency_wheels(graph, [wheel])


@pytest.mark.parametrize("name", ["cffi", "websockets"])
@pytest.mark.parametrize("target", TARGETS)
@pytest.mark.parametrize("mutation", ["flag", "inputs", "manifests", "all"])
def test_locked_native_dependency_cannot_remove_review(name: str, target: str, mutation: str) -> None:
    graph = read_inventory(ROOT)
    changes = _removed_native_review(graph, name, mutation)
    graph = replace(
        graph, components=tuple(replace(c, **changes) if c.component_id == name else c for c in graph.components)
    )
    failures = evaluate_licenses(
        read_policy(ROOT), graph, profile=f"public-{target}-all-extras", configuration="distributed"
    ).failures
    assert any(f.rule_id == "license-native-provenance" and f.path == name for f in failures)


@pytest.mark.parametrize(
    "name,rule", [("pygments", "license-supplier-mismatch"), ("native:watchfiles:notify", "license-native-provenance")]
)
@pytest.mark.parametrize("target", TARGETS)
def test_inventory_cannot_replace_supplier_or_native_grant(name: str, rule: str, target: str) -> None:
    graph = read_inventory(ROOT)
    graph = replace(
        graph,
        components=tuple(
            replace(c, expression="MIT", selected="MIT", obligations=("MIT",)) if c.component_id == name else c
            for c in graph.components
        ),
    )
    failures = evaluate_licenses(
        read_policy(ROOT), graph, profile=f"public-{target}-all-extras", configuration="distributed"
    ).failures
    assert any(f.rule_id == rule for f in failures)


@pytest.mark.parametrize("mutation", ["expression", "selected"])
def test_native_input_grants_match_manifest(mutation: str) -> None:
    graph = read_inventory(ROOT)
    graph = replace(
        graph,
        components=tuple(
            replace(c, **{mutation: "MIT"}) if c.component_id == "native:watchfiles:notify" else c
            for c in graph.components
        ),
    )
    assert "license-native-provenance" in native_rules(graph, TARGETS[0])


@pytest.mark.parametrize("tag", ["py3-none-any", "cp314-cp314-manylinux_2_28_x86_64"])
def test_observed_binary_requires_native_even_without_platform_tag(tmp_path: Path, tag: str) -> None:
    import zipfile

    from tools.license_runtime import reconcile_dependency_wheels

    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == "pygments")
    entry = next(e for e in record.provenance if e.kind == "supplier-metadata")
    base = Path(entry.path).parent
    wheel = tmp_path / f"pygments-{record.version}-{tag}.whl"
    with zipfile.ZipFile(wheel, "w") as archive:
        archive.writestr(f"pygments-{record.version}.dist-info/METADATA", (ROOT / entry.path).read_bytes())
        for notice in record.notices:
            archive.writestr(
                f"pygments-{record.version}.dist-info/" + Path(notice.path).relative_to(base).as_posix(),
                (ROOT / notice.path).read_bytes(),
            )
        archive.writestr("pygments/speedups.so", b"compiled binary")
    with pytest.raises(InvalidInputError, match="license-native-provenance"):
        reconcile_dependency_wheels(graph, [wheel])


def test_legacy_supplier_requires_reviewed_normalization() -> None:
    graph = read_inventory(ROOT)
    policy = replace(read_policy(ROOT), aliases=())
    result = evaluate_licenses(policy, graph, profile=graph.profiles[0], configuration="distributed")
    assert any(f.rule_id == "license-supplier-mismatch" and f.path == "h11" for f in result.failures)


def test_native_observation_rejects_unexpected_binary(native_graph: Inventory) -> None:
    from tools.license_inventory import Observed

    parent = native_graph.components[0]
    manifest = json.loads(
        (
            native_graph.repo_root / next(e.path for e in parent.provenance if e.kind == "native-build-manifest")
        ).read_text()
    )
    filename = manifest["wheel_artifact"]["filename"]
    binaries = tuple((filename + "/" + b["record_member"], b["sha256"]) for b in manifest["binaries"])
    observed = Observed((), (), (), binaries + ((filename + "/unexpected.so", "0" * 64),))
    assert "license-native-provenance" in native_rules(native_graph, manifest["target"], observed)


@pytest.mark.parametrize("target", TARGETS)
def test_platform_wheel_audit_covers_every_consumer(target: str) -> None:
    from tools.license_runtime import locked_platform_dependencies

    graph = read_inventory(ROOT)
    names = locked_platform_dependencies(graph, f"public-{target}-all-extras")
    assert len(names) == 16
    tools = {"charset-normalizer", "coverage", "markupsafe"}
    for name in names:
        record = next(c for c in graph.components if c.name == name)
        if name in tools:
            assert record.scope == "tool"
            assert record.execution_boundary
            assert not record.outputs
            assert not record.paths
        else:
            assert record.scope == "consumer"
            assert record.native
            assert record.native_inputs
            assert len([e for e in record.provenance if e.kind == "native-build-manifest"]) == 3


def test_runtime_replay_rejects_inventory_supplier_grant_substitution() -> None:
    from tools.license_runtime import reviewed_legal_evidence, validate_dependency_legal_evidence

    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == "pygments")
    evidence = {record.name: reviewed_legal_evidence(graph, record)}
    changed = replace(record, expression="MIT", selected="MIT", obligations=("MIT",))
    graph = replace(graph, components=tuple(changed if c == record else c for c in graph.components))
    with pytest.raises(InvalidInputError, match="license-supplier-mismatch"):
        validate_dependency_legal_evidence(graph, {record.name: record.version}, evidence)


def test_cryptography_manifest_uses_pinned_wheel_binary() -> None:
    """The manylinux2014 pin must not carry a different wheel build's binary."""
    manifest = json.loads(
        (ROOT / "implementations/tooling/licenses/native-builds/cryptography-50.0.0.json").read_text()
    )
    binary = manifest["binaries"][0]
    assert binary["size"] == 14266112
    assert binary["sha256"] == "895932bb26864b1af6088da5c85a890651b0700978e2141f58050950adf692e4"


@pytest.mark.parametrize("target", TARGETS)
def test_cached_native_wheels_match_exact_manifests(target: str) -> None:
    """Inspect bytes without loading foreign-platform native libraries."""
    import os
    import zipfile

    from tools.license_runtime import reconcile_native_wheel

    directory = os.environ.get("RAES_NATIVE_WHEELHOUSE")
    if not directory:
        pytest.skip("set RAES_NATIVE_WHEELHOUSE to inspect pinned supplier wheels")
    graph = read_inventory(ROOT)
    policy = read_policy(ROOT)
    inspected = 0
    for record in graph.components:
        if not record.native:
            continue
        for entry in record.provenance:
            if entry.kind != "native-build-manifest":
                continue
            manifest = json.loads((ROOT / entry.path).read_text())
            if manifest["target"] != target:
                continue
            wheel = Path(directory) / manifest["wheel_artifact"]["filename"]
            if not wheel.is_file():
                continue
            with zipfile.ZipFile(wheel) as archive:
                reconcile_native_wheel(graph, record, wheel, archive, policy)
            inspected += 1
    if not inspected:
        pytest.skip(f"no cached wheels for {target}")


@pytest.mark.parametrize("target", TARGETS)
def test_target_supplier_metadata_is_exactly_pinned(target: str) -> None:
    from tools.license_runtime import reviewed_legal_evidence, validate_dependency_legal_evidence

    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == "z3-solver")
    manifest = next(
        json.loads((ROOT / e.path).read_text())
        for e in record.provenance
        if e.kind == "native-build-manifest" and json.loads((ROOT / e.path).read_text())["target"] == target
    )
    profile = f"public-{target}-all-extras"
    evidence = reviewed_legal_evidence(graph, record, wheel_filename=manifest["wheel_artifact"]["filename"])
    assert evidence["metadata_sha256"] == manifest["supplier_metadata"]["sha256"]
    validate_dependency_legal_evidence(graph, {record.name: record.version}, {record.name: evidence}, profile=profile)
    evidence["metadata_sha256"] = "0" * 64
    with pytest.raises(InvalidInputError, match="differs from reviewed inventory"):
        validate_dependency_legal_evidence(
            graph, {record.name: record.version}, {record.name: evidence}, profile=profile
        )


def test_macos_wheel_legal_evidence_uses_target_manifest(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    import zipfile

    from tools import license_runtime

    graph = read_inventory(ROOT)
    record = next(c for c in graph.components if c.name == "z3-solver")
    manifest = json.loads(
        (ROOT / "implementations/tooling/licenses/native-builds/macos-arm64-cp314/z3-solver-4.16.0.0.json").read_text()
    )
    wheel = tmp_path / manifest["wheel_artifact"]["filename"]
    metadata = manifest["supplier_metadata"]
    prefix = metadata["record_member"].removesuffix("METADATA")
    reviewed = license_runtime.reviewed_legal_evidence(graph, record)
    with zipfile.ZipFile(wheel, "w") as archive:
        archive.writestr(metadata["record_member"], metadata["text"])
        for notice in record.notices:
            if notice.kind == "supplier-license":
                archive.writestr(prefix + Path(notice.path).name, (ROOT / notice.path).read_bytes())
    # This fixture isolates legal evidence; native binary reconciliation has
    # separate exact-artifact tests and is unchanged by the metadata selection.
    monkeypatch.setattr(license_runtime, "reconcile_native_wheel", lambda *_: None)
    evidence = license_runtime.reconcile_dependency_wheels(graph, [wheel])[record.name]
    assert evidence["metadata"] == reviewed["metadata"]
    assert evidence["metadata_sha256"] != reviewed["metadata_sha256"]
    assert evidence["metadata_sha256"] == metadata["sha256"]


def _removed_native_review(graph: Inventory, name: str, mutation: str) -> dict[str, object]:
    changes = {}
    if mutation in {"flag", "all"}:
        changes["native"] = False
    if mutation in {"inputs", "all"}:
        changes["native_inputs"] = ()
    if mutation in {"manifests", "all"}:
        record = next(c for c in graph.components if c.component_id == name)
        changes["provenance"] = tuple(e for e in record.provenance if e.kind != "native-build-manifest")
    return changes


def _mutate_exception_sbom(records: list[dict[str, object]], data: dict[str, object], mutation: str) -> None:
    child = next(c for c in records if c.get("name") == "option-ext")
    if mutation == "digest":
        child["hashes"][0]["content"] = "0" * 64
    elif mutation == "missing-hash":
        child.pop("hashes")
    elif mutation == "version":
        child["version"] = "0.2.1"
    elif mutation == "license":
        child["licenses"] = [{"expression": "MIT"}]
    elif mutation == "missing-component":
        records.remove(child)
    else:
        data["version"] = "1.39.0"


def test_artifact_checks_every_component() -> None:
    from tools.license_inventory import ObservedComponent

    root = component()
    child = replace(component(), component_id="child", name="child")
    graph = inventory(root, child, edges=(Edge("root", "child", "test", "base", "runtime"),))
    observed = Observed(
        (),
        (ObservedComponent("example", "1", "MIT", ("child",)), ObservedComponent("child", "1", "GPL-2.0-only", ())),
        (),
        (),
    )
    result = evaluate_licenses(read_policy(ROOT), graph, observed, profile="test", configuration="base")
    assert "license-metadata" in {failure.rule_id for failure in result.failures}
