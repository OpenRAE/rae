"""Release licensing and preflight regressions through public boundaries."""

from __future__ import annotations

import re
from pathlib import Path

import pytest
from packaging.metadata import Metadata
from packaging.specifiers import SpecifierSet
from raes_contracts.errors import InvalidInputError
from tools import release_evidence_admission as admission
from tools.release_evidence import release_identity
from tools.release_evidence_sbom import RuntimeClosureError, reconcile_runtime_closure

RELEASE_VERSION = re.search(
    r'^__version__ = "([^"]+)"',
    (Path(__file__).resolve().parents[3] / "implementations/python/packages/raes/_version.py").read_text(),
    re.MULTILINE,
)[1]


def test_resolved_release_sha_overrides_dispatch_revision():
    env = {
        key: "value"
        for key in (
            "GITHUB_REPOSITORY",
            "GITHUB_SHA",
            "GITHUB_WORKFLOW_REF",
            "GITHUB_WORKFLOW_SHA",
            "GITHUB_RUN_ID",
            "GITHUB_RUN_ATTEMPT",
        )
    }
    assert release_identity(env, release_sha="a" * 40)["source_sha"] == "a" * 40


def test_unexpected_installed_distribution_is_refused():
    metadata = Metadata.from_email("Metadata-Version: 2.4\nName: openrae-sdl\nVersion: 1.0\n", validate=False)
    with pytest.raises(RuntimeClosureError, match="unexpected"):
        reconcile_runtime_closure(metadata, lock={"package": []}, installed_versions={"surprise": "1"}, environment={})


@pytest.mark.parametrize(
    "payload", ["{}", '{"subjects":[],"subjects":[]}', "[" * 80 + "0" + "]" * 80, '{"x":' + "9" * 5000 + "}"]
)
def test_bounded_index_refuses_malformed_input(tmp_path: Path, payload: str):
    (tmp_path / admission.INDEX_FILENAME).write_text(payload)
    with pytest.raises(admission.AdmissionError):
        admission.read_evidence_index(tmp_path)


def test_build_inventory_separates_test_subjects():
    from tools.release_evidence_documents import BuildInputs, render_build_inventory

    subjects = [dict(role=role, filename=role, sha256="a" * 64) for role in ("wheel", "sdist", "derived-test-wheel")]
    result = render_build_inventory(
        subjects=subjects,
        inputs=BuildInputs({}, {}, [], [], [], {}),
        lock_hashes={},
        policy_hashes={},
        release={},
        profile_id="test",
    )
    assert [s["role"] for s in result["subjects"]] == ["wheel", "sdist"]
    assert [s["role"] for s in result["test_subjects"]] == ["derived-test-wheel"]


def test_license_report_uses_reviewed_policy_and_records_exception():
    from tools.license_inventory import read_inventory
    from tools.license_runtime import reviewed_legal_evidence, reviewed_runtime_closure
    from tools.release_evidence_documents import render_license_report

    root = Path(__file__).resolve().parents[3]
    inventory = read_inventory(root)
    closure = reviewed_runtime_closure(root, "public-linux-x86_64-cp314-all-extras", "distributed")
    versions = {c.name: c.version for c in closure.components}
    evidence = {c.name: reviewed_legal_evidence(inventory, c) for c in inventory.components if c.name in versions}
    report = render_license_report(
        repo_root=root,
        subject={"role": "wheel", "filename": "sample.whl", "sha256": "a" * 64},
        profile_id="public-linux-x86_64-cp314-all-extras",
        configuration="distributed",
        release={"source_sha": "b" * 40},
        consumer_verification={"installed_versions": versions, "dependency_legal_evidence": evidence},
    )
    assert report["status"] == "pass"
    assert report["authorized_exceptions"][0]["component_id"] == "native:temporalio:option-ext"
    assert report["authorized_exceptions"][0]["unmodified"] is True
    assert report["required_notices"]
    assert report["snapshot_sha256"]


def test_four_installations_are_required(tmp_path):
    from tools.release_evidence import GeneratePaths, ReleaseEvidenceError, generate

    with pytest.raises(ReleaseEvidenceError, match="four clean"):
        generate(
            paths=GeneratePaths(tmp_path, tmp_path, tmp_path, tmp_path, tmp_path),
            profile_id="test",
            release_tag="v1",
            environment={},
        )


