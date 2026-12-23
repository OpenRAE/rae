"""Guest wall clock authoring, plan publication, and backend admission."""

import json
from copy import deepcopy
from dataclasses import replace
from pathlib import Path

import pytest
from jsonschema import Draft202012Validator
from paths import REPO_ROOT
from pydantic import ValidationError
from raes import parse_sdl, parse_sdl_file, select_scenario_family
from raes._errors import SDLInstantiationError, SDLParseError, SDLValidationError
from raes.language_service import language_completions, language_references
from raes.scenario import InstantiatedScenario
from raes_backend_protocols.manifest import (
    backend_manifest_from_v2_model,
    backend_manifest_payload,
    backend_manifest_v2_model,
)
from raes_backend_stubs.manifest import create_stub_manifest
from raes_backend_stubs.stubs import StubProvisioner, create_stub_target
from raes_contracts.contracts import BackendManifestV2Model, LiteralBindingValueModel, ProvisioningPlanModel
from raes_contracts.contracts.plan_projection import (
    planned_provisioning_resources,
    provisioning_plan_digest,
    provisioning_plan_model,
)
from raes_contracts.planning import ChangeAction, PlanScope
from raes_contracts.runtime_state import RuntimeSnapshot
from raes_processor.compiler import compile_scenario_runtime_model
from raes_processor.compiler.time_model import time_model_contract_model
from raes_processor.planner import plan
from raes_processor.planner.realization_preparation import prepared_realization_violation
from raes_processor.reconciliation_demonstration import planned_state_snapshot
from raes_runtime.control_plane import RuntimeControlPlane
from raes_runtime.control_plane_api_models import _provisioning_plan
from raes_runtime.manager import RuntimeManager

_ADDRESS = "provision.node.workstation"
_CLOCK = "time.clock.guest"
_MAPPING = "time.mapping.real-to-guest"
_SOURCE = "time.domain.real"
_DOMAIN = "time.domain.guest"
_CAPABILITY = "supports_guest_wall_clock"
_BINDING = "    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}\n"
_YAML = """
name: guest-clock
variables:
  guest_offset: {type: integer, default: -120}
nodes:
  workstation:
    type: compute
    resources: {ram: 1 GiB, cpu: 1}
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
infrastructure:
  workstation: {count: 1}
time_domains:
  real:
    kind: wall_clock
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: unix
    visibility: runtime_only
    description: Real time in Unix seconds
  guest:
    kind: wall_clock
    tick_period_seconds: {numerator: 1, denominator: 1}
    epoch: unix
    visibility: participant_visible
    description: Guest time in Unix seconds
clocks:
  guest:
    time_domain_ref: guest
    authority_kind: backend
    authority_ref: apparatus.guest-clock
    monotonicity: non_decreasing
    description: Clock that the guest follows
time_domain_mappings:
  real-to-guest:
    source_domain_ref: real
    target_domain_ref: guest
    mapping_kind: affine_rational
    scale: {numerator: 1, denominator: 1}
    offset_ticks: "${guest_offset}"
    description: Boot offset in guest ticks
time_progression_policies:
  guest-policy:
    clock_ref: guest
    advancement_mode: real_time
    synchronization_mode: authority
    reset_behavior: unsupported
    replay_behavior: unsupported
    description: Let the clock authority advance guest time
"""
_LITERAL = _YAML.replace('"${guest_offset}"', "-120")
_UNBOUND = _LITERAL.replace(_BINDING, "")


def _manifest_payload():
    return backend_manifest_v2_model(create_stub_manifest(with_time=True)).model_dump(mode="json", exclude_none=True)


def _manifest(support=None):
    payload = _manifest_payload()
    if support is not None:
        payload["capabilities"]["provisioner"][_CAPABILITY] = support
    return backend_manifest_from_v2_model(BackendManifestV2Model.model_validate(payload))


def _node(items):
    return next(item for item in items if item.address == _ADDRESS)


