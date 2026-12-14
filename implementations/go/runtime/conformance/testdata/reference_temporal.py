"""Capture finite temporal conformance cases from the independent Python owner.

Run from the repository root with implementations/python/.venv/bin/python -I.
"""

import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]

import yaml
from dataclasses import replace
from pydantic_core import to_jsonable_python
from raes_backend_protocols.manifest import backend_manifest_payload
from raes_contracts._canonical import jsonable_fallback
from raes_conformance.conformance.participant_temporal_probes import participant_temporal_scenario_case
from raes_runtime.time_coordinator import ReferenceTimeRuntime
from _act_614_temporal_fixtures import _bound_deadline_payload, _temporal_target, _TemporalEvidenceRuntime


class RecordingRuntime(_TemporalEvidenceRuntime):
    def __init__(self, mutation=None):
        super().__init__(mutation=mutation)
        self.bindings = []
        self.outcomes = []
        self.histories = []

    def bind_autonomous_action(self, *args):
        request = super().bind_autonomous_action(*args)
        self.bindings.append(to_jsonable_python(request, fallback=jsonable_fallback))
        return request

    def _model_action(self, request, snapshot, *, episode_id):
        result = super()._model_action(request, snapshot, episode_id=episode_id)
        self.outcomes.append(result.action_result.model_dump(mode="json"))
        return result

    def admit_action(self, request, snapshot):
        result = super().admit_action(request, snapshot)
        self.histories.append(result.snapshot.participant_behavior_history)
        return result


class RecordingTime(ReferenceTimeRuntime):
    def initialize(self, model, snapshot):
        self.declaration = model.model_dump(mode="json")
        result = super().initialize(model, snapshot)
        self.initial = result.snapshot.time_model_state
        return result


def main():
    rows = []
    for mutation in (None, "future"):
        payload = _bound_deadline_payload()
        runtime = RecordingRuntime(mutation)
        scenario, target = _temporal_target(payload, runtime)
        clock = RecordingTime()
        target = replace(target, time_runtime=clock)
        result = participant_temporal_scenario_case(target, scenario)
        assert result.passed is (mutation is None)
        assert len(runtime.outcomes) == 1
        rows.append({"name": mutation or "met", "source": yaml.safe_dump(payload), "manifest": backend_manifest_payload(target.manifest), "time_declaration": clock.declaration, "time_initial": to_jsonable_python(clock.initial, fallback=jsonable_fallback), "bindings": runtime.bindings, "outcomes": runtime.outcomes, "native_histories": to_jsonable_python(runtime.histories, fallback=jsonable_fallback), "passed": result.passed, "diagnostics": [d.code for d in result.diagnostics]})
    Path(__file__).with_name("temporal-vectors.json").write_text(json.dumps(rows, indent=2) + "\n")


if __name__ == "__main__":
    main()