def test_verifier_rejects_wrong_resolved_source():
    import json

    from tools.release_evidence_verifier import VerifierError, parse_verifier_output

    payload = json.dumps(
        [
            {
                "verificationResult": {
                    "signature": {
                        "certificate": {
                            "issuer": "issuer",
                            "sourceRepositoryURI": "https://github.com/OpenRAE/sdl",
                            "buildSignerURI": "https://github.com/OpenRAE/sdl/.github/workflows/release-please.yml@refs/heads/main",
                            "sourceRepositoryDigest": "a" * 40,
                        }
                    }
                }
            }
        ]
    )
    with pytest.raises(VerifierError, match="revision"):
        parse_verifier_output(payload, expected_source_sha="b" * 40)


def make_release(tmp_path):
    """Drive actual generation from synthetic archives and four observed installations."""
    import io
    import json
    import tarfile
    import tomllib
    import zipfile
    from dataclasses import asdict

    from tools.generate_python_closures_locks import target_environment
    from tools.release_evidence import GeneratePaths, generate
    from tools.release_evidence_admission import ProducerIdentity, digest_file
    from tools.release_evidence_sbom import _declared_roots, _resolve

    version = RELEASE_VERSION
    root = Path(__file__).resolve().parents[3]
    pyproject = tomllib.loads((root / "implementations/python/pyproject.toml").read_text())
    project = pyproject["project"]
    included = pyproject["tool"]["hatch"]["build"]["targets"]["sdist"]["force-include"]
    resources = {source: member for source, member in included.items() if member.startswith("packages/")}
    metadata_text = f"Metadata-Version: 2.5\nName: openrae-sdl\nVersion: {version}\nLicense-Expression: MIT\nProvides-Extra: distributed\n"
    metadata_text += "".join(f"Requires-Dist: {r}\n" for r in project["dependencies"])
    metadata_text += "".join(
        f'Requires-Dist: {r}; extra == "distributed"\n' for r in project["optional-dependencies"]["distributed"]
    )
    source_files = json.loads((root / "implementations/tooling/license-inventory.json").read_text())["files"]
    metadata_text += f"Summary: {project['description']}\nRequires-Python: {SpecifierSet(project['requires-python'])}\nDescription-Content-Type: text/markdown\n"
    metadata_text += "".join(f"Classifier: {value}\n" for value in project["classifiers"])
    metadata_text += "".join(f"License-File: {value}\n" for value in project["license-files"])
    metadata_text += "\n" + (root / "README.md").read_text()
    metadata = Metadata.from_email(metadata_text, validate=False)
    dist, evidence = tmp_path / "dist", tmp_path / "evidence"
    (dist / "from-sdist").mkdir(parents=True)
    wheel = dist / f"openrae_sdl-{version}-py3-none-any.whl"
    derived = dist / "from-sdist" / wheel.name
    for path in (wheel, derived):
        with zipfile.ZipFile(
            path, "w", compression=zipfile.ZIP_DEFLATED if path == derived else zipfile.ZIP_STORED
        ) as archive:
            archive.writestr(f"openrae_sdl-{version}.dist-info/METADATA", metadata_text)
            for name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
                archive.writestr(f"openrae_sdl-{version}.dist-info/licenses/" + name, (root / name).read_bytes())
            for source in source_files:
                name = source["path"]
                if name.startswith("implementations/python/packages/"):
                    archive.write(root / name, name.removeprefix("implementations/python/packages/"))
                elif name.startswith("contracts/"):
                    archive.write(root / name, "raes_contracts/_corpus/" + name.removeprefix("contracts/"))
            for source, member in resources.items():
                archive.write(root / source.removeprefix("../../"), member.removeprefix("packages/"))
            archive.writestr(
                "raes_contracts/_corpus/provenance/THIRD_PARTY_NOTICES.md",
                (root / "THIRD_PARTY_NOTICES.md").read_bytes(),
            )
            info = f"openrae_sdl-{version}.dist-info/"
            archive.writestr(
                info + "WHEEL",
                "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\nGenerator: hatchling 1.33.0\n",
            )
            archive.writestr(
                info + "entry_points.txt",
                "[console_scripts]\n" + "".join(f"{name} = {value}\n" for name, value in project["scripts"].items()),
            )
            import base64
            import hashlib

            rows = []
            for name in archive.namelist():
                payload = archive.read(name)
                digest = base64.urlsafe_b64encode(hashlib.sha256(payload).digest()).rstrip(b"=").decode()
                rows.append(f"{name},sha256={digest},{len(payload)}")
            rows.append(info + "RECORD,,")
            archive.writestr(info + "RECORD", "\n".join(rows) + "\n")
    sdist = dist / f"openrae_sdl-{version}.tar.gz"
    with tarfile.open(sdist, "w:gz") as archive:
        for name in ("LICENSE", "THIRD_PARTY_NOTICES.md", "README.md"):
            payload = (root / name).read_bytes()
            member = tarfile.TarInfo(f"openrae_sdl-{version}/" + name)
            member.size = len(payload)
            archive.addfile(member, io.BytesIO(payload))
        for source in source_files:
            name = source["path"]
            if name.startswith("implementations/python/packages/"):
                archive.add(
                    root / name,
                    f"openrae_sdl-{version}/packages/" + name.removeprefix("implementations/python/packages/"),
                )
            elif name.startswith("contracts/"):
                archive.add(root / name, f"openrae_sdl-{version}/_corpus/" + name.removeprefix("contracts/"))
        for source, member in resources.items():
            archive.add(root / source.removeprefix("../../"), f"openrae_sdl-{version}/" + member)
        for name in ("pyproject.toml", "hatch_build.py"):
            archive.add(root / "implementations/python" / name, f"openrae_sdl-{version}/" + name)
        payload = metadata_text.encode()
        member = tarfile.TarInfo(f"openrae_sdl-{version}/PKG-INFO")
        member.size = len(payload)
        archive.addfile(member, io.BytesIO(payload))
    markers = target_environment("3.14", "x86_64-unknown-linux-gnu", full_version="3.14.7")
    lock = tomllib.loads((root / "implementations/python/uv.lock").read_text())
    envs = []
    for number, configuration in enumerate(("base", "base", "distributed", "distributed")):
        env = tmp_path / f"env-{number}"
        site = env / "lib/python3.14/site-packages"
        site.mkdir(parents=True)
        roots = _declared_roots(metadata, markers, () if configuration == "base" else ("distributed",))
        packages = _resolve(lock, markers, [r for requirements in roots.values() for r in requirements])
        for package in [*packages.values(), {"name": "openrae-sdl", "version": version}]:
            (site / f"{package['name']}-{package['version']}.dist-info").mkdir()
        envs.append(env)
    from tools.consumer_verification import RESULT_FILENAME, passing_result
    from tools.license_inventory import read_inventory
    from tools.license_runtime import reviewed_legal_evidence

    license_inventory = read_inventory(root)
    from tools.release_evidence_sbom import observed_installation

    for env, subject, installed, configuration in zip(
        envs,
        (wheel, sdist, wheel, sdist),
        (wheel, derived, wheel, derived),
        ("base", "base", "distributed", "distributed"),
        strict=True,
    ):
        (env / RESULT_FILENAME).write_text(
            json.dumps(
                passing_result(
                    subject,
                    installed,
                    "public-linux-x86_64-cp314-all-extras",
                    configuration,
                    observed_installation(env),
                    dependency_legal_evidence={
                        c.name: reviewed_legal_evidence(license_inventory, c)
                        for c in license_inventory.components
                        if c.name in observed_installation(env) and c.name != "openrae-sdl"
                    },
                )
            )
        )
    identity = admission.ReleaseIdentity(
        "OpenRAE/sdl",
        "a" * 40,
        "OpenRAE/sdl/.github/workflows/release-please.yml@refs/heads/main",
        "e" * 40,
        "1234567890",
        "1",
        f"v{version}",
    )
    environment = dict(
        zip(
            (
                "GITHUB_REPOSITORY",
                "GITHUB_SHA",
                "GITHUB_WORKFLOW_REF",
                "GITHUB_WORKFLOW_SHA",
                "GITHUB_RUN_ID",
                "GITHUB_RUN_ATTEMPT",
            ),
            list(asdict(identity).values())[:-1],
            strict=True,
        )
    )
    environment["GITHUB_SHA"] = "f" * 40
    index = generate(
        paths=GeneratePaths(root, dist, evidence, *envs),
        profile_id="public-linux-x86_64-cp314-all-extras",
        release_tag=f"v{version}",
        environment=environment,
        release_sha=identity.source_sha,
    )
    test_dir = tmp_path / "test-subjects"
    test_dir.mkdir()
    derived_digest = digest_file(derived)[1]
    derived.rename(test_dir / derived.name)
    (dist / "from-sdist").rmdir()
    approved = ProducerIdentity(
        "https://token.actions.githubusercontent.com", identity.repository, identity.workflow_ref
    )
    attestations = {digest_file(p)[1]: approved for p in (wheel, sdist, *evidence.iterdir())}
    return dict(
        dist=dist,
        evidence=evidence,
        index=index,
        attestations=attestations,
        wheel=wheel,
        sdist=sdist,
        derived_digest=derived_digest,
        test_subject_dir=test_dir,
        identity=identity,
        approved=approved,
        root=root,
    )