@pytest.fixture(scope="module")
def plan_schema():
    schema = REPO_ROOT / "contracts" / "schemas" / "plans" / "provisioning-plan-v1.json"
    return Draft202012Validator(json.loads(schema.read_text(encoding="utf-8")))


def test_variable_offsets_survive_planning_publication_and_wire_admission(plan_schema):
    scenario = parse_sdl(_YAML)
    scope = PlanScope(run_id="guest-clock-run")
    manifest = _manifest(True)
    prepared_manifest = create_stub_manifest(with_time=True, with_realization_envelope=True)
    prepared_manifest = replace(prepared_manifest, provisioner=manifest.provisioner)
    snapshot = RuntimeSnapshot()
    digests = []
    for offset in (-120, 45):
        compiled = compile_scenario_runtime_model(scenario, parameters={"guest_offset": offset})
        execution = plan(compiled, manifest, snapshot, scope=scope)
        assert execution.is_valid, execution.diagnostics
        provisioning = execution.provisioning
        assert prepared_realization_violation(provisioning, provisioning, prepared_manifest) is None

        published_json = provisioning_plan_model(provisioning).model_dump_json(exclude_none=True)
        plan_schema.validate(json.loads(published_json))
        restored = _provisioning_plan(ProvisioningPlanModel.model_validate_json(published_json))
        assert restored.run_id == scope.run_id
        resource = _node(planned_provisioning_resources(restored))
        assert resource.payload["spec"]["node"]["guest_wall_clock"] == {
            "clock_ref": "guest",
            "mapping_ref": "real-to-guest",
        }
        request = resource.payload["guest_wall_clock"]
        assert request["clock"]["address"] == _CLOCK
        assert request["clock"]["time_domain_address"] == request["domain"]["address"] == _DOMAIN
        assert request["domain"]["epoch"] == "unix"
        assert request["progression_policy"]["clock_address"] == _CLOCK
        assert request["source_domain"]["address"] == request["mapping"]["source_domain_address"] == _SOURCE
        assert request["mapping"]["target_domain_address"] == _DOMAIN
        assert request["mapping"]["address"] == _MAPPING
        assert type(request["mapping"]["offset_ticks"]) is int
        assert request["mapping"]["offset_ticks"] == offset
        digest = provisioning_plan_digest(restored)
        assert digest == provisioning_plan_digest(provisioning)
        digests.append(digest)
    assert digests[0] != digests[1]


@pytest.mark.parametrize("support", [None, False], ids=["omitted", "disabled"])
def test_bound_node_requires_explicit_manifest_support(support):
    compiled = compile_scenario_runtime_model(parse_sdl(_LITERAL))
    execution = plan(compiled, _manifest(support))

    assert not execution.is_valid
    diagnostic = next(item for item in execution.diagnostics if item.code == "provisioner.guest-wall-clock-unsupported")
    assert diagnostic.is_error
    assert diagnostic.address == _ADDRESS
    assert _CAPABILITY in diagnostic.message


def test_unbound_node_plans_with_legacy_manifest():
    execution = plan(compile_scenario_runtime_model(parse_sdl(_UNBOUND)), _manifest())

    assert execution.is_valid, execution.diagnostics
    operation = _node(execution.provisioning.operations)
    assert "guest_wall_clock" not in operation.payload
    assert "guest_wall_clock" not in operation.payload["spec"]["node"]


def test_manifest_defaults_false_without_changing_canonical_payload():
    omitted = backend_manifest_payload(_manifest())
    disabled = backend_manifest_payload(_manifest(False))
    enabled = backend_manifest_payload(_manifest(True))

    assert omitted == disabled
    assert _CAPABILITY not in omitted["capabilities"]["provisioner"]
    assert enabled["capabilities"]["provisioner"][_CAPABILITY] is True


def test_manifest_rejects_nonboolean_support():
    with pytest.raises(ValidationError) as caught:
        _manifest("true")

    (error,) = caught.value.errors()
    assert error["loc"] == ("capabilities", "provisioner", _CAPABILITY)
    assert error["type"] == "bool_type"


