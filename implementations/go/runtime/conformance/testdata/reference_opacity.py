"""Capture finite opacity projections from the independent Python tests.

Run from the repository root with implementations/python/.venv/bin/python -I.
Only the opacity backend test module runs; no Go output is read.
"""

import gzip
import dataclasses
import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]
import pytest
import test_issue_965_participant_opacity_backend as reference
from raes_conformance.conformance import participant_opacity_probes as probes

PROJECT = reference.project_observation
VECTORS = []
CURRENT_TEST = ""

class SourceCases:
    def pytest_runtest_setup(self, item):
        global CURRENT_TEST
        CURRENT_TEST = item.nodeid


def capture(measurement):
    observed = PROJECT(measurement)
    projected = dataclasses.asdict(measurement)
    projected = {key: projected[key] for key in ("point_ref", "ingress", "replay", "egress", "readback_before", "readback_after")}
    VECTORS.append({"python_test": CURRENT_TEST, "measurement": projected, "expected": observed})
    return observed


def main():
    reference.project_observation = capture
    probes.project_observation = capture
    code = pytest.main(["-q", "-p", "no:cacheprovider", "-n", "0", "implementations/python/tests/test_issue_965_participant_opacity_backend.py"], plugins=[SourceCases()])
    if code:
        raise SystemExit(code)
    output = {"normal": dataclasses.asdict(reference.UNIFORM_DENIAL), "projections": VECTORS}
    Path(__file__).with_name("opacity-vectors.json.gz").write_bytes(gzip.compress((json.dumps(output, indent=2) + "\n").encode(), mtime=0))


if __name__ == "__main__":
    main()