@pytest.fixture(scope="module")
def release_template(tmp_path_factory):
    return make_release(tmp_path_factory.mktemp("license-release-template"))


@pytest.fixture
def generated_release(tmp_path, release_template):
    import copy
    import shutil

    release = copy.deepcopy(release_template)
    for key in ("dist", "evidence", "test_subject_dir"):
        source = release_template[key]
        destination = tmp_path / source.name
        shutil.copytree(source, destination)
        release[key] = destination
    release["wheel"] = release["dist"] / release_template["wheel"].name
    release["sdist"] = release["dist"] / release_template["sdist"].name
    return release


def admit_release(release):
    admission.verify_admission(
        paths=admission.AdmissionPaths(release["dist"], test_subject_dir=release["test_subject_dir"]),
        evidence_dir=release["evidence"],
        index=release["index"],
        attestations=release["attestations"],
        approved_producers=(release["approved"],),
        expected=release["identity"],
        policy_hashes=release["index"]["policy"],
    )


def test_actual_generate_to_admit(tmp_path):
    release = make_release(tmp_path)
    admit_release(release)
    assert len(release["index"]["subjects"]) == 2
    assert release["index"]["release"]["source_sha"] == "a" * 40
    assert len([r for r in release["index"]["evidence"] if r["filename"].endswith(".licenses.json")]) == 4
    assert admission.read_evidence_index(release["evidence"]) == release["index"]