def test_undeclared_clock_identifies_the_node_field_and_reference():
    source = _LITERAL.replace("clock_ref: guest, mapping_ref:", "clock_ref: missing-clock, mapping_ref:")
    with pytest.raises(SDLValidationError) as caught:
        parse_sdl(source)

    assert any(
        "nodes.workstation.guest_wall_clock.clock_ref" in error and "missing-clock" in error
        for error in caught.value.errors
    )


@pytest.mark.parametrize(
    "source",
    [
        pytest.param(
            _LITERAL.replace(
                "source_domain_ref: real\n    target_domain_ref: guest",
                "source_domain_ref: guest\n    target_domain_ref: real",
            ),
            id="reversed-mapping",
        ),
        pytest.param(_LITERAL.replace("authority_kind: backend", "authority_kind: system"), id="non-backend-mapped"),
        pytest.param(
            _LITERAL.replace("authority_kind: backend", "authority_kind: runtime").replace(
                ", mapping_ref: real-to-guest", ""
            ),
            id="runtime-unmapped",
        ),
        pytest.param(
            _LITERAL.replace(
                "infrastructure:",
                "  peer:\n    type: compute\n    guest_wall_clock: {clock_ref: guest}\ninfrastructure:",
                1,
            ),
            id="conflicting-mapped-and-unmapped-guests",
        ),
    ],
)
def test_invalid_authored_binding_identifies_guest_wall_clock(source):
    with pytest.raises(SDLValidationError, match=r"nodes\.(workstation|peer)\.guest_wall_clock"):
        parse_sdl(source)


def test_switch_cannot_bind_guest_wall_clock():
    source = _LITERAL.replace("type: compute\n    resources: {ram: 1 GiB, cpu: 1}", "type: switch")
    with pytest.raises(SDLParseError, match=r"(?i)(switch.*guest_wall_clock|guest_wall_clock.*switch)"):
        parse_sdl(source)


def test_authoring_schema_requires_compute_only_fields_to_be_empty_on_switches():
    schema = REPO_ROOT / "contracts" / "schemas" / "sdl" / "sdl-authoring-input-v1.json"
    validator = Draft202012Validator(json.loads(schema.read_text(encoding="utf-8")))
    node = {"type": "switch", "features": {}, "services": [], "resources": None, "guest_wall_clock": None}
    scenario = {"name": "switch-example", "nodes": {"network": node}}
    validator.validate(scenario)
    for field, value in (("guest_wall_clock", {"clock_ref": "guest"}), ("resources", {"ram": "1 GiB", "cpu": 1})):
        original = node[field]
        node[field] = value
        assert not validator.is_valid(scenario)
        node[field] = original


@pytest.mark.parametrize(("variable_type", "offset"), [("boolean", True), ("string", "-120"), ("number", -120.0)])
def test_offset_requires_integer_after_substitution(variable_type, offset):
    source = _YAML.replace("type: integer, default: -120", f"type: {variable_type}, required: true")
    scenario = parse_sdl(source)

    with pytest.raises(SDLInstantiationError, match="offset_ticks"):
        compile_scenario_runtime_model(scenario, parameters={"guest_offset": offset})


def test_variable_offset_must_fit_the_plan_digest_integer_range():
    scenario = parse_sdl(_YAML)
    boundary = (1 << 53) - 1
    compiled = compile_scenario_runtime_model(scenario, parameters={"guest_offset": boundary})
    assert provisioning_plan_digest(plan(compiled, _manifest(True)).provisioning)
    for offset in (boundary + 1, -boundary - 1):
        with pytest.raises(
            SDLInstantiationError, match=r"'guest_offset' is outside the canonical snapshot numeric domain"
        ):
            compile_scenario_runtime_model(scenario, parameters={"guest_offset": offset})


