"""Record evidence-comparison vectors from targeted incumbent tests.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/evidence/testdata/reference_evidence.py

The script wraps the reference comparators, runs their targeted test modules,
and records each call's case, evidence and result. It reads no expected Go
output.
"""

import dataclasses
import enum
import gzip
import json
import sys
import typing
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))
sys.path.insert(0, str(ROOT / "implementations/python/tests"))

import pytest  # noqa: E402
from raes_conformance import (  # noqa: E402
    behavioral_validation,
    necessity_evidence,
    necessity_validation,
    repeatability_evidence,
    repeatability_validation,
)

OUTPUT = Path(__file__).with_name("comparison-vectors.json")
MODULES = [
    "implementations/python/tests/test_necessity_validation.py",
    "implementations/python/tests/test_repeatability_validation.py",
    "implementations/python/tests/test_behavioral_validation_probes.py",
]
RECORDS = []


def plain(value):
    if hasattr(value, "model_dump"):
        return value.model_dump(mode="json")
    if isinstance(value, enum.Enum):
        return value.value
    if dataclasses.is_dataclass(value) and not isinstance(value, type):
        return {
            field.name: plain(getattr(value, field.name))
            for field in dataclasses.fields(value)
            if not field.name.startswith("_")
        }
    if isinstance(value, (list, tuple)):
        return [plain(item) for item in value]
    if isinstance(value, (set, frozenset)):
        return sorted(plain(item) for item in value)
    if isinstance(value, dict):
        return {str(key): plain(item) for key, item in value.items()}
    if value is None or isinstance(value, (str, int, float, bool)):
        return value
    return {"unserializable": type(value).__name__}


def result_record(result):
    return {
        "outcome": plain(result.outcome),
        "case_digest": result.case_digest,
        "evidence_refs": list(result.evidence_refs),
        "diagnostics": [[item.code, item.address] for item in result.diagnostics],
    }


def wrap(module, name, kind):
    original = getattr(module, name)

    def wrapped(*args, **kwargs):
        if kind == "behavioral":
            args = (args[0], Recorder(args[1]), *args[2:])
        result = original(*args, **kwargs)
        case = args[0]
        row = {"kind": kind, "case": plain(case), "result": result_record(result)}
        if kind == "behavioral":
            row["capabilities"] = sorted(args[1].capability_refs)
            row["execution"] = EXECUTIONS.pop() if EXECUTIONS else None
        else:
            evidence = args[1]
            row["capabilities"] = sorted(kwargs["available_capability_refs"])
            row["authentic"] = evidence._has_authentic_assembly()
            row["evidence"] = plain(evidence)
            row["evidence"]["case_digest"] = evidence.case_digest
        RECORDS.append(row)
        return result

    setattr(module, name, wrapped)


EXECUTIONS = []


class Recorder:
    """Record the evidence or failure class of a wrapped executor."""

    def __init__(self, executor):
        self._executor = executor
        self.capability_refs = executor.capability_refs

    def execute(self, case):
        try:
            evidence = self._executor.execute(case)
        except Exception as exc:
            from raes_contracts.errors import RaesError

            EXECUTIONS.append({"error": True, "classified": isinstance(exc, RaesError)})
            raise
        EXECUTIONS.append({"error": False, "evidence": plain(evidence)})
        return evidence


def inputs_record(inputs):
    if inputs is None:
        return None
    return {
        "capture_specs": {
            key: plain(value) for key, value in inputs.capture_specs.items()
        },
        "evidence_records": {
            key: plain(value) for key, value in inputs.evidence_records.items()
        },
        "artifact_readers": {
            key: reader.getvalue().hex()
            for key, reader in inputs.artifact_readers.items()
        },
    }


def run_record(task, run, evidence):
    return {"task": plain(task), "run": plain(run), "evidence": inputs_record(evidence)}


class ValidatorRecorder:
    """Record each validator output in call order."""

    def __init__(self, validator):
        self._validator = validator
        self.binding = getattr(validator, "binding", None)
        self.calls = []

    def __getattr__(self, name):
        method = getattr(self._validator, name)

        def call(**kwargs):
            result = method(**kwargs)
            self.calls.append(
                {"method": name, "role": kwargs.get("role"), "result": typed(result)}
            )
            return result

        return call


def typed(result):
    """Mark an output that is not a typed reference value.

    The reference refuses such outputs. Go types make them impossible, so the
    replay refuses the call instead.
    """
    if (
        isinstance(result, enum.Enum)
        or hasattr(result, "model_dump")
        or (dataclasses.is_dataclass(result) and not isinstance(result, type))
    ):
        return plain(result)
    return {"untyped": type(result).__name__}


