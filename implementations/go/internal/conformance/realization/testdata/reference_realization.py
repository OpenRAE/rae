"""Record realization evidence vectors from targeted incumbent tests.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/conformance/realization/testdata/reference_realization.py
"""

import dataclasses
import enum
import gzip
import json
import sys
from pathlib import Path

ROOT = Path.cwd()
sys.path.insert(0, str(ROOT / "implementations/python/packages"))
sys.path.insert(0, str(ROOT / "implementations/python/tests"))

import pytest  # noqa: E402
from raes_conformance import _realization_validation as validation  # noqa: E402
from raes_conformance import realization  # noqa: E402
from raes_contracts.contracts.plan_projection import provisioning_plan_model  # noqa: E402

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
        }
    if isinstance(value, (list, tuple)):
        return [plain(item) for item in value]
    if isinstance(value, dict):
        return {plain(key): plain(item) for key, item in value.items()}
    return value


def wrap(name):
    original = getattr(validation, name)

    def wrapped(first, evidence, *rest):
        diagnostics = original(first, evidence, *rest)
        row = {
            "function": name,
            "evidence": plain(evidence),
            "diagnostics": [[item.code, item.address] for item in diagnostics],
        }
        if name == "operation_inventory_diagnostics":
            row["plan"] = provisioning_plan_model(first).model_dump(mode="json")
        if name == "observation_diagnostics":
            request = dataclasses.replace(first, provisioning_plan=None)
            row["request"] = plain(request)
        if rest:
            row["strengths"] = plain(rest[0])
        RECORDS.append(row)
        return diagnostics

    setattr(validation, name, wrapped)
    setattr(realization, "_" + name, wrapped)


def wrap_transformations():
    original = validation.transformation_diagnostics

    def wrapped(evidence):
        diagnostics = original(evidence)
        RECORDS.append(
            {
                "function": "transformation_diagnostics",
                "evidence": plain(evidence),
                "diagnostics": [[item.code, item.address] for item in diagnostics],
            }
        )
        return diagnostics

    validation.transformation_diagnostics = wrapped
    realization._transformation_diagnostics = wrapped


def wrap_strengths():
    original = validation.required_strengths

    def wrapped(envelope):
        strengths = original(envelope)
        RECORDS.append(
            {
                "function": "required_strengths",
                "envelope": plain(envelope),
                "strengths": plain(strengths),
            }
        )
        return strengths

    validation.required_strengths = wrapped
    realization._required_strengths = wrapped


for function in ("operation_inventory_diagnostics", "observation_diagnostics"):
    wrap(function)
wrap_transformations()
wrap_strengths()


def main():
    code = pytest.main(
        [
            "-q",
            "-p",
            "no:cacheprovider",
            "-n",
            "0",
            "implementations/python/tests/test_realization_honesty_conformance.py",
        ]
    )
    Path(__file__).with_name("realization-vectors.json.gz").write_bytes(
        gzip.compress((json.dumps(RECORDS, indent=1) + "\n").encode("utf-8"), mtime=0)
    )
    print(f"pytest exit {code}; recorded {len(RECORDS)} vectors")


if __name__ == "__main__":
    main()