def test_clock_references_only_match_the_node_binding():
    source = (
        _LITERAL.replace(
            _BINDING,
            _BINDING + "    features: {clock_ref: guest}\n    roles: {guest: attendee}\n",
        )
        + "features:\n  clock_ref: {type: Service, source: webapp}\n"
    )
    parse_sdl(source)
    binding_path = "/nodes/workstation/guest_wall_clock/clock_ref"
    feature_path = "/nodes/workstation/features/clock_ref"
    assert language_completions(source, cursor_path=binding_path)["context"] == "reference:clocks"
    assert language_completions(source, cursor_path=feature_path)["context"] != "reference:clocks"
    paths = {occurrence["path"] for occurrence in language_references(source, "clocks.guest")["occurrences"]}
    assert binding_path in paths
    assert feature_path not in paths


def test_identity_mapping_requires_zero_resolved_offset():
    scenario = parse_sdl(_YAML.replace("mapping_kind: affine_rational", "mapping_kind: identity"))

    compiled = compile_scenario_runtime_model(scenario, parameters={"guest_offset": 0})
    assert compiled.time_model.mappings[0].offset_ticks == 0
    with pytest.raises(SDLInstantiationError, match=r"/time_domain_mappings/real-to-guest"):
        compile_scenario_runtime_model(scenario, parameters={"guest_offset": 1})


def test_imported_variation_retains_offset_token_until_selection(tmp_path: Path):
    module = """
version: 1.0.0
module:
  id: example/guest-clock
  version: 1.0.0
  parameters: [guest_offset]
  exports:
    nodes: [workstation]
    infrastructure: [workstation]
    time_domains: [real, guest]
    clocks: [guest]
    time_domain_mappings: [real-to-guest]
    variation_points: [boot-offset]
variation_points:
  boot-offset:
    kind: parameter
    target: {kind: variable, variable: guest_offset}
    domain: {kind: enum, values: [1, 2]}
"""
    source = _YAML.replace("default: -120", "default: 1, allowed_values: [1, 2]")
    source = source.replace("{count: 1}", '{count: "${guest_offset}"}')
    (tmp_path / "module.yaml").write_text(source + module, encoding="utf-8")
    root = tmp_path / "root.yaml"
    root.write_text(
        "name: root\nimports:\n  - path: module.yaml\n    namespace: shared\n    version: 1.0.0\n", encoding="utf-8"
    )
    family = parse_sdl_file(root)
    point = family.variation_points["shared.boot-offset"]
    mapping = family.time_domain_mappings["shared.real-to-guest"]
    assert mapping.offset_ticks == "${" + point.target.variable + "}"

    concrete = select_scenario_family(family, {"shared.boot-offset": LiteralBindingValueModel(kind="literal", value=2)})
    restored = InstantiatedScenario.model_validate_json(concrete.model_dump_json())
    (imported,) = restored.instantiation_provenance.imports
    (offset_binding,) = imported.bindings
    assert imported.namespace == ("shared",)
    assert offset_binding.parameter == ("guest_offset",)
    assert offset_binding.value == 2
    assert restored.infrastructure["shared.workstation"].count == 2
    compiled = compile_scenario_runtime_model(restored)
    execution = plan(compiled, _manifest(True))
    assert execution.is_valid, execution.diagnostics
    request = execution.provisioning.operations[0].payload["guest_wall_clock"]
    assert request["clock"]["address"] == "time.clock.shared.guest"
    assert request["mapping"]["address"] == "time.mapping.shared.real-to-guest"
    assert request["mapping"]["offset_ticks"] == 2


def test_unmapped_binding_uses_its_declared_clock_authority():
    source = _LITERAL.replace("authority_kind: backend", "authority_kind: system").replace(
        ", mapping_ref: real-to-guest", ""
    )
    execution = plan(compile_scenario_runtime_model(parse_sdl(source)), _manifest(True))

    assert execution.is_valid, execution.diagnostics
    request = _node(execution.provisioning.operations).payload["guest_wall_clock"]
    assert request["clock"]["authority_kind"] == "system"
    assert "mapping" not in request
    assert "source_domain" not in request


