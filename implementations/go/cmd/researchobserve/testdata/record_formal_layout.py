"""Record formatting metadata, never expected observations, for formal controls."""

from __future__ import annotations

import dataclasses
import enum
import hashlib
import inspect
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[5]
sys.path[:0] = [str(ROOT), str(ROOT / "implementations/python/packages")]

# These imports follow explicit reference-checkout path setup.
from pydantic import BaseModel  # noqa: E402
from pydantic_core import PydanticUndefined  # noqa: E402
from raes import instantiate_scenario, parse_sdl_file  # noqa: E402
from raes_processor.compiler import compile_runtime_model  # noqa: E402
from tools.formal_semantic_validation._replay import _migration_policy_for_case  # noqa: E402

models: dict[str, object] = {}
sources: dict[str, str] = {}
active: set[str] = set()


def merge(a, b):
    if a["kind"] == "scalar":
        return b
    if b["kind"] == "scalar":
        return a
    if a["kind"] != b["kind"] or a.get("name") != b.get("name"):
        raise ValueError("unsupported union representation")
    if "item" in a:
        return {**a, "item": merge(a["item"], b["item"])}
    return a


def pin(cls: type) -> None:
    path = Path(inspect.getfile(cls)).resolve()
    sources[path.relative_to(ROOT).as_posix()] = hashlib.sha256(
        path.read_bytes()
    ).hexdigest()


def shape(value: object) -> dict[str, object]:
    if isinstance(value, enum.Enum):
        cls = type(value)
        pin(cls)
        return {
            "kind": "enum",
            "name": cls.__name__,
            "members": {str(v.value): v.name for v in cls},
        }
    if isinstance(value, BaseModel):
        cls = type(value)
        name = cls.__name__
        pin(cls)
        if name not in active:
            active.add(name)
            previous = {row["name"]: row for row in models.get(name, [])}
            fields = []
            for field, info in cls.model_fields.items():
                row = {
                    "name": field,
                    "shape": shape(getattr(value, field)),
                    "repr": info.repr,
                    "serialized": field in value.model_dump(mode="json"),
                }
                default = info.default
                if info.default_factory in (dict, list, tuple):
                    default = info.default_factory()
                if default is not PydanticUndefined and not isinstance(
                    default, BaseModel
                ):
                    row["default"] = default
                    row["has_default"] = True
                if field in previous:
                    row["shape"] = merge(previous[field]["shape"], row["shape"])
                    row["serialized"] = (
                        row["serialized"] or previous[field]["serialized"]
                    )
                fields.append(row)
            models[name] = fields
            active.remove(name)
        return {"kind": "model", "name": name}
    if isinstance(value, dict):
        children = [shape(v) for v in value.values()]
        if children and any(v != children[0] for v in children):
            raise ValueError("heterogeneous mapping")
        return {"kind": "dict", "item": children[0] if children else {"kind": "scalar"}}
    if isinstance(value, (tuple, list)):
        children = [shape(v) for v in value]
        if children and any(v != children[0] for v in children):
            raise ValueError("heterogeneous sequence")
        return {
            "kind": "tuple" if isinstance(value, tuple) else "list",
            "item": children[0] if children else {"kind": "scalar"},
        }
    if value is not None and not isinstance(value, (str, bool, int, float)):
        raise ValueError(type(value))
    return {"kind": "scalar"}


def main() -> None:
    corpus = json.loads(
        (
            ROOT / "docs/research/formal-semantic-validation/corpus/manifest-v4.json"
        ).read_text()
    )
    for case in corpus["cases"]:
        if case["replay_mode"] == "parse" and case["expected_outcome"] == "accepted":
            path = ROOT / case["fixture_path"]
            shape(
                parse_sdl_file(
                    path, migration_policy=_migration_policy_for_case(ROOT, case, path)
                )
            )
    for name in ("determinism-a.sdl.yaml", "determinism-b.sdl.yaml"):
        path = ROOT / "docs/research/formal-semantic-validation/corpus" / name
        case = {"case_id": "compile-non-vacuity-control"}
        parsed = parse_sdl_file(
            path, migration_policy=_migration_policy_for_case(ROOT, case, path)
        )
        scenario = instantiate_scenario(parsed, parameters={})
        shape(scenario)
        compiled = compile_runtime_model(scenario)
        for row in compiled.realization_requirements:
            for field in dataclasses.fields(row):
                value = getattr(row, field.name)
                if isinstance(value, BaseModel):
                    shape(value)
    payload = {
        "version": 1,
        "sources": dict(sorted(sources.items())),
        "models": dict(sorted(models.items())),
    }
    target = ROOT / "implementations/go/cmd/researchobserve/formal_model_layout.json"
    target.write_text(json.dumps(payload, indent=2, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
