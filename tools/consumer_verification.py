"""Artifact-bound offline consumer verification records for release admission."""

from __future__ import annotations

import json
from pathlib import Path

from raes_contracts.errors import InvalidInputError
from tools.release_evidence_admission import digest_file

RESULT_FILENAME = "consumer-verification.json"
PROBES = ("cli", "imports", "mcp", "contracts", "notices")


def artifact_identity(path):
    return {"filename": path.name, "sha256": digest_file(path)[1]}


def passing_result(
    subject,
    installed_artifact,
    profile,
    configuration,
    installed_versions,
    *,
    dependency_legal_evidence,
):
    """Describe probes only after every isolated offline execution has passed."""
    return {
        "schema_version": "raes-consumer-verification/v1",
        "subject": artifact_identity(subject),
        "installed_artifact": artifact_identity(installed_artifact),
        "profile": profile,
        "configuration": configuration,
        "offline": True,
        "isolated": True,
        "probes": dict.fromkeys(PROBES, True),
        "installed_versions": dict(installed_versions),
        "dependency_legal_evidence": dependency_legal_evidence,
    }


def validate_result(
    record, *, subject, installed_artifact, profile, configuration, installed_versions
):
    expected = {
        "schema_version": "raes-consumer-verification/v1",
        "subject": {k: subject[k] for k in ("filename", "sha256")},
        "installed_artifact": {
            k: installed_artifact[k] for k in ("filename", "sha256")
        },
        "profile": profile,
        "configuration": configuration,
        "offline": True,
        "isolated": True,
        "probes": dict.fromkeys(PROBES, True),
        "installed_versions": dict(installed_versions),
        "dependency_legal_evidence": record.get("dependency_legal_evidence")
        if isinstance(record, dict)
        else None,
    }
    if not isinstance(expected["dependency_legal_evidence"], dict):
        raise InvalidInputError("dependency wheel legal evidence is required")
    # Serialized comparison distinguishes booleans from integers.
    if json.dumps(record, sort_keys=True) != json.dumps(expected, sort_keys=True):
        raise InvalidInputError(
            "consumer verification is missing, failed or mismatched"
        )
    return record


def run_consumer_probes(python: Path, scripts: Path, *, cwd, environment):
    """Exercise installed entry points, corpus resources, notices and MCP offline."""
    import subprocess

    def run(command, **kwargs):
        try:
            return subprocess.run(
                command,
                cwd=cwd,
                env=dict(environment),
                text=True,
                capture_output=True,
                check=True,
                timeout=30,
                **kwargs,
            )
        except (OSError, subprocess.SubprocessError) as exc:
            raise InvalidInputError("offline consumer probe failed") from exc

    run(
        [str(python), "-I", "-c", "import raes, raes_contracts, raes_mcp, raes_runtime"]
    )
    run([str(scripts / "raes"), "--help"])
    run(
        [
            str(python),
            "-I",
            "-c",
            """from importlib.resources import files
from importlib.metadata import distribution
assert any(files("raes_contracts").joinpath("_corpus").iterdir())
d = distribution("openrae-sdl")
for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
    paths = [p for p in d.files if p.name == name]
    assert paths and all(d.locate_file(p).read_text().strip() for p in paths)
""",
        ]
    )
    request = (
        "\n".join(
            json.dumps(r)
            for r in (
                {
                    "jsonrpc": "2.0",
                    "id": 1,
                    "method": "initialize",
                    "params": {
                        "protocolVersion": "2024-11-05",
                        "capabilities": {},
                        "clientInfo": {"name": "consumer-verification", "version": "1"},
                    },
                },
                {"jsonrpc": "2.0", "method": "notifications/initialized"},
                {
                    "jsonrpc": "2.0",
                    "id": 2,
                    "method": "tools/call",
                    "params": {"name": "sdl_overview", "arguments": {}},
                },
            )
        )
        + "\n"
    )
    result = run([str(scripts / "raes-mcp")], input=request)
    try:
        replies = [json.loads(line) for line in result.stdout.splitlines()]
        if (
            replies[0]["id"] != 1
            or "result" not in replies[0]
            or replies[1]["id"] != 2
            or replies[1]["result"].get("isError", False)
            or not replies[1]["result"]["content"][0]["text"]
        ):
            raise ValueError("MCP probe failed")
    except (ValueError, KeyError, IndexError, TypeError) as exc:
        raise InvalidInputError("offline consumer MCP probe failed") from exc
