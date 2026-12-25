"""Installed-distribution acceptance tests for the bundled contract corpus (#537).

These build the real ``raes`` wheel, install it into a throwaway virtualenv,
and exercise conformance + SDL semantic validation **with no repository
``contracts/`` tree on the path** — so a source-checkout fallback cannot mask a
missing wheel payload (the failure mode the issue exists to prevent). A passing
unit suite or a Git tag is not evidence that the wheel actually contains the
corpus; building and installing it is.

Marked ``integration`` because they build/install artifacts and read the real
repo on disk; they run in ``nox -s integration`` and the ``verify`` graph, not
the default fast unit sweep.
"""

from __future__ import annotations

import json
import os
import platform
import shutil
import subprocess
import sys
import tomllib
import zipfile
from pathlib import Path

import pytest

pytestmark = pytest.mark.integration

PROJECT_ROOT = Path(__file__).resolve().parents[1]  # implementations/python
REPO_ROOT = PROJECT_ROOT.parents[1]
REPO_CONTRACTS = REPO_ROOT / "contracts"

_CORPUS_PREFIX = "raes_contracts/_corpus/"
_FAMILY_PROBES = {
    "profiles": "raes_contracts/_corpus/profiles/backend/provisioning-only.json",
    "scientific-completeness": "raes_contracts/_corpus/profiles/scientific-completeness/scientific-scenario-completeness-rev1.json",
    "fixtures": "raes_contracts/_corpus/fixtures/",
    "concept-authority": "raes_contracts/_corpus/concept-authority/behavioral-relations-v1.json",
    "schemas": "raes_contracts/_corpus/schemas/",
    "provenance": "raes_contracts/_corpus/provenance/sdl-lineage-ledger-v2.json",
}

_NOTICE_PATH = "raes_contracts/_corpus/provenance/THIRD_PARTY_NOTICES.md"

_UV = shutil.which("uv")
requires_uv = pytest.mark.skipif(_UV is None, reason="uv toolchain not available")


def _run(cmd: list[str], **kwargs) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, text=True, capture_output=True, timeout=600, **kwargs)


def _sanitized_runtime_env(home: Path) -> dict[str, str]:
    """A minimal env for invoking the *installed* distribution.

    Deliberately omits ``PYTHONPATH`` so the repo's ``packages/`` source tree
    cannot leak onto ``sys.path`` and mask a broken wheel payload.
    """

    return {"PATH": os.environ.get("PATH", ""), "HOME": str(home)}


def _current_python_closure_profile() -> str:
    abi = f"cp{sys.version_info.major}{sys.version_info.minor}"
    machine = platform.machine().lower()
    if sys.platform.startswith("linux") and machine in {"amd64", "x86_64"}:
        return f"public-linux-x86_64-{abi}-all-extras"
    if sys.platform.startswith("linux") and machine in {"aarch64", "arm64"} and abi == "cp314":
        return "public-linux-arm64-cp314-all-extras"
    if sys.platform == "darwin" and machine in {"aarch64", "arm64"} and abi == "cp314":
        return "public-macos-arm64-cp314-all-extras"
    pytest.skip("installed corpus smoke has no reviewed closure for this interpreter/platform tuple")


@pytest.fixture(scope="module")
def built_wheel(tmp_path_factory: pytest.TempPathFactory) -> Path:
    out_dir = tmp_path_factory.mktemp("wheel")
    result = _run(
        [
            _UV,
            "build",
            "--wheel",
            "--build-constraints",
            str(REPO_ROOT / "implementations" / "tooling" / "python" / "build-constraints.txt"),
            "--require-hashes",
            "--out-dir",
            str(out_dir),
        ],
        cwd=PROJECT_ROOT,
    )
    assert result.returncode == 0, f"wheel build failed:\n{result.stdout}\n{result.stderr}"
    wheels = list(out_dir.glob("openrae_sdl-*.whl"))
    assert len(wheels) == 1, f"expected exactly one wheel, found {wheels}"
    return wheels[0]


