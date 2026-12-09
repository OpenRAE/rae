"""Issue #1712: shared contract model mechanics, value checks and the StrEnum migration."""

from __future__ import annotations

import ast
from collections.abc import Iterator
from enum import StrEnum
from pathlib import Path
from typing import Any

import pytest
from pydantic import GetJsonSchemaHandler, ValidationError, model_serializer
from pydantic.json_schema import JsonSchemaValue
from pydantic_core import CoreSchema
from raes_contracts import _base, _validation
from raes_contracts.contracts import base as public_base
from raes_contracts.contracts.base import (
    FrozenContractModel,
    Sha256DigestString,
    StrictSha256DigestString,
    drop_absent_fields,
    is_empty,
    is_none,
    resolved_json_schema,
)
from raes_contracts.contracts.runtime_facts import RuntimeFactBindingDisposition, RuntimeFactSourceKind

PACKAGES = Path(__file__).resolve().parents[1] / "packages"
DIGEST = "sha256:" + "a" * 64


class _Closed(FrozenContractModel):
    name: str
    digest: Sha256DigestString | None = None


class _Strict(FrozenContractModel):
    digest: StrictSha256DigestString


class _Hooked(FrozenContractModel):
    name: str

    @classmethod
    def __get_pydantic_json_schema__(cls, core_schema: CoreSchema, handler: GetJsonSchemaHandler) -> JsonSchemaValue:
        json_schema = resolved_json_schema(core_schema, handler)
        json_schema["x-test"] = True
        return json_schema


class _Parent(FrozenContractModel):
    child: _Hooked


class _Serialized(FrozenContractModel):
    optional: str | None = None
    refs: tuple[str, ...] = ()
    mode: str = "none"

    @model_serializer(mode="wrap")
    def _serialize(self, handler: Any) -> dict[str, object]:
        payload = drop_absent_fields(handler(self), self, "optional")
        payload = drop_absent_fields(payload, self, "refs", absent=is_empty)
        return drop_absent_fields(payload, self, "mode", absent=lambda value: value == "none")


def test_public_base_path_keeps_shared_class_identity() -> None:
    for name in _base.__all__:
        assert getattr(public_base, name) is getattr(_base, name)


def test_frozen_contract_model_is_closed_and_immutable() -> None:
    model = _Closed(name="a")
    with pytest.raises(ValidationError, match="Extra inputs are not permitted"):
        _Closed.model_validate({"name": "a", "other": 1})
    with pytest.raises(ValidationError, match="Instance is frozen"):
        model.name = "b"
    assert _Closed.model_config["extra"] == "forbid"
    assert _Closed.model_config["frozen"] is True


def test_digest_types_keep_pattern_and_strictness() -> None:
    assert _Closed(name="a", digest=DIGEST).digest == DIGEST
    with pytest.raises(ValidationError, match="String should match pattern"):
        _Closed(name="a", digest="sha256:" + "A" * 64)
    with pytest.raises(ValidationError, match="Input should be a valid string"):
        _Strict.model_validate({"digest": b"sha256:" + b"a" * 64})


def test_resolved_json_schema_edits_the_model_definition() -> None:
    assert _Hooked.model_json_schema()["x-test"] is True
    assert _Parent.model_json_schema()["$defs"]["_Hooked"]["x-test"] is True


def test_drop_absent_fields_removes_only_absent_values() -> None:
    assert _Serialized().model_dump() == {}
    assert _Serialized(optional="", refs=("a",), mode="full").model_dump() == {
        "optional": "",
        "refs": ("a",),
        "mode": "full",
    }
    assert _Serialized.model_json_schema(mode="serialization") == {"additionalProperties": True, "type": "object"}


def test_absence_predicates() -> None:
    assert is_none(None)
    assert not is_none(())
    assert is_empty(())
    assert is_empty(None)
    assert not is_empty(("a",))


