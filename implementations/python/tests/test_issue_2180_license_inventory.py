"""Typed authority and bounded artifact inspection checks (issue 2180)."""

import json
import re
import shutil
import zipfile
from pathlib import Path

import pytest
from raes_contracts.digests import sha256_hex
from raes_contracts.errors import InvalidInputError
from tools.license_inventory import inspect_artifacts, read_inventory
from tools.license_policy import read_policy

ROOT = Path(__file__).resolve().parents[3]
AUTHORITY = "implementations/tooling/license-inventory.json"


def seed(tmp_path):
    shutil.copytree(ROOT / "implementations/tooling", tmp_path / "implementations/tooling")
    return tmp_path


def test_read_inventory():
    assert read_inventory(ROOT).components


@pytest.mark.parametrize("mutation", ["unknown", "duplicate", "dangling", "unsafe", "drift"])
def test_invalid_authority(tmp_path, mutation):
    root = seed(tmp_path)
    path = root / AUTHORITY
    data = json.loads(path.read_text())
    if mutation == "unknown":
        data["waiver"] = True
    elif mutation == "duplicate":
        path.write_text('{"schema_version":"1","schema_version":"1"}')
        with pytest.raises(InvalidInputError):
            read_inventory(root)
        return
    elif mutation == "dangling":
        data["edges"][0]["child"] = "absent"
    elif mutation == "unsafe":
        data["components"][0]["paths"] = ["../escape"]
    else:
        data["policy_sha256"] = "0" * 64
    path.write_text(json.dumps(data))
    with pytest.raises(InvalidInputError):
        read_inventory(root)


def test_snapshot_drift(tmp_path):
    root = seed(tmp_path)
    snapshot = root / "implementations/tooling/licenses/blueoak-v16.json"
    snapshot.write_bytes(snapshot.read_bytes() + b" ")
    with pytest.raises(InvalidInputError):
        read_policy(root)


@pytest.mark.parametrize("binary", ["sample/native.so", "sample/libnative.so.1"])
def test_archive_inspection(tmp_path, binary):
    archive = tmp_path / "test.whl"
    with zipfile.ZipFile(archive, "w") as z:
        z.writestr(
            "sample-1.dist-info/METADATA",
            "Name: sample\nVersion: 1\nLicense-Expression: LGPL-3.0-only\nRequires-Dist: nested\n",
        )
        z.writestr(binary, b"native")
    observed = inspect_artifacts([archive])
    assert observed.components[0].expression == "LGPL-3.0-only"
    assert observed.components[0].dependencies == ("nested",)
    assert not observed.notices
    assert observed.files
    assert observed.artifacts == ((archive.name, sha256_hex(archive.read_bytes())),)
    assert observed.provenance == ((binary, sha256_hex(b"native")),)


@pytest.mark.parametrize("member", ["../escape", "/absolute", "a/../b"])
def test_unsafe_archive_members(tmp_path, member):
    archive = tmp_path / "test.whl"
    with zipfile.ZipFile(archive, "w") as z:
        z.writestr(member, "x")
    with pytest.raises(InvalidInputError):
        inspect_artifacts([archive])


def test_fipa_preserved():
    data = json.loads((ROOT / "contracts/concept-authority/fipa-communicative-acts-source-v1.json").read_text())
    assert len(data["communicative_acts"]) == 22
    assert (
        data["license_notice"]
        == "Copyright © 1996-2002 Foundation for Intelligent Physical Agents. The specification notice grants no permission to use third-party intellectual property."
    )


def test_archive_expansion_is_bounded(tmp_path):
    from tools.verified_tree_archive import TreeLimits

    archive = tmp_path / "test.whl"
    with zipfile.ZipFile(archive, "w") as z:
        z.writestr("file", b"x" * 100)
    with pytest.raises(InvalidInputError):
        inspect_artifacts([archive], limits=TreeLimits(1, 0, 0, 50, False))


def test_nested_archive_is_unresolved(tmp_path):
    import io

    nested = io.BytesIO()
    with zipfile.ZipFile(nested, "w") as z:
        z.writestr("LICENSE", "LGPL-3.0-only")
    archive = tmp_path / "outer.whl"
    with zipfile.ZipFile(archive, "w") as z:
        z.writestr("opaque.dat", nested.getvalue())
    with pytest.raises(InvalidInputError, match="nested"):
        inspect_artifacts([archive])


