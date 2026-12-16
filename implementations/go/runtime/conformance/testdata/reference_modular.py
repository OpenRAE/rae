"""Capture finite modular judgments from the independent Python implementation.

Run from the repository root with implementations/python/.venv/bin/python -I.
Only the named test module runs. No Go output is read.
"""

import dataclasses
import gzip
import hashlib
import json
from pathlib import Path
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT / "implementations/python/packages"), str(ROOT / "implementations/python/tests")]
import pytest
from raes_conformance.conformance import modular_control as runner
from raes_conformance.conformance import modular_control_checks as checks
from raes_conformance.conformance.modular_control_refusals import negative_condition

RECORDS = {}
ORIGINAL = checks.case_checks
ACTIVE_SOURCE = None


class SourceCases:
    def pytest_runtest_setup(self, item):
        global ACTIVE_SOURCE
        ACTIVE_SOURCE = f"{item.path.relative_to(ROOT)}:{item.originalname}"


def capture(case, measured):
    result = ORIGINAL(case, measured)
    judge = checks._OBLIGATION_CHECKS.get(case.obligation)
    if judge is None and case.obligation not in checks._NEGATIVE and not case.obligation.startswith("effect:"):
        return result
    value = {
        "obligation": case.obligation,
        "participant": case.participant_address,
        "evaluations": [item.model_dump(mode="json") for item in measured.evaluations],
        "counts": dict(measured.counts),
        "outcomes": dict(measured.outcomes),
        "observations": [dataclasses.asdict(item) for item in measured.observations],
        "records": {key: {"id": record.receipt.operation_id, "state": record.status.state.value, "parent": record.receipt.context.parent_operation_id, "payload": record.result_payload, "inject": record.inject_occurrence is not None} for key, record in measured.records.items()},
        "parent_states": [state.value for state in measured.parent_states],
        "parent_ids": list(measured.parent_operation_ids),
        "refusals": measured.refusals,
        "exact_replays": measured.exact_replays,
        "reopened": measured.reopened,
        "replayed_after_reopen": measured.replayed_after_reopen,
        "duplicate_stable": measured.duplicate_stable,
        "audit": [dataclasses.asdict(item) for item in measured.audit],
        "resolutions": [
            {"parent": identity, "request": resolved.request.model_dump(mode="json") if resolved else None}
            for identity, resolved in measured.resolutions
        ],
        "integrity_slots": [list(item) for item in sorted(measured.integrity_slots)],
        "accepted": not checks._effect_checks(case, measured) if case.obligation.startswith("effect:") else judge(case, measured) if judge else negative_condition(case, measured),
        "negative": judge is None and not case.obligation.startswith("effect:"),
        "effect": case.obligation.startswith("effect:"),
    }
    digest = hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()
    RECORDS[digest] = {"name": case.name + ":" + digest[:12], "python_test": ACTIVE_SOURCE, **value}
    return result


def main():
    runner.case_checks = capture
    code = pytest.main(["-q", "-p", "no:cacheprovider", "-n", "0", "implementations/python/tests/test_issue_1071_modular_conformance.py", "implementations/python/tests/test_issue_1071_probe_matrix.py", "implementations/python/tests/test_issue_1071_review_regressions.py", "implementations/python/tests/test_issue_1071_effect_conformance.py"], plugins=[SourceCases()])
    if code:
        raise SystemExit(code)
    output = Path(__file__).with_name("modular-judgment-vectors.json.gz")
    output.write_bytes(gzip.compress((json.dumps(list(RECORDS.values()), indent=1) + "\n").encode(), mtime=0))
    print(f"Recorded {len(RECORDS)} independent modular judgments")


if __name__ == "__main__":
    main()
