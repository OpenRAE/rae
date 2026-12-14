"""Capture independent reusable-control source, intents and conformance verdicts."""

import json
from pathlib import Path
import sys
import tempfile

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]
from raes_backend_protocols.manifest import backend_manifest_payload
from mixed_control_rev1_scenarios import edge, rev1_scenario
from mixed_conformance_harness import PortableHarness, control_configuration
from raes_conformance.conformance import run_mixed_backend_conformance, backend_conformance_report_payload


def main():
    source = rev1_scenario(form="reusable-policy")
    source["behavior_specifications"]["controlled-red"]["mixed_control"]["permitted_transitions"]["cancel"] = edge("cancellation", "autonomous", "autonomous", "red-team")
    configured = control_configuration()
    intents = {edge: configured.control_intent(edge, revision=0, head=0, order=1, key="template").model_dump(mode="json") for edge in ("take", "return")}
    with tempfile.TemporaryDirectory() as directory:
        report = run_mixed_backend_conformance(PortableHarness(Path(directory)), cases=("control-repeated-cycles", "control-dispatch-refused"))
    Path(__file__).with_name("mixed-control-vectors.json").write_text(json.dumps({"source": source, "manifest": backend_manifest_payload(configured.target.manifest), "intents": intents, "report": backend_conformance_report_payload(report)}, indent=2) + "\n")


if __name__ == "__main__":
    main()