@pytest.mark.parametrize(
    "mutation", ["forged-verdict", "parent", "missing-report", "native", "policy-replay", "test-bytes"]
)
def test_license_admission_rejects_self_consistent_forgery(generated_release, monkeypatch, mutation):
    import json
    from dataclasses import replace

    from tools import license_policy
    from tools.release_evidence_admission import digest_file

    release = generated_release
    if mutation == "parent":
        release["index"]["test_subjects"][0]["parent_sha256"] = "0" * 64
    elif mutation == "missing-report":
        release["index"]["evidence"] = [
            r for r in release["index"]["evidence"] if r["filename"] != "wheel.base.licenses.json"
        ]
    elif mutation == "test-bytes":
        next(release["test_subject_dir"].iterdir()).write_bytes(b"swapped")
    elif mutation == "policy-replay":
        original = license_policy.read_policy
        monkeypatch.setattr(license_policy, "read_policy", lambda root: replace(original(root), allowed=frozenset()))
    else:
        name = "wheel.distributed.licenses.json" if mutation == "forged-verdict" else "build-inventory.json"
        path = release["evidence"] / name
        document = json.loads(path.read_text())
        if mutation == "native":
            document["native_inputs"] = []
        else:
            document["decisions"] = []
            document["status"] = "pass"
        path.write_text(json.dumps(document))
        for record in release["index"]["evidence"]:
            if record["filename"] == name:
                record["size"], record["sha256"] = digest_file(path)
                release["attestations"][record["sha256"]] = release["approved"]
    with pytest.raises((admission.AdmissionError, InvalidInputError)):
        admit_release(release)


def test_owned_source_substitution_is_rejected(generated_release):
    import zipfile

    release = generated_release
    from tools.release_evidence_documents import verify_consumer_archive

    with zipfile.ZipFile(release["wheel"], "a") as archive:
        archive.writestr("raes_mcp/unreviewed.py", 'print("candidate")')
    with pytest.raises(InvalidInputError):
        verify_consumer_archive(release["root"], release["wheel"], "wheel")


