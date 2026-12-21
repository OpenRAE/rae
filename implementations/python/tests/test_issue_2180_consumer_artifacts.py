"""Consumer archive checks and isolated, offline configuration acceptance."""

from __future__ import annotations

import os
import zipfile
from pathlib import Path

import pytest
from raes_contracts.errors import InvalidInputError

from tools.license_inventory import inspect_artifacts


@pytest.mark.parametrize("name", ["../escape", "/absolute", "package/../../escape"])
def test_unsafe_consumer_archive(tmp_path: Path, name: str) -> None:
    wheel = tmp_path / "consumer.whl"
    with zipfile.ZipFile(wheel, "w") as archive:
        archive.writestr(name, "candidate")
    with pytest.raises(InvalidInputError):
        inspect_artifacts([wheel])


def test_consumer_configuration_selects_only_runtime(tmp_path: Path) -> None:
    from tools.python_closure import consumer_requirements

    root = Path(__file__).resolve().parents[3]
    from tools.python_closure_profiles import load_python_closure_profile

    profile = load_python_closure_profile(root, "public-linux-x86_64-cp314-all-extras")
    wheel = tmp_path / "sample.whl"
    with zipfile.ZipFile(wheel, "w") as archive:
        archive.writestr(
            "sample-1.dist-info/METADATA",
            'Metadata-Version: 2.4\nName: openrae-sdl\nVersion: 1\nRequires-Dist: typer\nProvides-Extra: distributed\nRequires-Dist: pg8000; extra == "distributed"\n',
        )
    base = consumer_requirements(profile, wheel, "base")
    distributed = consumer_requirements(profile, wheel, "distributed")
    assert "typer==" in base
    assert "click==" in base
    assert "pg8000==" not in base
    assert "pg8000==" in distributed
    assert all(name + "==" not in distributed for name in ("mcp", "httpx", "httpcore", "certifi", "pytest", "sphinx"))


