"""Numeric bindings reproduce selected fields after canonical snapshot readback."""

import json

import pytest
from raes import SDLError, SDLInstantiationError, instantiate_scenario, parse_sdl, parse_sdl_file
from raes.canonical import InstantiatedScenarioSnapshot, canonical_instantiated_sdl_bytes
from raes.parameter_derivations import capture_parameter_derivation, finite_derivation_image
from raes.semantic_revisions import read_versioned_sdl, source_byte_digest
from raes.variables import Variable
from raes_contracts.digests import sha256_digest


def numeric_source(spelling, *, finite=False):
    domain = ", allowed_values: [1.0, 1.5]" if finite else ""
    return (
        "name: example\nvariables: {v: {type: number, default: " + spelling + domain + "}}\n"
        "nodes: {box: {type: compute, runtime: {software_components: "
        '[{component_id: c, name: demo, model: "model-${v}-${v}"}]}}}\n'
    )


@pytest.mark.parametrize(
    "spelling,rendered", [("1", "1"), ("1.0", "1"), ("1e0", "1"), ("1.5", "1.5"), ("-0.0", "0"), ("1e-6", "0.000001")]
)
@pytest.mark.parametrize(
    "mode", ["root-default", "root-provided", "module-default", "module-provided", "nested-module-default"]
)
def test_numeric_snapshot_readback(tmp_path, spelling, rendered, mode):
    source = numeric_source(spelling)
    node = "box"
    parameters = None
    if "module" in mode:
        (tmp_path / "child.yaml").write_text(
            source + "module: {id: example/child, version: 1.0.0, parameters: [v], exports: {nodes: [box]}}\n"
        )
        parameter = ", parameters: {v: " + spelling + "}" if mode.endswith("provided") else ""
        root = tmp_path / "root.yaml"
        root.write_text("name: root\nimports: [{path: child.yaml, namespace: lib" + parameter + "}]\n")
        if mode.startswith("nested"):
            (tmp_path / "wrapper.yaml").write_text(
                "name: wrapper\nmodule: {id: example/wrapper, version: 1.0.0, exports: {nodes: [lib.box]}}\n"
                "imports: [{path: child.yaml, namespace: lib}]\n"
            )
            root.write_text("name: root\nimports: [{path: wrapper.yaml, namespace: outer}]\n")
        authored = parse_sdl_file(root)
        node = "outer.lib.box" if mode.startswith("nested") else "lib.box"
    else:
        authored = parse_sdl(source)
        if mode.endswith("provided"):
            parameters = {"v": json.loads(spelling)}
    instance = instantiate_scenario(authored, parameters=parameters)
    sealed = canonical_instantiated_sdl_bytes(instance)
    restored = InstantiatedScenarioSnapshot.model_validate_json(sealed).scenario
    assert restored.nodes[node].runtime.software_components[0].model == f"model-{rendered}-{rendered}"
    assert sha256_digest(canonical_instantiated_sdl_bytes(restored)) == sha256_digest(sealed)


@pytest.mark.parametrize("tamper", ["field", "binding", "type", "pointer"])
def test_numeric_derivation_tampering_is_refused(tamper):
    snapshot = json.loads(canonical_instantiated_sdl_bytes(instantiate_scenario(parse_sdl(numeric_source("1.0")))))
    scenario = snapshot["scenario"]
    provenance = scenario["instantiation_provenance"]
    if tamper == "field":
        scenario["nodes"]["box"]["runtime"]["software_components"][0]["model"] = "model-1.0-1.0"
    elif tamper == "binding":
        provenance["bindings"][0]["value"] = 1.5
    elif tamper == "type":
        provenance["bindings"][0]["value"] = True
    else:
        provenance["parameter_derivations"][0]["field_pointer"] = "/nodes/box/runtime/software_components/0/name"
    with pytest.raises(ValueError):
        InstantiatedScenarioSnapshot.model_validate(snapshot)


