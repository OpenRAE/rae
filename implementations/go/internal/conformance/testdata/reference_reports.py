"""Record report-validation vectors from targeted incumbent tests.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/testdata/reference_reports.py

The script wraps the reference report validation, runs targeted test
modules, and records each validated report with the reference verdict. It
skips reports that carry probe-family bindings, which #1796 ports. It reads no
expected Go output.
"""

import hashlib
import gzip
import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))
sys.path.insert(0, str(ROOT / "implementations/python/tests"))

import pytest  # noqa: E402
from raes_conformance.conformance import report  # noqa: E402

OUTPUT = Path(__file__).with_name("report-vectors.json.gz")
MODULES = [
    "implementations/python/tests/test_issue_222_conformance_reporting.py",
    "implementations/python/tests/test_issue_304_tool_support.py",
    "implementations/python/tests/test_runtime_conformance.py",
    "implementations/python/tests/test_conformance_facade_parity.py",
    "implementations/python/tests/test_observability_evidence_conformance.py",
    "implementations/python/tests/test_issue_309_episode_target_conformance.py",
    "implementations/python/tests/test_issue_1678_sweep_pf.py",
    "implementations/python/tests/test_realization_honesty_conformance.py",
    "implementations/python/tests/test_issue_965_participant_opacity_backend.py",
    "implementations/python/tests/test_issue_1017_mixed_backend_conformance.py",
]
RECORDS = {}
ORIGINAL = report.validate_backend_conformance_report


def payload(value):
    """Render the report projection without validation and summary."""

    report.validate_backend_conformance_report = lambda item: item
    try:
        rendered = report.backend_conformance_report_payload(value)
    finally:
        report.validate_backend_conformance_report = wrapped
    rendered.pop("summary", None)
    rendered.pop("reporter_version", None)
    return json.loads(json.dumps(rendered, allow_nan=False))


def record(value, accepted):
    if str(value.profile).startswith("modular-control"):
        return
    if any(
        case.mixed_binding or case.modular_control or case.policy_binding
        for case in value.cases
    ):
        return
    try:
        rendered = payload(value)
    except (TypeError, ValueError, AttributeError):
        return
    text = json.dumps(rendered, sort_keys=True)
    digest = hashlib.sha256(text.encode()).hexdigest()
    RECORDS[digest] = {"name": digest[:16], "report": rendered, "accepted": accepted}


def wrapped(value):
    try:
        result = ORIGINAL(value)
    except ValueError:
        record(value, False)
        raise
    record(value, True)
    return result


for module in list(sys.modules.values()):
    if getattr(module, "validate_backend_conformance_report", None) is ORIGINAL:
        module.validate_backend_conformance_report = wrapped