def test_verifier_binds_resolved_source_in_authenticated_predicate():
    import json

    from tools.release_evidence_verifier import parse_verifier_output

    payload = json.dumps(
        [
            {
                "verificationResult": {
                    "signature": {
                        "certificate": {
                            "issuer": "issuer",
                            "sourceRepositoryURI": "https://github.com/OpenRAE/sdl",
                            "buildSignerURI": "https://github.com/OpenRAE/sdl/.github/workflows/release-please.yml@refs/heads/main",
                            "sourceRepositoryDigest": "f" * 40,
                        }
                    },
                    "statement": {
                        "predicateType": "https://github.com/OpenRAE/sdl/attestations/release/v1",
                        "predicate": {"source_sha": "a" * 40},
                    },
                }
            }
        ]
    )
    assert parse_verifier_output(payload, expected_source_sha="a" * 40).repository == "OpenRAE/sdl"


def test_forged_runtime_components_are_rejected(generated_release):
    import json

    release = generated_release
    path = release["evidence"] / "wheel.distributed.cdx.json"
    document = json.loads(path.read_text())
    document["components"] = []
    path.write_text(json.dumps(document))
    for record in release["index"]["evidence"]:
        if record["filename"] == path.name:
            record["size"], record["sha256"] = admission.digest_file(path)
            release["attestations"][record["sha256"]] = release["approved"]
    with pytest.raises(admission.AdmissionError):
        admit_release(release)


@pytest.mark.parametrize(
    "payload", [b"[" + b"0," * 50001 + b"0]", b'{"number":1e999}', b'{"x":' + b"[" * 40 + b"0" + b"]" * 40 + b"}"]
)
def test_index_structural_limits(tmp_path, payload):
    (tmp_path / admission.INDEX_FILENAME).write_bytes(payload)
    with pytest.raises(admission.AdmissionError):
        admission.read_evidence_index(tmp_path)


def test_index_size_limit_precedes_decode(tmp_path, monkeypatch):
    monkeypatch.setattr(admission, "MAX_EVIDENCE_BYTES", 32)
    (tmp_path / admission.INDEX_FILENAME).write_bytes(b" " * 33)
    with pytest.raises(admission.AdmissionError, match="size bound"):
        admission.read_evidence_index(tmp_path)


@pytest.mark.parametrize("unsafe", ["../escape", "/absolute", "folder/../escape", "back\\slash"])
def test_index_paths_are_validated_before_consumption(generated_release, unsafe):
    import json

    release = generated_release
    release["index"]["evidence"][0]["filename"] = unsafe
    (release["evidence"] / admission.INDEX_FILENAME).write_text(json.dumps(release["index"]))
    with pytest.raises(admission.AdmissionError):
        admission.read_evidence_index(release["evidence"])


def test_retained_license_content(generated_release):
    import json

    from tools.license_policy import SNAPSHOT_PATH

    release = generated_release
    report = json.loads((release["evidence"] / "wheel.distributed.licenses.json").read_text())
    retained = report["retained_license_bundle"]
    for path in (
        "implementations/tooling/license-inventory.json",
        SNAPSHOT_PATH,
        "LICENSE",
        "THIRD_PARTY_NOTICES.md",
        "implementations/tooling/licenses/notices/option-ext/NOTICE",
    ):
        assert retained[path]["text"] == (release["root"] / path).read_text()
    assert "https://github.com/soc/option-ext" in retained["THIRD_PARTY_NOTICES.md"]["text"]
    assert all(p.stat().st_size < admission.MAX_EVIDENCE_BYTES for p in release["evidence"].glob("*.json"))
    admit_release(release)


@pytest.mark.parametrize(
    "mutation",
    [
        "inventory",
        "notice",
        "missing-content",
        "missing-result",
        "failed",
        "digest",
        "configuration",
        "offline",
        "installation",
    ],
)
def test_retained_evidence_fails_closed(generated_release, mutation):
    import json

    release = generated_release
    path = release["evidence"] / "wheel.distributed.licenses.json"
    report = json.loads(path.read_text())
    if mutation == "inventory":
        report["retained_license_bundle"]["implementations/tooling/license-inventory.json"]["text"] = "{}"
    elif mutation == "notice":
        report["retained_license_bundle"]["LICENSE"]["text"] = "tampered"
    elif mutation == "missing-content":
        del report["retained_license_bundle"]
    elif mutation == "missing-result":
        del report["consumer_verification"]
    elif mutation == "failed":
        report["consumer_verification"]["probes"]["mcp"] = False
    elif mutation == "digest":
        report["consumer_verification"]["subject"]["sha256"] = "0" * 64
    elif mutation == "configuration":
        report["consumer_verification"]["configuration"] = "base"
    elif mutation == "installation":
        report["consumer_verification"]["installed_versions"]["typer"] = "999"
    else:
        report["consumer_verification"]["offline"] = False
    path.write_text(json.dumps(report))
    for record in release["index"]["evidence"]:
        if record["filename"] == path.name:
            record["size"], record["sha256"] = admission.digest_file(path)
            release["attestations"][record["sha256"]] = release["approved"]
    with pytest.raises((admission.AdmissionError, InvalidInputError, RuntimeClosureError)):
        admit_release(release)


