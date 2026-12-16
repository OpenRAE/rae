"""Reference evidence follows the pinned Python tree when history changes."""

from __future__ import annotations

import importlib
import json
import subprocess
import sys
from pathlib import Path

import pytest


@pytest.mark.parametrize(
    "name",
    ["instantiation", "migration", "module", "module_policy", "rewrite", "shared_rule", "transformation"],
)
def test_operation_recorders_reproduce_frozen_fixtures(monkeypatch, name):
    root = Path(__file__).resolve().parents[3]
    monkeypatch.syspath_prepend(str(root / "tools"))
    recorder = importlib.import_module(f"tools.parity_{name}_vectors")
    monkeypatch.setattr(sys, "argv", [recorder.__file__, "--check"])
    assert recorder.main() == 0


@pytest.mark.parametrize("name", ["sdl_constructors", "sdl_field_patterns"])
def test_reference_recording_keeps_exact_tree_identity_after_history_change(monkeypatch, name):
    root = Path(__file__).resolve().parents[3]
    monkeypatch.syspath_prepend(str(root / "tools"))
    recorder = importlib.import_module("tools.parity_" + name)
    document = json.loads((root / "implementations/go/contract/admission/testdata/sdl-constructors.json").read_text())
    reference = document["reference"]

    def record():
        return recorder.record(document) if name == "sdl_constructors" else recorder.records()

    monkeypatch.setattr(subprocess, "check_output", lambda *_args, **_kwargs: reference + "\n")
    expected = record()
    monkeypatch.setattr(subprocess, "check_output", lambda *_args, **_kwargs: "a" * 40 + "\n")

    def unchanged(arguments, *, cwd, **_kwargs):
        assert arguments == ["git", "diff", "--quiet", reference, "--", "implementations/python/packages/raes"]
        assert cwd == root
        return subprocess.CompletedProcess(arguments, 0)

    monkeypatch.setattr(subprocess, "run", unchanged)
    assert record() == expected
    monkeypatch.setattr(subprocess, "run", lambda arguments, **_kwargs: subprocess.CompletedProcess(arguments, 1))
    with pytest.raises(ValueError, match="reference commit differs"):
        record()


@pytest.mark.parametrize("change", ["history", "source", "package-hash", "dependency", "write"])
def test_authoring_provenance_preserves_verified_pins(monkeypatch, tmp_path: Path, change: str) -> None:
    recorder = importlib.import_module("tools.parity_authoring_vectors")
    expected = {"reference_commit": "a" * 40, "reference_package_sha256": "c" * 64, "dependencies": {"pydantic": "1"}}
    documents = {"reference.json": {"cases": []}, "imports.json": [], "versions.json": [], "provenance.json": expected}
    for name, document in documents.items():
        (tmp_path / name).write_text(json.dumps(document, indent=2, ensure_ascii=True) + "\n")
    originals = {path.name: path.read_bytes() for path in tmp_path.iterdir()}
    actual = {**expected, "reference_commit": "b" * 40}
    if change == "package-hash":
        actual["reference_package_sha256"] = "d" * 64
    elif change == "dependency":
        actual["dependencies"] = {"pydantic": "2"}
    monkeypatch.setattr(recorder, "VECTORS", tmp_path)
    monkeypatch.setattr(recorder, "provenance", lambda: dict(actual))
    calls = []

    def verify(reference):
        calls.append(reference)
        if change == "source":
            raise ValueError("reference commit differs from the fixture")

    monkeypatch.setattr(recorder, "verify_reference_tree", verify, raising=False)
    if change == "source":
        with pytest.raises(ValueError, match="reference commit differs"):
            recorder.record_presentation(True)
    elif change == "write":
        assert recorder.record_presentation(False)
        assert json.loads((tmp_path / "provenance.json").read_bytes()) == actual
    else:
        assert recorder.record_presentation(True) is (change == "history")
    assert calls == ([] if change == "write" else [expected["reference_commit"]])
    if change != "write":
        assert {path.name: path.read_bytes() for path in tmp_path.iterdir()} == originals