def generated():
    """Validate native-evidence and claim-chain variants of one report."""

    from dataclasses import replace

    from test_issue_222_conformance_reporting import case_for, report_for

    digest = "sha256:" + "a" * 64
    binding = {
        "execution_basis": "native-live",
        "probe_digest": digest,
        "probe_set_digest": digest,
        "envelope_digest": digest,
        "configuration_digest": digest,
        "target_binding": "target:one",
        "evidence_refs": ("evidence:one",),
        "cleanup_verified": True,
    }
    positive = case_for(
        "positive",
        probe_kind="positive",
        expected_operations=("a", "b"),
        accounted_operations=("b", "a"),
        expected_observation_strengths=("exact",),
        actual_observation_strengths=("exact", "bounded"),
        **binding,
    )
    negative = case_for(
        "negative",
        probe_kind="negative",
        native_state_unchanged=True,
        portable_state_unchanged=True,
        **binding,
    )
    variants = [
        ({}, {}, {}),
        ({"probe_digest": None}, {}, {}),
        ({"envelope_digest": None}, {}, {}),
        ({"configuration_digest": None}, {}, {}),
        ({"target_binding": None}, {}, {}),
        ({"evidence_refs": ()}, {}, {}),
        ({"probe_set_digest": "sha256:" + "b" * 64}, {}, {}),
        ({"cleanup_verified": False}, {}, {}),
        ({"cleanup_verified": None}, {}, {}),
        ({"residual_state": ("left",)}, {}, {}),
        ({"expected_observation_strengths": ()}, {}, {}),
        ({"actual_observation_strengths": ("bounded",)}, {}, {}),
        ({"accounted_operations": ("a",)}, {}, {}),
        ({}, {"native_state_unchanged": False}, {}),
        ({}, {"portable_state_unchanged": None}, {}),
        ({}, {}, {"probe_set_digest": None}),
        (
            {
                "probe_kind": "negative",
                "native_state_unchanged": True,
                "portable_state_unchanged": True,
            },
            {},
            {},
        ),
        ({"execution_basis": "hermetic-live"}, {}, {}),
    ]
    for positive_changes, negative_changes, report_changes in variants:
        cases = (
            replace(positive, **positive_changes),
            replace(negative, **negative_changes),
        )
        try:
            report.validate_backend_conformance_report(
                replace(
                    report_for(
                        *cases, native_conformance=True, probe_set_digest=digest
                    ),
                    **report_changes,
                )
            )
        except ValueError:
            pass
    base = report_for(case_for()).claim
    rules = {
        "backend-declaration": ("declared", "structural"),
        "backend-realization": ("realized", "finite"),
        "backend-conformance": ("conformant", "finite"),
    }
    axes = {
        axis: type(base).model_validate(
            {
                **base.model_dump(mode="json"),
                "assurance_axis": axis,
                "assurance_status": status,
                "evidence_scope": scope,
            }
        )
        for axis, (status, scope) in rules.items()
    }
    owned = {
        "realization_owner": "backend-native",
        "evidence_origin": "observed-execution",
        "profile_digest": digest,
        "manifest_digest": digest,
        "configuration_digest": digest,
        "tool_digest": digest,
        "environment_digest": digest,
        "probe_set_digest": digest,
    }
    chains = [
        (("backend-declaration",), {}),
        (("backend-realization",), owned),
        (("backend-declaration", "backend-realization"), owned),
        (
            ("backend-declaration", "backend-realization"),
            {**owned, "realization_owner": "runtime"},
        ),
        (
            ("backend-declaration", "backend-realization"),
            {**owned, "evidence_origin": "reported"},
        ),
        (("backend-declaration", "backend-realization", "backend-conformance"), owned),
        (
            ("backend-declaration", "backend-realization", "backend-conformance"),
            {**owned, "tool_digest": None},
        ),
        (("backend-declaration", "backend-conformance"), owned),
        (("backend-realization", "backend-conformance"), owned),
    ]
    for chain, changes in chains:
        case = case_for(claim_bindings=tuple(axes[axis] for axis in chain), **changes)
        try:
            report.validate_backend_conformance_report(report_for(case))
        except ValueError:
            pass
    other = type(base).model_validate(
        {
            **axes["backend-realization"].model_dump(mode="json"),
            "relation_id": "bounded-output-equivalence",
        }
    )
    try:
        report.validate_backend_conformance_report(
            report_for(
                case_for(claim_bindings=(axes["backend-declaration"], other), **owned)
            )
        )
    except ValueError:
        pass


def main():
    generated()
    code = pytest.main(["-q", "-p", "no:cacheprovider", "-n", "0", *MODULES])
    vectors = sorted(RECORDS.values(), key=lambda item: item["name"])
    OUTPUT.write_bytes(
        gzip.compress((json.dumps(vectors, indent=1) + "\n").encode("utf-8"), mtime=0)
    )
    accepted = sum(1 for item in vectors if item["accepted"])
    print(f"pytest exit {code}; recorded {len(vectors)} vectors, {accepted} accepted")


if __name__ == "__main__":
    main()