@pytest.fixture(scope="module")
def installed_python(built_wheel: Path, tmp_path_factory: pytest.TempPathFactory) -> Path:
    venv_dir = tmp_path_factory.mktemp("venv")
    py = (
        venv_dir
        / ("Scripts" if sys.platform == "win32" else "bin")
        / ("python.exe" if sys.platform == "win32" else "python")
    )
    install = _run(
        [
            sys.executable,
            "-m",
            "tools.python_closure",
            "smoke",
            "--profile",
            _current_python_closure_profile(),
            "--candidate",
            str(built_wheel),
            "--environment",
            str(venv_dir),
        ],
        cwd=REPO_ROOT,
    )
    assert install.returncode == 0, f"wheel install failed:\n{install.stdout}\n{install.stderr}"
    # The throwaway venv must not contain the source-tree corpus.
    assert not (venv_dir / "contracts").exists()
    return py


@requires_uv
@pytest.mark.parametrize("family", sorted(_FAMILY_PROBES))
def test_built_wheel_bundles_each_corpus_family(built_wheel: Path, family: str):
    """The built wheel must physically contain every normative corpus family."""

    with zipfile.ZipFile(built_wheel) as zf:
        names = zf.namelist()
    corpus_names = [n for n in names if n.startswith(_CORPUS_PREFIX)]
    assert corpus_names, "wheel ships no raes_contracts/_corpus payload at all"
    probe = _FAMILY_PROBES[family]
    assert any(n == probe or n.startswith(probe) for n in names), (
        f"corpus family {family!r} ({probe}) missing from wheel"
    )


@requires_uv
def test_built_wheel_includes_third_party_notice(built_wheel: Path):
    with zipfile.ZipFile(built_wheel) as zf:
        notice = zf.read(_NOTICE_PATH).decode("utf-8")
    assert "Copyright (c) 2022 CR14" in notice
    assert "fe83e8281fc4b954967fbaa5a0d099007ddcb06c" in notice


@requires_uv
def test_installed_wheel_hard_cuts_sdl_import_namespace(installed_python: Path, tmp_path: Path):
    """The wheel exposes the canonical RAES owners."""

    script = "import raes\nimport raes_contracts\nassert raes.parse_sdl\nassert raes_contracts.__doc__\n"
    result = _run(
        [str(installed_python), "-c", script],
        cwd=tmp_path,
        env=_sanitized_runtime_env(tmp_path),
    )
    assert result.returncode == 0, f"canonical namespace check failed:\n{result.stdout}\n{result.stderr}"


@requires_uv
def test_installed_wheel_version_entrypoint_stays_lazy(installed_python: Path, tmp_path: Path):
    """The generated console script must retain the exact-version import boundary."""

    environment = _sanitized_runtime_env(tmp_path)
    raes = installed_python.parent / ("raes.exe" if sys.platform == "win32" else "raes")
    expected = _run(
        [
            str(installed_python),
            "-c",
            "from importlib.metadata import version; print(f\"raes {version('openrae-sdl')}\")",
        ],
        cwd=tmp_path,
        env=environment,
    )
    result = _run([str(raes), "--version"], cwd=tmp_path, env=environment)

    assert expected.returncode == 0, expected.stderr
    assert result.returncode == 0, result.stderr
    assert result.stdout == expected.stdout

    inspection = """
import sys
from importlib.metadata import entry_points

entrypoint = next(item for item in entry_points(group="console_scripts") if item.name == "raes")
assert entrypoint.value == "raes_cli.entrypoint:main", entrypoint.value
sys.argv = ["raes", "-V"]
entrypoint.load()()
assert "raes_cli.main" not in sys.modules
assert not any(name == "raes_contracts" or name.startswith("raes_contracts.") for name in sys.modules)
"""
    inspected = _run([str(installed_python), "-c", inspection], cwd=tmp_path, env=environment)
    assert inspected.returncode == 0, f"installed entry-point check failed:\n{inspected.stdout}\n{inspected.stderr}"


