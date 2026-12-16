"""Capture finite policy judgments through the independent Python rule owner."""

import gzip
import itertools
import json
from pathlib import Path
from types import SimpleNamespace
import sys

ROOT = Path.cwd()
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages")]

from raes_conformance.conformance.participant_policy_probes import _violations
from raes_conformance.conformance.participant_policy_types import ParticipantPolicyExpectation


def main():
    rows = []
    # Each boolean dimension is an independently measured fact, not a harness verdict.
    for expectation in ParticipantPolicyExpectation:
        for released, refused, audited, called, invalid, mutated, evidence, weaker in itertools.product((False, True), repeat=8):
            observed = SimpleNamespace(
                released=released, refused=refused, audited=audited, backend_calls=int(called),
                invalid_reason="contract-refusal" if invalid else None, mutated_existing=mutated,
                evidence_refs=("evidence:policy",) if evidence else (),
                appended_dispositions=(), declared_support_level="exact", effective_support_level="bounded" if weaker else "exact",
            )
            case = SimpleNamespace(expectation=expectation, expect_audit=True)
            failures = _violations(case, observed)
            rows.append({"expectation": expectation.value, "released": released, "refused": refused, "audited": audited, "calls": int(called), "invalid": invalid, "mutated": mutated, "evidence": evidence, "weaker": weaker, "failure_count": len(failures)})
    output = Path(__file__).with_name("policy-judgment-vectors.json.gz")
    output.write_bytes(gzip.compress((json.dumps(rows, separators=(",", ":")) + "\n").encode(), mtime=0))


if __name__ == "__main__":
    main()