def test_changed_offset_reconciles_while_a_new_run_id_alone_does_not():
    scenario = parse_sdl(_YAML)
    manifest = _manifest(True)
    original_model = compile_scenario_runtime_model(scenario, parameters={"guest_offset": -120})
    inspected = plan(original_model, manifest)
    assert inspected.is_valid, inspected.diagnostics
    assert provisioning_plan_model(inspected.provisioning).run_id is None

    scope = PlanScope(run_id="first-run")
    original = plan(original_model, manifest, scope=scope)
    snapshot = planned_state_snapshot(original)
    next_run = plan(original_model, manifest, snapshot, scope=PlanScope(run_id="next-run"))
    assert next_run.is_valid, next_run.diagnostics
    assert _node(next_run.provisioning.operations).action is ChangeAction.UNCHANGED

    changed_model = compile_scenario_runtime_model(scenario, parameters={"guest_offset": 45})
    changed = plan(changed_model, manifest, snapshot, scope=scope)
    assert changed.is_valid, changed.diagnostics
    assert _node(changed.provisioning.operations).action is ChangeAction.UPDATE


def _unbound_plan_and_request():
    compiled = compile_scenario_runtime_model(parse_sdl(_UNBOUND))
    execution = plan(compiled, _manifest())
    assert execution.is_valid, execution.diagnostics
    declaration = time_model_contract_model(compiled.time_model).model_dump(mode="json", exclude_none=True)
    return execution.provisioning, {
        "clock": declaration["clocks"][_CLOCK],
        "domain": declaration["domains"][_DOMAIN],
        "progression_policy": declaration["progression_policies"]["time.policy.guest-policy"],
        "mapping": declaration["mappings"][_MAPPING],
        "source_domain": declaration["domains"][_SOURCE],
    }


@pytest.mark.parametrize(
    "defect",
    [
        "wrong-endpoint",
        "wrong-authority",
        "identity-offset",
        "inconsistent-anchor",
        "inconsistent-mapping",
        "nonportable-offset",
    ],
)
def test_relay_admission_validates_boot_authority_and_entire_plan(defect):
    provisioning, request = _unbound_plan_and_request()
    published = provisioning_plan_model(provisioning).model_dump(mode="json", exclude_none=True)
    operation = published["operations"][0]
    operation["payload"]["spec"]["node"]["guest_wall_clock"] = {"clock_ref": "guest", "mapping_ref": "real-to-guest"}
    operation["payload"]["guest_wall_clock"] = request

    # The operation shape is valid before each independent perturbation.
    ProvisioningPlanModel.model_validate(published)
    if defect == "wrong-endpoint":
        request["mapping"]["target_domain_address"] = _SOURCE
    elif defect == "wrong-authority":
        request["clock"]["authority_kind"] = "system"
    elif defect == "identity-offset":
        request["mapping"]["mapping_kind"] = "identity"
    elif defect == "nonportable-offset":
        request["mapping"]["offset_ticks"] = 1 << 53
    else:
        other = deepcopy(operation)
        other["address"] = "provision.node.peer"
        other_request = other["payload"]["guest_wall_clock"]
        other_request["mapping"]["offset_ticks"] = 45
        if defect == "inconsistent-mapping":
            other["payload"]["spec"]["node"]["guest_wall_clock"]["clock_ref"] = "peer"
            other_request["clock"]["address"] = "time.clock.peer"
            other_request["progression_policy"]["address"] = "time.policy.peer"
            other_request["progression_policy"]["clock_address"] = "time.clock.peer"
        published["operations"].append(other)

    with pytest.raises(ValidationError):
        ProvisioningPlanModel.model_validate(published)


