"""Corpus cases for the guest wall clock binding of a compute node."""

from __future__ import annotations

import json
from collections.abc import Iterator
from itertools import chain

from raes import parse_sdl
from raes_backend_protocols.manifest import backend_manifest_v2_model
from raes_backend_stubs.manifest import create_stub_manifest
from raes_contracts.contracts.plan_projection import provisioning_plan_model
from raes_processor.compiler import compile_scenario_runtime_model
from raes_processor.planner import plan

from tools.parity_support import ARGUMENTS_FILE, Case, encode

SOURCE_FILE = "input.yaml"
MANIFEST_FILE = "backend.json"
PLAN_FILE = "input.json"
IMPORTER_FILE = "main.yaml"
CASE_PREFIX = "guest-clock/"
BINDING = "    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}\n"
SOURCE = """name: guest-clock
variables:
  guest_offset: {type: integer, default: 1, allowed_values: [1, 2]}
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
MODULE = """version: 1.0.0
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
"""
IMPORTER = """name: importer
imports:
  - path: module.yaml
    namespace: shared
    version: 1.0.0
"""
PEER = "  peer:\n    type: compute\n    guest_wall_clock: {clock_ref: guest}\ninfrastructure:\n"


def replaced(source: str, old: str, new: str) -> str:
    """Replace one required fragment, so a changed source cannot weaken a case."""

    if source.count(old) != 1:
        raise ValueError("a guest clock case requires one matching fragment")
    return source.replace(old, new)


def sources() -> dict[str, str]:
    """Return the accepted sources, then one source for each refused rule."""

    return {
        "bound": SOURCE,
        "second-offset": replaced(SOURCE, "default: 1,", "default: 2,"),
        "unbound": replaced(SOURCE, BINDING, ""),
        "undeclared-clock": replaced(SOURCE, "{clock_ref: guest,", "{clock_ref: missing,"),
        "undeclared-mapping": replaced(SOURCE, "mapping_ref: real-to-guest", "mapping_ref: missing"),
        "runtime-authority": replaced(SOURCE, "authority_kind: backend", "authority_kind: runtime"),
        "peer-conflict": replaced(SOURCE, "infrastructure:\n", PEER),
        "switch": replaced(SOURCE, "type: compute\n    resources: {ram: 1 GiB, cpu: 1}", "type: switch"),
    }


def manifest(*, supported: bool) -> bytes:
    payload = backend_manifest_v2_model(create_stub_manifest(with_time=True)).model_dump(mode="json", exclude_none=True)
    if supported:
        payload["capabilities"]["provisioner"]["supports_guest_wall_clock"] = True
    return encode(payload)


def plans() -> dict[str, bytes]:
    """Return one published plan and two plans that forge its clock request."""

    execution = plan(compile_scenario_runtime_model(parse_sdl(SOURCE)), create_stub_manifest(with_time=True))
    published = provisioning_plan_model(execution.provisioning).model_dump(mode="json", exclude_none=True)
    absent, foreign = json.loads(encode(published)), json.loads(encode(published))
    for document, request in ((absent, None), (foreign, "missing")):
        node = next(item for item in document["operations"] if item["address"] == "provision.node.workstation")
        if request is None:
            node["payload"]["guest_wall_clock"] = None
        else:
            node["payload"]["spec"]["node"]["guest_wall_clock"]["clock_ref"] = request
    return {"plan": encode(published), "plan-null-request": encode(absent), "plan-foreign-clock": encode(foreign)}


def semantic(command: str, contract: str, name: str, input_name: str, content: bytes) -> Case:
    arguments = ("semantic", command, "--output", "json", "--contract", contract, input_name)
    return Case("cli", "semantic " + command, CASE_PREFIX + name, arguments, {input_name: content})


def source_cases() -> Iterator[Case]:
    for name, source in sources().items():
        content = source.encode()
        for command in ("validate", "normalize", "compile"):
            yield semantic(command, "sdl-yaml/v1", name, SOURCE_FILE, content)
        for tool in ("sdl_diagnostics", "sdl_format", "sdl_compile", "sdl_plan"):
            yield Case("mcp", tool, CASE_PREFIX + name, (), {ARGUMENTS_FILE: encode({"sdl_content": source})})


def plan_cases() -> Iterator[Case]:
    for name in ("bound", "unbound"):
        for support in (False, True):
            files = {SOURCE_FILE: sources()[name].encode(), MANIFEST_FILE: manifest(supported=support)}
            arguments = ("processor", "plan", SOURCE_FILE, "--manifest", MANIFEST_FILE, "--format", "json")
            suffix = "supported" if support else "unsupported"
            yield Case("cli", "processor plan", f"{CASE_PREFIX}{name}-{suffix}", arguments, files)
    for name, content in plans().items():
        for command in ("validate", "inspect"):
            yield semantic(command, "provisioning-plan-v1", name, PLAN_FILE, content)


def import_cases() -> Iterator[Case]:
    importer = {IMPORTER_FILE: IMPORTER.encode(), "module.yaml": (SOURCE + MODULE).encode()}
    offset = IMPORTER + "    parameters: {guest_offset: 2}\n"
    for name, files in (("import", importer), ("import-offset", {**importer, IMPORTER_FILE: offset.encode()})):
        arguments = ("processor", "plan", IMPORTER_FILE, "--format", "json")
        yield Case("cli", "processor plan", CASE_PREFIX + name, arguments, files)
        yield Case("cli", "sdl resolve", CASE_PREFIX + name, ("sdl", "resolve", IMPORTER_FILE), files)


def symbol_cases() -> Iterator[Case]:
    for tool, arguments in (
        ("sdl_completions", {"cursor_path": "nodes.workstation.guest_wall_clock.clock_ref"}),
        ("sdl_references", {"symbol": "clocks.guest"}),
    ):
        content = encode({"sdl_content": SOURCE, **arguments})
        yield Case("mcp", tool, CASE_PREFIX + "bound", (), {ARGUMENTS_FILE: content})


def cases() -> Iterator[Case]:
    """Return the source, plan, import and editor cases of the binding."""

    return chain(source_cases(), plan_cases(), import_cases(), symbol_cases())