@requires_uv
def test_corpus_discoverable_via_importlib_resources_from_installed_wheel(installed_python: Path, tmp_path: Path):
    """Acceptance: the corpus is discoverable via ``importlib.resources`` from
    the installed distribution, resolved out of site-packages — NOT the repo
    ``contracts/`` tree."""

    script = (
        "import json\n"
        "from raes_contracts.corpus import corpus_root, corpus_family_root\n"
        "from raes_contracts.provenance import load_sdl_lineage_ledger, sdl_lineage_ledger_path\n"
        "from raes_contracts.contracts.evidence_output_contracts import evidence_output_registrations, resolve_evidence_output_contract\n"
        "evidence_fixtures = {\n"
        "  'experiment-evidence-record-v1': 'experiment-core/experiment-evidence-record-v1/valid/reference.json',\n"
        "  'participant-behavior-history-event-stream-v1': 'control-plane/participant-behavior-history-event-stream-v1/valid/terminal-observation.json',\n"
        "}\n"
        "assert set(evidence_output_registrations()) == set(evidence_fixtures)\n"
        "for contract_id, fixture_path in evidence_fixtures.items():\n"
        "  document = json.loads((corpus_family_root('fixtures') / fixture_path).read_text())\n"
        "  resolve_evidence_output_contract(contract_id).validate(document)\n"
        "root = corpus_root()\n"
        "print(json.dumps({\n"
        "  'root': str(root),\n"
        "  'backend_profile': (corpus_family_root('profiles')/'backend'/'provisioning-only.json').exists(),\n"
        "  'scientific_completeness': (corpus_family_root('profiles')/'scientific-completeness'/'scientific-scenario-completeness-rev1.json').exists(),\n"
        "  'controlled_vocab': (corpus_family_root('concept-authority')/'controlled-vocabularies-v1.json').exists(),\n"
        "  'activitystreams_source': (corpus_family_root('concept-authority')/'w3c-activitystreams-activity-types-source-v1.json').exists(),\n"
        "  'fipa_source': (corpus_family_root('concept-authority')/'fipa-communicative-acts-source-v1.json').exists(),\n"
        "  'fixtures_dir': corpus_family_root('fixtures').is_dir(),\n"
        "  'schemas_dir': corpus_family_root('schemas').is_dir(),\n"
        "  'lineage_file': sdl_lineage_ledger_path().name,\n"
        "  'lineage_subjects': [s.subject_id for s in load_sdl_lineage_ledger().subjects],\n"
        "}))\n"
    )
    result = _run(
        [str(installed_python), "-c", script],
        cwd=tmp_path,
        env=_sanitized_runtime_env(tmp_path),
    )
    assert result.returncode == 0, f"discovery failed:\n{result.stdout}\n{result.stderr}"
    payload = json.loads(result.stdout)
    resolved = Path(payload["root"]).resolve()
    assert "site-packages" in resolved.parts, f"corpus resolved outside site-packages: {resolved}"
    assert resolved != REPO_CONTRACTS.resolve(), "installed dist fell back to the repo contracts/ tree"
    assert payload["backend_profile"] is True
    assert payload["scientific_completeness"] is True
    assert payload["controlled_vocab"] is True
    assert payload["activitystreams_source"] is True
    assert payload["fipa_source"] is True
    assert payload["fixtures_dir"] is True
    assert payload["schemas_dir"] is True
    assert payload["lineage_file"] == "sdl-lineage-ledger-v2.json"
    assert "sdl-field:semantic_revision" in payload["lineage_subjects"]


