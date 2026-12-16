"""Capture a negotiated no-additions materialization from the Python owners."""

import dataclasses
import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]

from pydantic_core import to_jsonable_python
from raes import admit_instantiated_scenario, parse_sdl
from raes_backend_protocols.manifest import backend_manifest_payload
from raes_contracts._canonical import jsonable_fallback
from raes_contracts.runtime_state import RuntimeSnapshot
from raes_contracts.contracts.plan_projection import provisioning_plan_model
from raes_processor.compiler import compile_runtime_model
from raes_processor.planner.resources import _collect_resources
from test_issue_1241_materialization_context import attesting_plan
from test_issue_1241_materialization_runtime import ReportingProvisioner

SOURCE = "name: retained-context\ndescription: original source context\nnodes:\n  host: {type: compute}\n"


def phase(scenario):
    model = compile_runtime_model(scenario)
    resources = [{**dataclasses.asdict(item), "status": "ready"} for item in _collect_resources(model).values()]
    return {"document": scenario.model_dump(mode="json"), "resources": resources, "requirements": [dataclasses.asdict(item) for item in model.realization_requirements]}


def main():
    execution, _ = attesting_plan(SOURCE)
    native = ReportingProvisioner(execution.manifest)
    request = dataclasses.replace(execution.provisioning, operation_id="reference-operation")
    result = native.apply(request, RuntimeSnapshot())
    original = admit_instantiated_scenario(json.loads(execution.provisioning.materialization_source.snapshot)["scenario"])
    materialized = parse_sdl(result.materialization_attestation.sdl)
    output = {"plan": provisioning_plan_model(request).model_dump(mode="json", exclude_none=True), "predecessor": to_jsonable_python(RuntimeSnapshot(), fallback=jsonable_fallback), "source": SOURCE, "manifest": backend_manifest_payload(execution.manifest), "envelope": execution.manifest.realization_envelope.model_dump(mode="json"), "original": phase(original), "materialized": phase(materialized)}
    Path(__file__).with_name("materialization-live-vectors.json").write_text(json.dumps(to_jsonable_python(output, fallback=jsonable_fallback), indent=2) + "\n")


if __name__ == "__main__":
    main()
