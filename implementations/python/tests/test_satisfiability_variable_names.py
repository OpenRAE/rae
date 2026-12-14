"""Variable identity compatibility in both satisfiability evidence contracts."""

from __future__ import annotations

import json
from pathlib import Path

import pytest
from jsonschema import Draft202012Validator
from pydantic import ValidationError
from raes_processor.satisfiability.evidence import ConstraintSymbolModel

_NAMES = [
    ("n", True),
    ("1n", True),
    ("123", True),
    ("kit.1n", True),
    ("kit.__private.1n", True),
    ("__private.1n", True),
    ("LegacyCount", True),
    ("A" * 128, True),
    ("a" * 64 + "." + "1" * 63, True),
    ("A" * 129, False),
    ("a" * 64 + "." + "1" * 64, False),
    ("1" * 65, False),
    ("a" * 65 + ".n", False),
    ("kit." + "a" * 65, False),
    ("Kit.1n", False),
    ("kit.__private", False),
    ("__private", False),
    ("bad..n", False),
    ("_n", False),
    ("1n\n", False),
    ("kit.1n\n", False),
    ("${1n}", False),
    ("", False),
]


@pytest.mark.parametrize(("name", "accepted"), _NAMES)
def test_reference_model_variable_identity(name: str, accepted: bool) -> None:
    payload = {"symbol_id": "symbol:example", "variable": name, "sort": "integer", "domain": [0, 1]}
    if accepted:
        assert ConstraintSymbolModel.model_validate(payload).variable == name
    else:
        with pytest.raises(ValidationError):
            ConstraintSymbolModel.model_validate(payload)


@pytest.mark.parametrize("revision", ["v1", "v2"])
@pytest.mark.parametrize(("name", "accepted"), _NAMES)
def test_published_schema_variable_identity(revision: str, name: str, accepted: bool) -> None:
    repo = Path(__file__).resolve().parents[3]
    path = repo / "contracts" / "schemas" / "satisfiability" / f"scenario-satisfiability-evidence-{revision}.json"
    schema = json.loads(path.read_text(encoding="utf-8"))
    validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/ConstraintSymbolModel"})
    payload = {"symbol_id": "symbol:example", "variable": name, "sort": "integer", "domain": [0, 1]}
    assert validator.is_valid(payload) is accepted