@requires_uv
def test_authoring_vectors_execute_from_installed_wheel(installed_python: Path, tmp_path: Path):
    script = (
        "from raes_conformance.authoring_adapters import load_authoring_vectors, reference_authoring_output, compare_authoring_paths\n"
        "vectors = load_authoring_vectors()\n"
        "assert len(vectors) == 7\n"
        "for vector in vectors:\n"
        "    output = reference_authoring_output(vector)\n"
        "    assert compare_authoring_paths(vector, output, output).report.conformant\n"
    )
    result = _run([str(installed_python), "-c", script], cwd=tmp_path, env=_sanitized_runtime_env(tmp_path))
    assert result.returncode == 0, f"installed authoring conformance failed:\n{result.stdout}\n{result.stderr}"


@requires_uv
def test_conformance_backend_passes_from_installed_wheel(installed_python: Path, tmp_path: Path):
    """Acceptance: ``raes conformance backend --profile provisioning-only`` exits
    0 from a fresh wheel install with no source tree present."""

    raes = installed_python.parent / ("raes.exe" if sys.platform == "win32" else "raes")
    result = _run(
        [str(raes), "conformance", "backend", "--profile", "provisioning-only"],
        cwd=tmp_path,
        env=_sanitized_runtime_env(tmp_path),
    )
    assert result.returncode == 0, f"conformance CLI failed:\n{result.stdout}\n{result.stderr}"
    payload = json.loads(result.stdout)
    assert payload["profile"] == "provisioning-only"
    assert payload["passed"] is True, payload
    assert payload["cases"], "conformance ran zero cases — corpus fixtures not bundled"


@requires_uv
def test_sdl_semantic_validation_loads_corpus_from_installed_wheel(installed_python: Path, tmp_path: Path):
    """Acceptance: SDL semantic validation reads the concept-authority corpus
    from the installed wheel with no source checkout."""

    script = (
        "from raes_contracts.controlled_vocabularies import load_controlled_vocabulary_catalog\n"
        "catalog = load_controlled_vocabulary_catalog()\n"
        "assert catalog.vocabularies, 'no controlled vocabularies loaded'\n"
        "print(len(catalog.vocabularies))\n"
    )
    result = _run(
        [str(installed_python), "-c", script],
        cwd=tmp_path,
        env=_sanitized_runtime_env(tmp_path),
    )
    assert result.returncode == 0, f"semantic-validation load failed:\n{result.stdout}\n{result.stderr}"
    assert int(result.stdout.strip()) > 0


@requires_uv
def test_modular_control_contracts_from_independent_install(installed_python: Path, tmp_path: Path):
    script = """
from raes_backend_protocols.protocols import ParticipantControlProvider
from raes_backend_protocols.participant_control_admission import resolve_participant_control_support
from raes_contracts.contracts import parse_participant_control_evaluation, load_teaching_influence_profile
from raes_contracts.corpus import corpus_family_root
from raes_contracts.published_schemas import published_schema
from raes_conformance.conformance.validators import validate_contract_payload
from jsonschema import Draft202012Validator
root = corpus_family_root('fixtures')
assert 'site-packages' in str(root)
source = (root / 'participant-runtime/participant-control-evaluation-v1/valid/teaching-inject.json').read_bytes()
record = parse_participant_control_evaluation(source)
Draft202012Validator(published_schema('participant-control-evaluation-v1')).validate(record.model_dump(mode='json'))
assert validate_contract_payload('participant-control-evaluation-v1', record.model_dump(mode='json'))[0].code == 'conformance.semantic-context-required'
assert load_teaching_influence_profile().release == 'none'
assert not getattr(ParticipantControlProvider, '_is_runtime_protocol', False)
assert callable(resolve_participant_control_support)
"""
    result = _run([str(installed_python), "-c", script], cwd=tmp_path, env=_sanitized_runtime_env(tmp_path))
    assert result.returncode == 0, result.stderr