@pytest.mark.integration
@pytest.mark.parametrize("artifact", ["wheel", "sdist"])
@pytest.mark.parametrize("configuration", ["base", "distributed"])
def test_isolated_consumer_configuration(tmp_path: Path, artifact: str, configuration: str) -> None:
    import json
    import subprocess

    from tools.python_closure import _smoke
    from tools.python_closure_profiles import load_python_closure_profile
    from tools.release_evidence_sbom import observed_installation

    bundle = os.environ.get("RAES_CONSUMER_ARTIFACT_DIR")
    wheelhouse = os.environ.get("RAES_CONSUMER_WHEELHOUSE")
    if not bundle or not wheelhouse:
        pytest.skip("requires built consumer artifacts and a verified offline wheelhouse from CI")
    root = Path(__file__).resolve().parents[3]
    directory = Path(bundle) / ("from-sdist" if artifact == "sdist" else "")
    candidates = list(directory.glob("*.whl"))
    assert len(candidates) == 1
    profile = load_python_closure_profile(root, "public-linux-x86_64-cp314-all-extras")
    environment = tmp_path / "installed"
    _smoke(profile, candidates[0], environment, wheelhouse=Path(wheelhouse), offline=True, configuration=configuration)
    installed = observed_installation(environment)
    assert not set(installed) & {"mcp", "httpx", "httpcore", "certifi", "pytest", "sphinx"}
    assert ({"pg8000", "temporalio"} <= set(installed)) == (configuration == "distributed")
    observed = inspect_artifacts([candidates[0]])
    assert {"LICENSE", "THIRD_PARTY_NOTICES.md"} <= {Path(name).name for name, _ in observed.notices}
    assert any("/_corpus/" in name for name, _ in observed.files)
    clean = {k: v for k, v in os.environ.items() if k not in {"PYTHONPATH", "PYTHONHOME", "VIRTUAL_ENV"}}
    clean["HOME"] = str(tmp_path)
    python = environment / "bin/python"
    subprocess.run(
        [str(python), "-I", "-c", "import raes, raes_contracts, raes_mcp, raes_runtime"],
        cwd=tmp_path,
        env=clean,
        check=True,
        capture_output=True,
    )
    subprocess.run([str(environment / "bin/raes"), "--help"], cwd=tmp_path, env=clean, check=True, capture_output=True)
    request = (
        json.dumps(
            {
                "jsonrpc": "2.0",
                "id": 1,
                "method": "initialize",
                "params": {
                    "protocolVersion": "2024-11-05",
                    "capabilities": {},
                    "clientInfo": {"name": "acceptance", "version": "1"},
                },
            }
        )
        + "\n"
    )
    request += json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized"}) + "\n"
    request += (
        json.dumps(
            {"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "sdl_overview", "arguments": {}}}
        )
        + "\n"
    )
    result = subprocess.run(
        [str(environment / "bin/raes-mcp")],
        input=request,
        text=True,
        cwd=tmp_path,
        env=clean,
        check=True,
        capture_output=True,
        timeout=30,
    )
    replies = [json.loads(line) for line in result.stdout.splitlines()]
    assert replies[0]["id"] == 1
    assert replies[1]["id"] == 2
    assert not replies[1]["result"].get("isError", False)
    assert replies[1]["result"]["content"][0]["text"]


@pytest.mark.parametrize("mutation", ["none", "boolean", "missing-legal", "profile"])
def test_consumer_verification_record_is_exact(tmp_path: Path, mutation: str) -> None:
    from tools.consumer_verification import artifact_identity, passing_result, validate_result

    artifact = tmp_path / "consumer.whl"
    artifact.write_bytes(b"reviewed artifact")
    identity = artifact_identity(artifact)
    versions = {"openrae-sdl": "1"}
    record = passing_result(artifact, artifact, "test", "base", versions, dependency_legal_evidence={})
    changes = {
        "boolean": {"offline": 1},
        "missing-legal": {"dependency_legal_evidence": None},
        "profile": {"profile": "other"},
    }
    record.update(changes.get(mutation, {}))
    arguments = {
        "subject": identity,
        "installed_artifact": identity,
        "profile": "test",
        "configuration": "base",
        "installed_versions": versions,
    }
    if mutation == "none":
        assert validate_result(record, **arguments) == record
    else:
        with pytest.raises(InvalidInputError):
            validate_result(record, **arguments)


@pytest.mark.parametrize("mutation", ["none", "execution", "invalid-json", "error-reply"])
def test_offline_consumer_probes_fail_closed(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, mutation: str) -> None:
    import json
    import subprocess
    from collections.abc import Sequence

    from tools.consumer_verification import run_consumer_probes

    commands: list[Sequence[str]] = []

    def run(command: Sequence[str], **kwargs: object) -> subprocess.CompletedProcess[str]:
        commands.append(command)
        assert kwargs["cwd"] == tmp_path
        assert kwargs["env"] == {"PATH": "/offline/bin"}
        assert kwargs["check"] is True
        assert kwargs["timeout"] == 30
        if mutation == "execution":
            raise subprocess.TimeoutExpired(command, 30)
        replies = [
            {"id": 1, "result": {}},
            {"id": 2, "result": {"isError": mutation == "error-reply", "content": [{"text": "overview"}]}},
        ]
        output = "invalid" if mutation == "invalid-json" else "\n".join(json.dumps(reply) for reply in replies)
        return subprocess.CompletedProcess(command, 0, stdout=output)

    monkeypatch.setattr(subprocess, "run", run)
    arguments = {"cwd": tmp_path, "environment": {"PATH": "/offline/bin"}}
    if mutation == "none":
        run_consumer_probes(tmp_path / "python", tmp_path, **arguments)
        assert len(commands) == 4
    else:
        with pytest.raises(InvalidInputError):
            run_consumer_probes(tmp_path / "python", tmp_path, **arguments)