@pytest.mark.parametrize("mutation", ["version", "edge"])
def test_admission_reconciles_runtime_against_inventory(generated_release, monkeypatch, mutation):
    from dataclasses import replace

    from tools import license_inventory

    original = license_inventory.read_inventory

    def changed(root):
        inventory = original(root)
        if mutation == "version":
            return replace(
                inventory,
                components=tuple(replace(c, version="999") if c.name == "typer" else c for c in inventory.components),
            )
        return replace(
            inventory, edges=tuple(e for e in inventory.edges if not (e.parent == "typer" and e.child == "click"))
        )

    monkeypatch.setattr(license_inventory, "read_inventory", changed)
    with pytest.raises(InvalidInputError, match="license-(component|edge)-reconciliation"):
        admit_release(generated_release)


def test_generation_requires_consumer_verification_record(tmp_path, monkeypatch):
    original = Path.is_file

    def missing(path):
        if path.name == "consumer-verification.json":
            return False
        return original(path)

    monkeypatch.setattr(Path, "is_file", missing)
    with pytest.raises(InvalidInputError, match="consumer verification record is required"):
        make_release(tmp_path)


@pytest.mark.parametrize("probe_passes", [True, False])
def test_smoke_retains_results_only_after_passing_probes(tmp_path, monkeypatch, probe_passes):
    import json
    import zipfile

    from tools import consumer_verification, python_closure
    from tools.python_closure_profiles import load_python_closure_profile

    root = Path(__file__).resolve().parents[3]
    profile = load_python_closure_profile(root, "public-linux-x86_64-cp314-all-extras")
    candidate = tmp_path / "consumer.whl"
    with zipfile.ZipFile(candidate, "w") as archive:
        archive.writestr("openrae_sdl-1.dist-info/METADATA", "Metadata-Version: 2.4\nName: openrae-sdl\nVersion: 1\n")
    environment = tmp_path / "installed"
    wheelhouse = tmp_path / "wheelhouse"
    wheelhouse.mkdir()

    def fake_run(command, **kwargs):
        if "venv" in command:
            (environment / "lib/python3.14/site-packages/openrae_sdl-1.dist-info").mkdir(parents=True)

    def probes(*args, **kwargs):
        if not probe_passes:
            raise InvalidInputError("offline consumer probe failed")

    monkeypatch.setattr(python_closure, "assert_runtime_matches_profile", lambda *_args: None)
    monkeypatch.setattr(python_closure, "verify_wheelhouse", lambda *_args: None)
    monkeypatch.setattr(python_closure, "_run", fake_run)
    monkeypatch.setattr(consumer_verification, "run_consumer_probes", probes)
    result_path = environment / consumer_verification.RESULT_FILENAME
    if probe_passes:
        python_closure._smoke(
            profile, candidate, environment, wheelhouse=wheelhouse, offline=True, configuration="base"
        )
        result = json.loads(result_path.read_text())
        assert result["subject"] == consumer_verification.artifact_identity(candidate)
        assert result["configuration"] == "base"
        assert result["offline"] is result["isolated"] is True
        assert all(result["probes"][name] is True for name in consumer_verification.PROBES)
        assert result["installed_versions"] == {"openrae-sdl": "1"}
    else:
        with pytest.raises(InvalidInputError, match="probe failed"):
            python_closure._smoke(
                profile, candidate, environment, wheelhouse=wheelhouse, offline=True, configuration="base"
            )
        assert not result_path.exists()


