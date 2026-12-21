"""Consumer archive checks and isolated, offline configuration acceptance."""

from __future__ import annotations

import os
import zipfile
from pathlib import Path

import pytest
from raes_contracts.errors import InvalidInputError
from tools.license_inventory import inspect_artifacts


@pytest.mark.parametrize("name", ["../escape", "/absolute", "package/../../escape"])
def test_unsafe_consumer_archive(tmp_path, name):
    wheel = tmp_path / "consumer.whl"
    with zipfile.ZipFile(wheel, "w") as archive:
        archive.writestr(name, "candidate")
    with pytest.raises(InvalidInputError):
        inspect_artifacts([wheel])


def test_consumer_configuration_selects_only_runtime(tmp_path):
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
    assert "typer==" in base and "click==" in base
    assert "pg8000==" not in base and "pg8000==" in distributed
    assert all(name + "==" not in distributed for name in ("mcp", "httpx", "httpcore", "certifi", "pytest", "sphinx"))


@pytest.mark.integration
@pytest.mark.parametrize("artifact", ["wheel", "sdist"])
@pytest.mark.parametrize("configuration", ["base", "distributed"])
def test_isolated_consumer_configuration(tmp_path, artifact, configuration):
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