def test_modular_runtime_runner_from_independent_install(installed_python: Path, tmp_path: Path):
    script = """
import json
from raes_backend_stubs.stubs import create_stub_target
from raes_conformance.conformance import run_modular_control_conformance, modular_control_obligations, backend_conformance_report_payload
from raes_conformance.conformance.modular_control_types import ModularControlCase, ModularControlStep, ModularControlOperation
from raes_contracts.corpus import corpus_family_root
from raes_contracts.contracts.participant_control_applicability import ParticipantControlSelectionV2Model
from raes_contracts.canonical import canonical_json_digest
from raes_contracts.published_schemas import published_schema
from raes_runtime.participant_control_binding import ParticipantControlRuntimeBinding, ParticipantControlStageBinding
from raes_contracts.contracts.participant_control_coordinates import ControlArtifactReferenceModel

root = corpus_family_root('fixtures')
selection = ParticipantControlSelectionV2Model.model_validate_json((root / 'participant-runtime/participant-control-selection-v2/valid/disjoint-sinks.json').read_bytes())
class Provider:
    def resolve_stage(self, invocation):
        return ()
class Resolver:
    def resolve(self, **coordinates):
        return None
    def validation_context(self, evaluation):
        return None
    def effect_operation(self, request, context):
        return None
    def projection(self, request, slot_id, predecessors):
        raise ValueError('no authorized projection')
projection = ControlArtifactReferenceModel(kind='projection', ref='unavailable', revision='1', digest=canonical_json_digest('unavailable'))
installed = ParticipantControlRuntimeBinding(selection=selection, providers={item.instance_id: Provider() for item in selection.bindings}, resolver=Resolver(), stages={item.slot_id: ParticipantControlStageBinding(unavailable_projection=projection) for item in selection.slots}, contract_digests={key: canonical_json_digest(published_schema(key)) for key in ('participant-control-selection-v2', 'participant-control-evaluation-v2')})
assert installed.selection == selection
target = create_stub_target()
report = run_modular_control_conformance(target, obligations=('authored-recovery',))
assert report.passed
assert not backend_conformance_report_payload(report)['native_conformance']
missing = run_modular_control_conformance(target, obligations=('dependency',), effect_kinds=('inject',))
assert not missing.passed
assert {case.modular_control.obligation for case in missing.cases} == {'dependency', 'effect:inject'}
assert len(modular_control_obligations()) > 10
json.dumps(backend_conformance_report_payload(missing))
"""
    result = _run([str(installed_python), "-c", script], cwd=tmp_path, env=_sanitized_runtime_env(tmp_path))
    assert result.returncode == 0, result.stderr


def _project_resources() -> dict[str, str]:
    """Map each served document to its sdist member, from the packaging list."""
    project = tomllib.loads((PROJECT_ROOT / "pyproject.toml").read_text())
    included = project["tool"]["hatch"]["build"]["targets"]["sdist"]["force-include"]
    return {
        source.removeprefix("../../"): member for source, member in included.items() if member.startswith("packages/")
    }


