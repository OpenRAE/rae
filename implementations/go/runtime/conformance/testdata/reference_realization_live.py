"""Capture constructive realization orchestration from the Python implementation.

Run from the repository root with implementations/python/.venv/bin/python -I.
"""

import dataclasses
import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]

from pydantic_core import to_jsonable_python
from raes_backend_protocols.manifest import backend_manifest_payload
from raes_conformance.realization import ExecutionBasis, run_realization_conformance
from raes_contracts._canonical import jsonable_fallback
from test_realization_honesty_conformance import _constructive_envelope, _target, _ScriptedHarness


class RecordingHarness(_ScriptedHarness):
    def __init__(self):
        super().__init__()
        self.records = []

    def execute(self, request):
        evidence = super().execute(request)
        self.records.append({
            "probe_digest": request.probe_digest,
            "negative": request.negative,
            "payload": request.payload,
            "operations": [operation.address for operation in request.provisioning_plan.actionable_operations] if request.provisioning_plan else None,
            "evidence": dataclasses.asdict(evidence),
        })
        return evidence


def main():
    envelope = _constructive_envelope()
    target = _target(envelope)
    harness = RecordingHarness()
    run = run_realization_conformance(target, harness=harness, execution_basis=ExecutionBasis.HERMETIC_LIVE)
    assert any(not item["negative"] for item in harness.records)
    assert any(item["negative"] for item in harness.records)
    output = {"target": target.name, "manifest": backend_manifest_payload(target.manifest), "envelope": envelope.model_dump(mode="json"), "requests": harness.records, "cases": [{"name": case.name, "passed": case.passed, "outcome": case.outcome, "codes": [d.code for d in case.diagnostics]} for case in run.cases]}
    Path(__file__).with_name("realization-live-vectors.json").write_text(json.dumps(to_jsonable_python(output, fallback=jsonable_fallback), indent=2) + "\n")


if __name__ == "__main__":
    main()