def test_archive_digest_changes_with_member_bytes(tmp_path):
    archive = tmp_path / "test.whl"
    results = []
    for payload in (b"original", b"changed"):
        with zipfile.ZipFile(archive, "w") as z:
            z.writestr("LICENSE", payload)
        results.append(inspect_artifacts([archive]))
    assert results[0].files != results[1].files
    assert results[0].notices != results[1].notices


def test_normalization_proof_drift(tmp_path):
    root = seed(tmp_path)
    proof = root / "implementations/tooling/licenses/notices/defusedxml/LICENSE"
    proof.write_text("unrelated license")
    with pytest.raises(InvalidInputError):
        read_policy(root)


@pytest.mark.parametrize("case", ["changed", "missing-notice", "scanner", "pdf", "unknown-component", "unknown-edge"])
def test_artifact_reconciliation_rejects_unreviewed_bytes(tmp_path, case):
    from tools.license_inventory import Component, Evidence, Inventory, Observed, ObservedComponent
    from tools.license_policy import evaluate_licenses

    notice = Evidence("LICENSE", "0" * 64, "test")
    record = Component("root", "sample", "1", "software", "MIT", "MIT", ("MIT",), (notice,), (), ())
    files = (("LICENSE", "0" * 64, "root"), ("THIRD_PARTY_NOTICES.md", "0" * 64, "root"))
    graph = Inventory(tmp_path, "", ("test",), ("base",), (("test", "base", ("root",)),), (record,), (), files, ())
    observed_files = [(path, digest) for path, digest, _ in files]
    components = [ObservedComponent("sample", "1", "MIT", ())]
    notices = list(observed_files)
    if case == "changed":
        observed_files[0] = ("LICENSE", "1" * 64)
    elif case == "missing-notice":
        notices.pop()
        observed_files.pop()
    elif case == "scanner":
        observed_files.append(("sonar/scanner.py", "1" * 64))
    elif case == "pdf":
        observed_files.append(("SC00037J.pdf", "1" * 64))
    elif case == "unknown-component":
        components.append(ObservedComponent("hidden", "1", "LGPL-3.0-only", ()))
    else:
        components[0] = ObservedComponent("sample", "1", "MIT", ("hidden",))
    result = evaluate_licenses(
        read_policy(ROOT), graph, Observed(tuple(observed_files), tuple(components), tuple(notices), ())
    )
    rules = {f.rule_id for f in result.failures}
    expected = (
        "edge-reconciliation"
        if case == "unknown-edge"
        else "component-reconciliation"
        if case == "unknown-component"
        else "file-reconciliation"
    )
    assert f"license-{expected}" in rules


def test_managed_version_bump_preserves_only_the_version_literal(tmp_path):
    from dataclasses import replace

    from tools.license_inventory import source_digest
    from tools.license_policy import evaluate_licenses

    relative = "implementations/python/packages/raes/_version.py"
    path = tmp_path / relative
    path.parent.mkdir(parents=True)
    original = re.sub(
        rb'(?m)^(__version__ = ")[^"]+(" {2}# x-release-please-version)$',
        rb"\g<1>0.15.0\g<2>",
        (ROOT / relative).read_bytes(),
    )
    pin = source_digest(ROOT, relative)
    graph = replace(read_inventory(ROOT), repo_root=tmp_path, files=((relative, pin, "openrae-sdl"),))
    path.write_bytes(original.replace(b'"0.15.0"', b'"0.15.1"'))
    assert source_digest(tmp_path, relative) == pin
    assert "license-source-digest" not in {f.rule_id for f in evaluate_licenses(read_policy(ROOT), graph).failures}
    path.write_bytes(path.read_bytes() + b"\n# unreviewed edit\n")
    assert "license-source-digest" in {f.rule_id for f in evaluate_licenses(read_policy(ROOT), graph).failures}


def test_all_shipped_checkout_sources_have_ownership():
    import subprocess
    import tomllib

    paths = set(
        subprocess.check_output(
            ["git", "ls-files", "contracts", "implementations/python/packages"], cwd=ROOT, text=True
        ).splitlines()
    )
    paths.update(
        {
            "README.md",
            "LICENSE",
            "THIRD_PARTY_NOTICES.md",
            "implementations/python/pyproject.toml",
            "implementations/python/hatch_build.py",
        }
    )
    project = tomllib.loads((ROOT / "implementations/python/pyproject.toml").read_text())
    included = project["tool"]["hatch"]["build"]["targets"]["sdist"]["force-include"]
    paths.update(source.removeprefix("../../") for source, member in included.items() if member.startswith("packages/"))
    assert paths <= {path for path, _, _ in read_inventory(ROOT).files}