@requires_uv
def test_installed_mcp_tools_serve_the_packaged_documents(installed_python: Path, tmp_path: Path):
    """Discovery and guidance work from an unrelated checkout that has files at the same paths."""
    (tmp_path / ".git").mkdir()
    for path in _project_resources():
        decoy = tmp_path / path
        decoy.parent.mkdir(parents=True, exist_ok=True)
        decoy.write_text("unrelated project", encoding="utf-8")
    calls = [
        ("raes_tool_surface", {}),
        ("raes_agent_guidance", {}),
        ("sdl_section_reference", {"section": "nodes"}),
        ("sdl_parser_reference", {}),
        ("sdl_validation_reference", {}),
        *(("sdl_get_example", {"name": name}) for name in ("hospital", "satcom", "port")),
        *(("experiment_get_example", {"name": name}) for name in ("sweep", "smoke", "variation")),
    ]
    initialize = {"protocolVersion": "2024-11-05", "capabilities": {}, "clientInfo": {"name": "test", "version": "1"}}
    messages = [
        {"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": initialize},
        {"jsonrpc": "2.0", "method": "notifications/initialized"},
        *(
            {"jsonrpc": "2.0", "id": index, "method": "tools/call", "params": {"name": name, "arguments": arguments}}
            for index, (name, arguments) in enumerate(calls, start=1)
        ),
    ]
    server = installed_python.parent / ("raes-mcp.exe" if sys.platform == "win32" else "raes-mcp")
    result = _run(
        [str(server)],
        input="".join(json.dumps(message) + "\n" for message in messages),
        cwd=tmp_path,
        env=_sanitized_runtime_env(tmp_path),
    )
    assert result.returncode == 0, result.stderr
    replies = [json.loads(line)["result"] for line in result.stdout.splitlines()][1:]
    assert len(replies) == len(calls)
    assert not any(reply.get("isError") for reply in replies), replies
    texts = [reply["content"][0]["text"] for reply in replies]
    assert "raes_agent_guidance" in json.loads(texts[0])["recommended_workflow"]
    assert json.loads(texts[1])["profile"] == "raes-agent-guidance"
    assert texts[2].startswith("## Nodes")
    documents = [path for path in _project_resources() if path.endswith(("parser.md", "validation.md"))]
    documents += [path for path in _project_resources() if path.startswith("examples/")]
    assert texts[3:] == [(REPO_ROOT / path).read_text(encoding="utf-8") for path in documents]


# Concrete backends live in their own distributions (issue #967). RAES ships the
# portable run-archive helper but no backend implementation or lifecycle code.
_REMOVED_BACKEND_PACKAGES = ("raes_reference_backend", "raes_backend_libvirt")
_RETAINED_OPERATIONS_MODULES = {"raes_operations/__init__.py", "raes_operations/run_artifacts.py"}


@pytest.fixture(scope="module")
def built_sdist(tmp_path_factory: pytest.TempPathFactory) -> Path:
    out_dir = tmp_path_factory.mktemp("sdist")
    result = _run(
        [
            _UV,
            "build",
            "--sdist",
            "--build-constraints",
            str(REPO_ROOT / "implementations" / "tooling" / "python" / "build-constraints.txt"),
            "--require-hashes",
            "--out-dir",
            str(out_dir),
        ],
        cwd=PROJECT_ROOT,
    )
    assert result.returncode == 0, f"sdist build failed:\n{result.stdout}\n{result.stderr}"
    sdists = list(out_dir.glob("openrae_sdl-*.tar.gz"))
    assert len(sdists) == 1, f"expected exactly one sdist, found {sdists}"
    return sdists[0]


@requires_uv
def test_built_wheel_ships_no_concrete_backend(built_wheel: Path):
    with zipfile.ZipFile(built_wheel) as zf:
        names = zf.namelist()

    shipped = sorted(name for name in names if name.startswith(tuple(f"{p}/" for p in _REMOVED_BACKEND_PACKAGES)))
    operations = {name for name in names if name.startswith("raes_operations/")}
    assert shipped == [], f"wheel ships concrete backend modules: {shipped[:5]}"
    assert operations == _RETAINED_OPERATIONS_MODULES


@requires_uv
def test_built_sdist_ships_no_concrete_backend(built_sdist: Path):
    import tarfile

    with tarfile.open(built_sdist) as archive:
        names = archive.getnames()

    markers = (*(f"/packages/{p}/" for p in _REMOVED_BACKEND_PACKAGES), "/raes_cli/libvirt.py", "/raes_cli/corpus.py")
    shipped = sorted(name for name in names if any(marker in name for marker in markers))
    assert shipped == [], f"sdist ships concrete backend sources: {shipped[:5]}"