def wrap_assembly(module, name, kind):
    original = getattr(module, name)

    def wrapped(case, *, runs, evidence_records, verification_records, validator):
        recorder = ValidatorRecorder(validator)
        row = {
            "kind": kind,
            "case": plain(case),
            "evidence_records": plain(evidence_records),
            "verification": plain(verification_records),
        }
        if kind == "necessity":
            row["runs"] = {
                "baseline": run_record(
                    runs.baseline_task, runs.baseline_run, runs.baseline_evidence
                ),
                "counterfactual": run_record(
                    runs.counterfactual_task,
                    runs.counterfactual_run,
                    runs.counterfactual_evidence,
                ),
            }
        else:
            row["runs"] = {
                side: dict(
                    run_record(item.task, item.run, item.evidence),
                    repetition_id=item.repetition_id,
                )
                for side, item in (
                    ("baseline", runs.baseline),
                    ("repetition", runs.repetition),
                )
            }
        row["binding"] = plain(recorder.binding)
        try:
            evidence = original(
                case,
                runs=runs,
                evidence_records=evidence_records,
                verification_records=verification_records,
                validator=recorder,
            )
        except (TypeError, ValueError):
            row["calls"], row["evidence"] = recorder.calls, None
            ASSEMBLIES.append(row)
            raise
        row["calls"], row["evidence"] = recorder.calls, plain(evidence)
        row["evidence"]["case_digest"] = evidence.case_digest
        ASSEMBLIES.append(row)
        return evidence

    setattr(module, name, wrapped)


CASES = []


def fits(value, hint):
    """Report whether a value has the enum or tuple type that its field names.

    JSON cannot carry these Python types, and Go types make a mismatch
    impossible, so a mismatched case is recorded as untyped.
    """

    origin = typing.get_origin(hint)
    if isinstance(hint, type) and issubclass(hint, enum.Enum):
        return isinstance(value, hint)
    if origin is tuple:
        return isinstance(value, tuple)
    return True


def wrap_case(cls, kind):
    """Record the input fields of each case and whether the reference admits it."""

    original = cls.__post_init__
    hints = typing.get_type_hints(cls)

    def post_init(self):
        names = [
            field.name
            for field in dataclasses.fields(self)
            if not field.name.startswith("_")
        ]
        fields = {name: plain(getattr(self, name)) for name in names}
        typed = all(fits(getattr(self, name), hints.get(name)) for name in names)
        try:
            original(self)
        except (TypeError, ValueError):
            CASES.append(
                {"kind": kind, "case": fields, "typed": typed, "accepted": False}
            )
            raise
        CASES.append({"kind": kind, "case": fields, "typed": typed, "accepted": True})

    cls.__post_init__ = post_init


wrap_case(necessity_validation.BoundedButForCase, "necessity")
wrap_case(repeatability_validation.RepeatabilityConsistencyCase, "repeatability")
wrap_case(behavioral_validation.BehavioralProbeCase, "behavioral")

ASSEMBLIES = []
wrap_assembly(necessity_evidence, "assemble_bounded_but_for_evidence", "necessity")
wrap_assembly(
    repeatability_evidence,
    "assemble_repeatability_consistency_evidence",
    "repeatability",
)
wrap(necessity_validation, "compare_bounded_but_for", "necessity")
wrap(behavioral_validation, "run_behavioral_validation_probe", "behavioral")
wrap(repeatability_validation, "compare_repeatability_consistency", "repeatability")


def main():
    code = pytest.main(["-q", "-p", "no:cacheprovider", "-n", "0", *MODULES])
    OUTPUT.write_text(json.dumps(RECORDS, indent=1) + "\n", encoding="utf-8")
    Path(__file__).with_name("assembly-vectors.json.gz").write_bytes(
        gzip.compress(
            (json.dumps(ASSEMBLIES, indent=1) + "\n").encode("utf-8"), mtime=0
        )
    )
    unique = {json.dumps(item, sort_keys=True): item for item in CASES}
    Path(__file__).with_name("case-vectors.json").write_text(
        json.dumps(list(unique.values()), indent=1) + "\n", encoding="utf-8"
    )
    print(f"recorded {len(unique)} case vectors")
    print(f"pytest exit {code}; recorded {len(RECORDS)} vectors")


if __name__ == "__main__":
    main()