def test_added_artifact_dependency_requires_inventory_update(tmp_path, monkeypatch):
    from tools import license_policy, license_runtime

    project_path = Path(__file__).resolve().parents[3] / "implementations/python/pyproject.toml"
    original_read = Path.read_text
    project_text = original_read(project_path).replace("dependencies = [", 'dependencies = [\n    "iniconfig",', 1)

    def read(path, *args, **kwargs):
        return project_text if path == project_path else original_read(path, *args, **kwargs)

    monkeypatch.setattr(Path, "read_text", read)
    with pytest.raises(InvalidInputError, match="license-component-reconciliation"):
        make_release(tmp_path / "generation")

    # Construct a hostile bundle whose producer skipped graph and wheel-legal
    # checks. Admission must enforce the graph check independently.
    original_evaluate = license_policy.evaluate_licenses

    def skip_producer_graph(policy, inventory, observed=None, **kwargs):
        return original_evaluate(policy, inventory, **kwargs)

    with monkeypatch.context() as producer:
        producer.setattr(license_policy, "evaluate_licenses", skip_producer_graph)
        producer.setattr(license_runtime, "validate_dependency_legal_evidence", lambda *_, profile=None: None)
        release = make_release(tmp_path / "admission")
    with pytest.raises(InvalidInputError, match="license-component-reconciliation"):
        admit_release(release)


@pytest.mark.parametrize(
    "role,member",
    [
        ("wheel", "startup.pth"),
        ("wheel", "extra.pdf"),
        ("wheel", "extra.bin"),
        ("sdist", "extra.pdf"),
        ("sdist", "extra.bin"),
        ("sdist", "pyproject.toml"),
        ("wheel", "nested-contract"),
        ("sdist", "nested-contract"),
    ],
)
def test_admission_rejects_unreviewed_members_after_digest_rebinding(generated_release, role, member):
    import io
    import json
    import tarfile
    import zipfile

    from tools.release_evidence_documents import EvidenceDocumentError

    release = generated_release
    path = release[role]
    old_digest = admission.digest_file(path)[1]
    if member == "nested-contract":
        contract = next(p for p in (release["root"] / "contracts/schemas").rglob("*.json"))
        member = ("raes_contracts/_corpus/" if role == "wheel" else "_corpus/") + contract.relative_to(
            release["root"] / "contracts"
        ).as_posix()
    if role == "wheel":
        with zipfile.ZipFile(path) as archive:
            files = {name: archive.read(name) for name in archive.namelist()}
        files[member] = b"unreviewed bytes"
        with zipfile.ZipFile(path, "w") as archive:
            for name, payload in files.items():
                archive.writestr(name, payload)
    else:
        with tarfile.open(path) as archive:
            files = {m.name: archive.extractfile(m).read() for m in archive if m.isfile()}
        files[f"openrae_sdl-{RELEASE_VERSION}/" + member] = b"unreviewed bytes"
        with tarfile.open(path, "w:gz") as archive:
            for name, payload in files.items():
                entry = tarfile.TarInfo(name)
                entry.size = len(payload)
                archive.addfile(entry, io.BytesIO(payload))
    size, digest = admission.digest_file(path)
    # Rebind sidecars and index so only semantic admission can reject these bytes.
    release["index"] = json.loads(json.dumps(release["index"]).replace(old_digest, digest))
    for subject in release["index"]["subjects"]:
        if subject["role"] == role:
            subject["size"] = size
    for record in release["index"]["evidence"]:
        document = release["evidence"] / record["filename"]
        document.write_text(document.read_text().replace(old_digest, digest))
        record["size"], record["sha256"] = admission.digest_file(document)
        release["attestations"][record["sha256"]] = release["approved"]
    release["attestations"][digest] = release["approved"]
    with pytest.raises(EvidenceDocumentError) as raised:
        admit_release(release)
    assert raised.value.code in {"license-artifact-source", "license-artifact-unreviewed"}


def test_retained_license_report_stays_below_json_limit(generated_release):
    from tools.release_evidence_admission import MAX_EVIDENCE_BYTES
    from tools.tooling_artifact_policy_common import MAX_JSON_BYTES

    inventory = generated_release["root"] / "implementations/tooling/license-inventory.json"
    reports = list(generated_release["evidence"].glob("*.licenses.json"))
    assert len(reports) == 4
    assert inventory.stat().st_size < MAX_JSON_BYTES
    assert all(path.stat().st_size < MAX_EVIDENCE_BYTES for path in reports)