@requires_uv
def test_installed_cli_offers_no_backend_lifecycle_commands(installed_python: Path, tmp_path: Path):
    environment = _sanitized_runtime_env(tmp_path)
    raes = installed_python.parent / ("raes.exe" if sys.platform == "win32" else "raes")
    result = _run([str(raes), "--help"], cwd=tmp_path, env=environment)
    assert result.returncode == 0, result.stderr

    for command in ("libvirt", "corpus"):
        removed = _run([str(raes), command, "--help"], cwd=tmp_path, env=environment)
        assert removed.returncode != 0, f"`raes {command}` is still installed:\n{removed.stdout}"
    for command in ("sdl", "processor", "conformance", "runtime"):
        assert _run([str(raes), command, "--help"], cwd=tmp_path, env=environment).returncode == 0

    probe = (
        "import importlib.util\n"
        f"missing = [name for name in {_REMOVED_BACKEND_PACKAGES!r} if importlib.util.find_spec(name) is not None]\n"
        "assert not missing, missing\n"
        "from raes_runtime import ExperimentRunMetadata, RuntimeControlPlane\n"
        "from raes_runtime.runtime_experiment_records import experiment_records\n"
        "assert ExperimentRunMetadata().result_summaries == {}\n"
        "assert callable(experiment_records) and callable(RuntimeControlPlane.experiment_records)\n"
        "from raes_operations.run_artifacts import RunMaterializationArchive\n"
        "assert RunMaterializationArchive\n"
    )
    inspected = _run([str(installed_python), "-c", probe], cwd=tmp_path, env=environment)
    assert inspected.returncode == 0, f"installed import closure check failed:\n{inspected.stdout}\n{inspected.stderr}"


@requires_uv
def test_issue_2180_wheel_license_metadata_and_bytes(built_wheel: Path):
    from email.parser import BytesParser

    with zipfile.ZipFile(built_wheel) as archive:
        metadata_path = next(name for name in archive.namelist() if name.endswith(".dist-info/METADATA"))
        metadata = BytesParser().parsebytes(archive.read(metadata_path))
        assert metadata["License-Expression"] == "MIT"
        assert set(metadata.get_all("License-File", [])) == {"LICENSE", "THIRD_PARTY_NOTICES.md"}
        prefix = metadata_path.removesuffix("METADATA")
        for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
            assert archive.read(prefix + "licenses/" + name) == (REPO_ROOT / name).read_bytes()
        assert archive.read(_NOTICE_PATH) == (REPO_ROOT / "THIRD_PARTY_NOTICES.md").read_bytes()


@requires_uv
def test_issue_2180_sdist_and_derived_wheel_preserve_licenses(tmp_path):
    import tarfile
    from email.parser import BytesParser

    result = _run([_UV, "build", "--out-dir", str(tmp_path)], cwd=PROJECT_ROOT)
    assert result.returncode == 0, result.stderr
    source = next(tmp_path.glob("*.tar.gz"))
    with tarfile.open(source) as archive:
        prefix = archive.getnames()[0].split("/")[0] + "/"
        for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
            assert archive.extractfile(prefix + name).read() == (REPO_ROOT / name).read_bytes()
        for path, member in _project_resources().items():
            assert archive.extractfile(prefix + member).read() == (REPO_ROOT / path).read_bytes()
    wheel = next(tmp_path.glob("*.whl"))
    with zipfile.ZipFile(wheel) as archive:
        metadata_path = next(name for name in archive.namelist() if name.endswith(".dist-info/METADATA"))
        metadata = BytesParser().parsebytes(archive.read(metadata_path))
        assert set(metadata.get_all("License-File", [])) == {"LICENSE", "THIRD_PARTY_NOTICES.md"}
        assert set(metadata.get_all("Provides-Extra", [])) == {"distributed"}
        for path, member in _project_resources().items():
            assert archive.read(member.removeprefix("packages/")) == (REPO_ROOT / path).read_bytes()
        for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
            assert (
                archive.read(metadata_path.removesuffix("METADATA") + "licenses/" + name)
                == (REPO_ROOT / name).read_bytes()
            )
        assert archive.read(_NOTICE_PATH) == (REPO_ROOT / "THIRD_PARTY_NOTICES.md").read_bytes()