def test_numeric_images_and_whole_field_types():
    variable = Variable(type="number", default=1.0, allowed_values=[1.0, 1.5])
    derived = capture_parameter_derivation(
        field_pointer="/nodes/box/runtime/software_components/0/model",
        value="model-${v}-${v}",
        variables={"v": variable},
    )
    assert finite_derivation_image(derived) == ("model-1-1", "model-1.5-1.5")
    variable = Variable(type="number", default=1.5)
    whole = capture_parameter_derivation(
        field_pointer="/nodes/box/runtime/software_components/0/model", value="${v}", variables={"v": variable}
    )
    assert whole.resolve({("v",): 1.5}) == 1.5
    assert isinstance(whole.resolve({("v",): 1.5}), float)
    authored = parse_sdl(numeric_source("1.5").replace("model-${v}-${v}", "${v}"))
    with pytest.raises(SDLInstantiationError):
        instantiate_scenario(authored)


@pytest.mark.parametrize("spelling", ["1e20", "9007199254740992.0"])
@pytest.mark.parametrize("finite", [False, True])
def test_unstable_numeric_domain_refused_before_instance(spelling, finite):
    source = numeric_source(spelling)
    if finite:
        source = numeric_source("1.0").replace("default: 1.0", "default: 1.0, allowed_values: [1.0, " + spelling + "]")
    with pytest.raises(SDLError):
        instantiate_scenario(parse_sdl(source))


def test_revision_cutover_and_value_based_authored_identity():
    from raes.canonical import canonical_sdl_digest

    identities = [canonical_sdl_digest(parse_sdl(numeric_source(v))).value for v in ("1", "1.0", "1e0")]
    assert len(set(identities)) == 1
    assert len({source_byte_digest(numeric_source(v)) for v in ("1", "1.0", "1e0")}) == 3
    old = "semantic_revision: raes-progressive-semantics/v1\n" + numeric_source("1e-6")
    with pytest.raises(SDLError):
        parse_sdl(old)
    adopted = old.replace("raes-progressive-semantics/v1", "raes-progressive-semantics/v2").replace(
        "model-${v}-${v}", "model-1e-06-1e-06"
    )
    current = read_versioned_sdl(adopted).scenario
    instance = instantiate_scenario(current)
    assert instance.nodes["box"].runtime.software_components[0].model == "model-1e-06-1e-06"
    assert instance.semantic_revision == "raes-progressive-semantics/v2"


@pytest.mark.parametrize("kind,value,rendered", [("boolean", "true", "True"), ("string", '"1.0"', "1.0")])
def test_non_numeric_interpolation_unchanged(kind, value, rendered):
    source = numeric_source(value).replace("type: number", f"type: {kind}")
    instance = instantiate_scenario(parse_sdl(source))
    assert instance.nodes["box"].runtime.software_components[0].model == f"model-{rendered}-{rendered}"


@pytest.mark.parametrize("whole", [False, True])
def test_finite_domains_are_bound_by_snapshot_identity(whole):
    source = numeric_source("1.0", finite=True)
    if whole:
        source = 'name: example\nvariables: {v: {type: string, default: linux, allowed_values: [linux]}}\nnodes: {box: {type: compute, os: "${v}"}}\n'
    sealed = canonical_instantiated_sdl_bytes(instantiate_scenario(parse_sdl(source)))
    trusted_digest = sha256_digest(sealed)
    payload = json.loads(sealed)
    provenance = payload["scenario"]["instantiation_provenance"]
    if whole:
        provenance["capability_constraints"][0]["allowed_values"].append("windows")
    else:
        for segment in provenance["parameter_derivations"][0]["segments"]:
            if segment["kind"] == "parameter":
                segment["allowed_values"].append(2)
    # A consistent new artifact is not proof of the old source's authorship.
    restored = InstantiatedScenarioSnapshot.model_validate(payload).scenario
    assert sha256_digest(canonical_instantiated_sdl_bytes(restored)) != trusted_digest