def test_release_archive_allows_managed_bump_but_requires_exact_tagged_source(generated_release, tmp_path, monkeypatch):
    import io
    import tarfile
    from dataclasses import replace

    from tools import license_inventory
    from tools.release_evidence_documents import EvidenceDocumentError, verify_consumer_archive

    release = generated_release
    inventory = license_inventory.read_inventory(release["root"])
    checkout = tmp_path / "checkout"
    for relative, _, _ in inventory.files:
        destination = checkout / relative
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_bytes((release["root"] / relative).read_bytes())
    relative = "implementations/python/packages/raes/_version.py"
    version_file = checkout / relative
    version_file.write_bytes(version_file.read_bytes().replace(f'"{RELEASE_VERSION}"'.encode(), b'"0.15.1"'))
    monkeypatch.setattr(license_inventory, "read_inventory", lambda root: replace(inventory, repo_root=root))
    with tarfile.open(release["sdist"]) as archive:
        files = {
            m.name.replace(RELEASE_VERSION + "/", "0.15.1/"): archive.extractfile(m).read()
            for m in archive
            if m.isfile()
        }
    version_member = "openrae_sdl-0.15.1/packages/raes/_version.py"
    files[version_member] = version_file.read_bytes()
    metadata_member = "openrae_sdl-0.15.1/PKG-INFO"
    files[metadata_member] = files[metadata_member].replace(
        f"Version: {RELEASE_VERSION}\n".encode(), b"Version: 0.15.1\n"
    )
    artifact = tmp_path / "openrae_sdl-0.15.1.tar.gz"

    def write_archive():
        with tarfile.open(artifact, "w:gz") as archive:
            for name, payload in files.items():
                member = tarfile.TarInfo(name)
                member.size = len(payload)
                archive.addfile(member, io.BytesIO(payload))

    write_archive()
    verify_consumer_archive(checkout, artifact, "sdist", release_version="v0.15.1")
    with pytest.raises(EvidenceDocumentError, match="release"):
        verify_consumer_archive(checkout, artifact, "sdist", release_version="v0.15.0")
    files[version_member] = version_file.read_bytes().replace(b'"0.15.1"', b'"0.15.0"')
    write_archive()
    with pytest.raises(EvidenceDocumentError, match="checkout"):
        verify_consumer_archive(checkout, artifact, "sdist", release_version="v0.15.1")
    files[version_member] = version_file.read_bytes() + b"\n# unreviewed edit\n"
    version_file.write_bytes(files[version_member])
    write_archive()
    with pytest.raises(EvidenceDocumentError, match="digest"):
        verify_consumer_archive(checkout, artifact, "sdist", release_version="v0.15.1")


@pytest.mark.parametrize("mutation", ["license", "missing-file", "altered-file", "missing-evidence"])
def test_admission_replays_dependency_wheel_legal_evidence(generated_release, mutation):
    import json

    release = generated_release
    path = release["evidence"] / "wheel.distributed.licenses.json"
    report = json.loads(path.read_text())
    evidence = report["consumer_verification"]["dependency_legal_evidence"]
    if mutation == "missing-evidence":
        evidence.pop("cffi")
    elif mutation == "license":
        evidence["cffi"]["metadata"]["License-Expression"] = ["LGPL-3.0-only"]
    elif mutation == "missing-file":
        del evidence["cffi"]["files"]["licenses/AUTHORS"]
    else:
        evidence["cffi"]["files"]["licenses/AUTHORS"] = "0" * 64
    path.write_text(json.dumps(report))
    for record in release["index"]["evidence"]:
        if record["filename"] == path.name:
            record["size"], record["sha256"] = admission.digest_file(path)
            release["attestations"][record["sha256"]] = release["approved"]
    with pytest.raises(InvalidInputError, match="dependency wheel legal evidence"):
        admit_release(release)


@pytest.mark.parametrize("name", ["cffi", "websockets"])
def test_admission_rejects_removed_native_classification(generated_release, monkeypatch, name):
    from dataclasses import replace

    from tools import license_inventory

    original = license_inventory.read_inventory

    def stripped(root):
        graph = original(root)
        return replace(
            graph,
            components=tuple(
                replace(
                    c,
                    native=False,
                    native_inputs=(),
                    provenance=tuple(e for e in c.provenance if e.kind != "native-build-manifest"),
                )
                if c.component_id == name
                else c
                for c in graph.components
            ),
        )

    monkeypatch.setattr(license_inventory, "read_inventory", stripped)
    with pytest.raises(InvalidInputError, match="license-native-provenance"):
        admit_release(generated_release)