def test_published_plan_schema_closes_the_reserved_payload_member(plan_schema):
    provisioning, request = _unbound_plan_and_request()
    published = provisioning_plan_model(provisioning).model_dump(mode="json", exclude_none=True)
    payload = published["operations"][0]["payload"]
    payload["spec"]["node"]["guest_wall_clock"] = {"clock_ref": "guest", "mapping_ref": "real-to-guest"}
    payload["guest_wall_clock"] = request
    plan_schema.validate(published)

    for container, field in (
        (payload["spec"]["node"], "guest_wall_clock"),
        (payload, "guest_wall_clock"),
        (request, "mapping"),
        (request, "source_domain"),
    ):
        value = container.pop(field)
        assert not plan_schema.is_valid(published)
        container[field] = value
    request["mapping"]["offset_ticks"] = "${guest_offset}"
    assert not plan_schema.is_valid(published)


def test_delete_preserves_a_historical_payload_in_both_contracts(plan_schema):
    manifest = _manifest()
    initial = plan(compile_scenario_runtime_model(parse_sdl(_UNBOUND)), manifest)
    snapshot = planned_state_snapshot(initial)
    entry = snapshot.entries[_ADDRESS]
    historical = replace(entry, payload={**entry.payload, "guest_wall_clock": None})
    snapshot = snapshot.with_entries({**snapshot.entries, _ADDRESS: historical})
    empty = compile_scenario_runtime_model(parse_sdl("name: cleanup\n"))
    deletion = plan(empty, manifest, snapshot)
    assert deletion.is_valid, deletion.diagnostics
    assert _node(deletion.provisioning.operations).action is ChangeAction.DELETE
    cleanup = provisioning_plan_model(deletion.provisioning)
    published = cleanup.model_dump(mode="json", exclude_none=True)
    plan_schema.validate(published)
    assert _node(_provisioning_plan(cleanup).operations).payload["guest_wall_clock"] is None


@pytest.mark.parametrize("authored", [False, True], ids=["resolved", "authored"])
@pytest.mark.parametrize("explicit_null", [False, True], ids=["binding", "null"])
@pytest.mark.parametrize("succeeds", [True, False], ids=["success", "failure"])
def test_apply_cannot_add_a_binding_to_an_unbound_node(authored, explicit_null, succeeds):
    _, request = _unbound_plan_and_request()

    class BindingAddingProvisioner(StubProvisioner):
        def apply(self, plan, snapshot):
            result = super().apply(plan, snapshot)
            assert result.success, result.diagnostics
            entries = dict(result.snapshot.entries)
            entry = entries[_ADDRESS]
            payload = deepcopy(entry.payload)
            if authored:
                payload["spec"]["node"]["guest_wall_clock"] = None if explicit_null else {"clock_ref": "guest"}
            else:
                payload["guest_wall_clock"] = None if explicit_null else request
            entries[_ADDRESS] = replace(entry, payload=payload)
            return replace(result, success=succeeds, snapshot=result.snapshot.with_entries(entries))

    target = create_stub_target()
    target = replace(
        target, provisioner=BindingAddingProvisioner(realization_envelope=target.manifest.realization_envelope)
    )
    manager = RuntimeManager(target)
    execution = manager.plan(parse_sdl(_UNBOUND[: _UNBOUND.index("time_domains:")]))
    assert execution.is_valid, execution.diagnostics

    result = manager.apply(execution)
    assert not result.success
    assert any(item.code == "runtime.backend-contract-invalid" for item in result.diagnostics)


def test_control_plane_requires_guest_clock_support_before_provisioning():
    class UnavailableProvisioner(StubProvisioner):
        def apply(self, plan, snapshot):
            pytest.fail("Unsupported guest wall clock plan must be rejected before apply")

    compiled = compile_scenario_runtime_model(parse_sdl(_LITERAL))
    supported_plan = plan(compiled, _manifest(True))
    assert supported_plan.is_valid, supported_plan.diagnostics
    target = replace(create_stub_target(with_realization_envelope=False), provisioner=UnavailableProvisioner())
    control_plane = RuntimeControlPlane(target)
    control_plane.register_planner_produced_plan(supported_plan)
    receipt = control_plane.submit_provisioning(supported_plan.provisioning)
    assert not receipt.accepted
    assert any(item.code == "provisioner.guest-wall-clock-unsupported" for item in receipt.diagnostics)
