"""Capture finite autonomous-execution inputs and judgments from Python.

Run from the repository root with implementations/python/.venv/bin/python -I.
No Go implementation or output supplies these reference values.
"""

import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]
from dataclasses import replace
from raes_backend_protocols.manifest import backend_manifest_payload
from raes_backend_stubs.stubs import create_stub_target
from raes_conformance.conformance.participant_execution_probes import _participant_execution_probe_snapshot
from raes_conformance.conformance.target_probes import target_adapter_run
from raes_conformance.conformance.profiles import BackendCapabilityProfile
from pydantic_core import to_jsonable_python
from raes_contracts._canonical import jsonable_fallback
from raes_contracts.runtime_state import RuntimeSnapshotEnvelope
from raes_runtime.snapshot_contract import runtime_snapshot_contract_payload
from raes_processor.compiler import compile_runtime_model
from test_issue_898_participant_execution_control import _two_green_participant_scenario, _autonomous_manifest, _NativeParticipantRuntime


class RecordingRuntime(_NativeParticipantRuntime):
    def __init__(self):
        super().__init__()
        self.controls = []
        self.bindings = []
        self.actions = []

    def control_execution(self, request, snapshot):
        result = super().control_execution(request, snapshot)
        self.controls.append({"request": request.model_dump(mode="json"), "services": result.snapshot.participant_execution_services, "success": result.success, "changed": result.changed_addresses})
        return result

    def bind_autonomous_action(self, *args):
        result = super().bind_autonomous_action(*args)
        self.bindings.append(to_jsonable_python(result))
        return result

    def admit_action(self, request, snapshot):
        result = super().admit_action(request, snapshot)
        self.actions.append({"action_result": result.action_result.model_dump(mode="json") if result.action_result else None, "snapshot": runtime_snapshot_contract_payload(RuntimeSnapshotEnvelope(snapshot=result.snapshot)), "success": result.success})
        return result


def main():
    model = compile_runtime_model(_two_green_participant_scenario())
    runtime = RecordingRuntime()
    target = replace(create_stub_target(), manifest=_autonomous_manifest(model), participant_runtime=runtime)
    snapshot = _participant_execution_probe_snapshot(target)
    cases = target_adapter_run(target, BackendCapabilityProfile.FULL_REMOTE_CONTROL_PLANE).cases
    output = {"manifest": backend_manifest_payload(target.manifest), "services": snapshot.participant_execution_services, "controls": runtime.controls, "bindings": runtime.bindings, "actions": runtime.actions, "cases": [{"name": case.name, "passed": case.passed, "expected": case.expected_operations, "accounted": case.accounted_operations} for case in cases if case.name.startswith("participant-execution-")]}
    assert all(case.passed for case in cases if case.name.startswith("participant-execution-"))
    Path(__file__).with_name("execution-vectors.json").write_text(json.dumps(to_jsonable_python(output, fallback=jsonable_fallback), indent=2) + "\n")


if __name__ == "__main__":
    main()