def test_value_checks_return_the_checked_value() -> None:
    values = ["a", "b"]
    assert _validation.require_distinct(values, "unused") is values
    assert _validation.require_no_duplicates(values, "unused") is values
    ordered = ("a", "b")
    assert _validation.require_sorted_unique(ordered, "unused") is ordered
    assert _validation.require_sorted_and_unique(ordered, "unused") is ordered
    assert _validation.require_non_blank(" a ", "unused") == " a "


@pytest.mark.parametrize(
    ("check", "message"),
    [
        (lambda: _validation.require_distinct(["a", "a"], "refs repeat"), "refs repeat"),
        (lambda: _validation.require_no_duplicates(["a", "a"], "refs"), "refs must not contain duplicates"),
        (lambda: _validation.require_sorted_unique(("b", "a"), "refs order"), "refs order"),
        (lambda: _validation.require_sorted_unique(("a", "a"), "refs order"), "refs order"),
        (lambda: _validation.require_sorted_and_unique(("b", "a"), "refs"), "refs must be sorted and unique"),
        (lambda: _validation.require_non_blank(" \t", "blank text"), "blank text"),
    ],
)
def test_value_checks_raise_the_caller_message(check: Any, message: str) -> None:
    with pytest.raises(ValueError) as caught:
        check()
    assert str(caught.value) == message


class _UnformattableLabel(str):
    __slots__ = ()

    def __format__(self, spec: str) -> str:
        raise RuntimeError("formatted")


def test_value_checks_build_template_messages_only_on_failure() -> None:
    label = _UnformattableLabel("refs")
    assert _validation.require_distinct(["a"], "{label} repeat", label=label) == ["a"]
    assert _validation.require_no_duplicates(["a"], label) == ["a"]
    assert _validation.require_sorted_unique(("a",), "{label} order", label=label) == ("a",)
    assert _validation.require_non_blank("a", "{label} blank", label=label) == "a"
    with pytest.raises(ValueError, match="^refs repeat 'x'$"):
        _validation.require_distinct(["x", "x"], "{label} repeat {item!r}", label="refs", item="x")
    with pytest.raises(ValueError, match="^literal {braces}$"):
        _validation.require_distinct(["x", "x"], "literal {braces}")


class _GrowingList(list[str]):
    """A list that appends a copy of its first item while it is iterated."""

    def __iter__(self) -> Iterator[str]:
        items = list(super().__iter__())
        if len(self) == 1:
            self.append(items[0])
        return iter(items)


def test_duplicate_check_reads_the_length_after_iteration() -> None:
    growing = _GrowingList(["a"])
    with pytest.raises(ValueError, match="^grown$"):
        _validation.require_distinct(growing, "grown")


def test_sorted_check_compares_against_a_tuple() -> None:
    with pytest.raises(ValueError, match="^list input$"):
        _validation.require_sorted_unique(["a", "b"], "list input")


def test_strenum_auto_values_stay_lowercase_names() -> None:
    assert RuntimeFactSourceKind.SECRET_REFERENCE.value == "secret_reference"
    assert RuntimeFactBindingDisposition.SECRET_UNAVAILABLE.value == "secret_unavailable"
    assert str(RuntimeFactSourceKind.SECRET_REFERENCE) == "secret_reference"
    assert f"{RuntimeFactSourceKind.OBSERVATION}" == "observation"
    assert issubclass(RuntimeFactSourceKind, StrEnum)


def test_no_str_enum_mixin_remains_in_packages() -> None:
    offenders = []
    for path in sorted(PACKAGES.rglob("*.py")):
        for node in ast.walk(ast.parse(path.read_text(encoding="utf-8"))):
            if isinstance(node, ast.ClassDef):
                bases = {ast.unparse(base) for base in node.bases}
                if "str" in bases and bases & {"Enum", "enum.Enum"}:
                    offenders.append(f"{path.relative_to(PACKAGES)}:{node.lineno}")
    assert offenders == []
