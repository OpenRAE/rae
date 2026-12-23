"""Wiring tests for the #935 shard/reduce/fast-feedback nox sessions.

These import the lane graph and the noxfile session registry against a stand-in
``nox`` (the project env has no nox) and assert each session delegates to the
right lane helper with the right arguments, so the CI-only session wrappers are
covered without a real nox run.
"""

from __future__ import annotations

import importlib
import subprocess
import sys
from collections.abc import Callable
from pathlib import Path
from types import ModuleType, SimpleNamespace

import pytest
import yaml
from paths import REPO_ROOT
from raes_contracts.errors import InvalidInputError, OperationalError
from tools.verification_plan import ChangeRecord


class _Reporter:
    def __init__(self) -> None:
        self.ran: list[str] = []
        self.skipped: list[tuple[str, str]] = []

    def run(self, name: str, func: Callable[[], None], *, detail: str = "") -> None:
        self.ran.append(name)
        func()

    def skip(self, name: str, reason: str) -> None:
        self.skipped.append((name, reason))

    def summary(self) -> None:  # noqa: D401 - stand-in
        pass


class _Session:
    def __init__(self) -> None:
        self.posargs: list[str] = []
        self.logs: list[str] = []

    def log(self, message: str) -> None:
        self.logs.append(message)


def _stub_nox(monkeypatch: pytest.MonkeyPatch) -> None:
    def _session(*d_args: object, **_d_kwargs: object) -> object:
        if len(d_args) == 1 and callable(d_args[0]):
            return d_args[0]
        return lambda func: func

    nox_stub = SimpleNamespace(session=_session, options=SimpleNamespace(), Session=object)
    monkeypatch.setitem(sys.modules, "nox", nox_stub)
    for name in [n for n in sys.modules if n == "noxfile" or n.startswith("tools.nox_support")]:
        monkeypatch.delitem(sys.modules, name, raising=False)


@pytest.fixture
def graph(monkeypatch: pytest.MonkeyPatch) -> ModuleType:
    _stub_nox(monkeypatch)
    return importlib.import_module("tools.nox_support.graph")


@pytest.fixture
def noxfile_module(monkeypatch: pytest.MonkeyPatch) -> ModuleType:
    _stub_nox(monkeypatch)
    return importlib.import_module("noxfile")


def test_installed_hooks_only_run_file_scoped_hygiene():
    config = yaml.safe_load((REPO_ROOT / ".pre-commit-config.yaml").read_text(encoding="utf-8"))
    assert config["default_install_hook_types"] == ["pre-commit"]
    hooks = [hook for repo in config["repos"] for hook in repo["hooks"]]
    assert len(hooks) == 1
    hook = hooks[0]
    assert hook["stages"] == ["pre-commit"]
    assert hook["pass_filenames"] is True
    assert '-s hygiene -- "$@"' in hook["entry"]
    assert "RAES_COMMIT_HOOK" not in hook["entry"]


def test_container_smoke_accepts_only_the_configured_hook(tmp_path):
    workflow = yaml.safe_load((REPO_ROOT / ".github/workflows/bootstrap-qualification.yml").read_text(encoding="utf-8"))
    script = "\n".join(
        line.strip()
        for step in workflow["jobs"]["development-image"]["steps"]
        for line in step.get("run", "").splitlines()
        if line.strip().startswith("test ") and ".git/hooks/" in line
    )
    assert script
    hooks = tmp_path / ".git" / "hooks"
    hooks.mkdir(parents=True)
    commit_hook = hooks / "pre-commit"
    commit_hook.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
    commit_hook.chmod(0o755)
    assert subprocess.run(["bash", "-e", "-c", script], cwd=tmp_path, check=False).returncode == 0
    stale_push_hook = hooks / "pre-push"
    stale_push_hook.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
    stale_push_hook.chmod(0o755)
    assert subprocess.run(["bash", "-e", "-c", script], cwd=tmp_path, check=False).returncode != 0


def test_hygiene_session_only_delegates_selected_files(monkeypatch, noxfile_module):
    calls = []
    monkeypatch.setattr(noxfile_module, "SessionReporter", lambda *args: _Reporter())
    monkeypatch.setattr(noxfile_module, "run_hygiene", lambda *args, **kwargs: calls.append(kwargs))

    def unexpected(*args, **kwargs):
        pytest.fail("commit hygiene must not invoke expensive verification")

    for name in (
        "run_policy",
        "run_contracts",
        "run_tests",
        "run_pytest",
        "run_changed_test_modules",
        "run_parallel_verification",
    ):
        monkeypatch.setattr(noxfile_module, name, unexpected)
    session = _Session()
    session.posargs = [".pre-commit-config.yaml", "sample.py"]
    noxfile_module.hygiene(session)
    assert calls == [{"posargs": session.posargs, "default_all_files": True}]


def test_hygiene_retains_fast_checks_and_both_secret_scanners(monkeypatch, graph):
    lanes = importlib.import_module("tools.nox_support.policy_lanes")
    paths = ["sample.py", "sample.yaml", "sample.json"]
    calls = []
    monkeypatch.setattr(lanes, "parse_hygiene_posargs", lambda *a, **k: SimpleNamespace(paths=paths, source="test"))
    monkeypatch.setattr(lanes, "select_text_paths", lambda paths: paths)
    monkeypatch.setattr(lanes, "run_pre_commit_hook", lambda session, name, *a, **k: calls.append(name))
    monkeypatch.setattr(lanes, "run_gitleaks_dir_scan", lambda session, paths: calls.append("gitleaks"))
    graph.run_hygiene(_Session(), _Reporter(), posargs=paths, default_all_files=False)
    assert calls == [
        "trailing-whitespace-fixer",
        "end-of-file-fixer",
        "check-yaml",
        "check-json",
        "check-added-large-files",
        "check-merge-conflict",
        "detect-private-key",
        "gitleaks",
    ]


def test_hygiene_limits_schema_size_exception_to_two_exact_paths(monkeypatch, graph):
    lanes = importlib.import_module("tools.nox_support.policy_lanes")
    allowed = [
        "contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json",
        "contracts/schemas/sdl/instantiated-scenario-snapshot-v2.json",
    ]
    ordinary = ["sample.json", allowed[0] + ".copy", allowed[1].replace("v2", "v3")]
    paths = ordinary + allowed
    calls = []
    scanned = []
    monkeypatch.setattr(lanes, "parse_hygiene_posargs", lambda *a, **k: SimpleNamespace(paths=paths, source="test"))
    monkeypatch.setattr(lanes, "select_text_paths", lambda paths: paths)

    def hook(_session, name, *args, **kwargs):
        if name == "check-added-large-files":
            calls.append((args, kwargs["paths"]))

    monkeypatch.setattr(lanes, "run_pre_commit_hook", hook)
    monkeypatch.setattr(lanes, "run_gitleaks_dir_scan", lambda _session, paths: scanned.append(paths))
    graph.run_hygiene(_Session(), _Reporter(), posargs=paths, default_all_files=False)
    assert calls == [(("--maxkb", "500"), ordinary), (("--maxkb", "750"), allowed)]
    assert scanned == [paths]


@pytest.mark.parametrize(
    "supplier", ["cffi/licenses/LICENSE", "pg8000/METADATA", "pygments/licenses/AUTHORS", "univers/licenses/NOTICE"]
)
def test_supplier_evidence_skips_only_mutating_hygiene(monkeypatch, graph, supplier):
    lanes = importlib.import_module("tools.nox_support.policy_lanes")
    prefix = "implementations/tooling/licenses/notices/"
    authored = ["THIRD_PARTY_NOTICES.md", prefix + "option-ext/NOTICE", prefix + "webpki-root-certs/NOTICE"]
    paths = [*authored, prefix + supplier]
    calls = {}
    monkeypatch.setattr(lanes, "parse_hygiene_posargs", lambda *a, **k: SimpleNamespace(paths=paths, source="test"))
    monkeypatch.setattr(lanes, "select_text_paths", lambda paths: paths)
    monkeypatch.setattr(lanes, "run_pre_commit_hook", lambda session, name, *a, **k: calls.update({name: k["paths"]}))
    monkeypatch.setattr(lanes, "run_gitleaks_dir_scan", lambda session, paths: calls.update(gitleaks=paths))
    graph.run_hygiene(_Session(), _Reporter(), posargs=paths, default_all_files=False)
    for hook in ("trailing-whitespace-fixer", "end-of-file-fixer"):
        assert calls[hook] == authored
    for hook in ("detect-private-key", "gitleaks", "check-merge-conflict", "check-added-large-files"):
        assert calls[hook] == paths


def test_license_evidence_size_limit_is_scoped(monkeypatch, graph):
    lanes = importlib.import_module("tools.nox_support.policy_lanes")
    evidence = [
        "implementations/tooling/license-inventory.json",
        "implementations/tooling/licenses/tooling-python-supplier-evidence.json",
        "implementations/tooling/licenses/native-builds/temporalio-1.38.0.json",
    ]
    ordinary = ["other.json", "implementations/tooling/licenses/notices/sample/METADATA"]
    paths = [*ordinary, *evidence]
    calls = []
    monkeypatch.setattr(lanes, "parse_hygiene_posargs", lambda *a, **k: SimpleNamespace(paths=paths, source="test"))
    monkeypatch.setattr(lanes, "select_text_paths", lambda paths: paths)

    def hook(session, name, *args, **kwargs):
        if name == "check-added-large-files":
            calls.append((args, kwargs["paths"]))

    monkeypatch.setattr(lanes, "run_pre_commit_hook", hook)
    monkeypatch.setattr(lanes, "run_gitleaks_dir_scan", lambda *a: None)
    graph.run_hygiene(_Session(), _Reporter(), posargs=paths, default_all_files=False)
    assert calls == [(("--maxkb", "500"), ordinary), (("--maxkb", "2048"), evidence)]


def test_fast_feedback_runs_changed_test_modules(monkeypatch: pytest.MonkeyPatch, graph: ModuleType) -> None:
    changed = [ChangeRecord(status="A", path="implementations/python/tests/test_x.py")]
    monkeypatch.setattr(graph, "collect_git_changes", lambda _root, _base: changed)
    monkeypatch.setattr(graph, "requirement_aware_policy_args", lambda *args: list(args))
    calls: list[str] = []
    monkeypatch.setattr(graph, "run_hygiene", lambda *a, **k: calls.append("hygiene"))
    monkeypatch.setattr(graph, "run_policy", lambda *a, **k: calls.append("policy"))
    monkeypatch.setattr(graph, "run_changed_lint", lambda *a, **k: calls.append("lint"))
    modules: list[list[str]] = []
    monkeypatch.setattr(graph, "run_changed_test_modules", lambda _session, changed: modules.append(list(changed)))

    reporter = _Reporter()
    graph.run_fast_feedback(_Session(), reporter, ["--base-rev", "BASE"])

    assert calls == ["hygiene", "policy", "lint"]
    assert modules == [["implementations/python/tests/test_x.py"]]


def test_fast_feedback_uses_current_paths_for_lint_and_tests(
    monkeypatch: pytest.MonkeyPatch, graph: ModuleType
) -> None:
    prefix = "implementations/python/tests/"
    changed = [
        ChangeRecord(status="D", path=f"{prefix}test_deleted.py"),
        ChangeRecord(status="D", path="tools/deleted.py"),
        ChangeRecord(status="R", old_path=f"{prefix}test_old.py", path=f"{prefix}test_renamed.py"),
        ChangeRecord(status="C", old_path=f"{prefix}test_source.py", path=f"{prefix}test_copied.py"),
        ChangeRecord(status="M", path=f"{prefix}test_modified.py"),
        ChangeRecord(status="A", path=f"{prefix}test_added.py"),
    ]
    monkeypatch.setattr(graph, "collect_git_changes", lambda _root, _base: changed)
    monkeypatch.setattr(graph, "requirement_aware_policy_args", lambda *args: list(args))
    monkeypatch.setattr(graph, "run_hygiene", lambda *a, **k: None)
    monkeypatch.setattr(graph, "run_policy", lambda *a, **k: None)
    lint_paths: list[str] = []
    monkeypatch.setattr(graph, "run_changed_lint", lambda _session, _reporter, paths: lint_paths.extend(paths))
    modules: list[list[str]] = []
    monkeypatch.setattr(graph, "run_changed_test_modules", lambda _session, changed: modules.append(list(changed)))

    graph.run_fast_feedback(_Session(), _Reporter(), ["--base-rev", "BASE"])

    expected = [f"{prefix}test_{name}.py" for name in ("renamed", "copied", "modified", "added")]
    assert lint_paths == expected
    assert modules == [expected]


def test_fast_feedback_defers_when_no_test_module_changed(monkeypatch: pytest.MonkeyPatch, graph: ModuleType) -> None:
    changed = [ChangeRecord(status="M", path="implementations/python/packages/raes/x.py")]
    monkeypatch.setattr(graph, "collect_git_changes", lambda _root, _base: changed)
    monkeypatch.setattr(graph, "requirement_aware_policy_args", lambda *args: list(args))
    monkeypatch.setattr(graph, "run_hygiene", lambda *a, **k: None)
    monkeypatch.setattr(graph, "run_policy", lambda *a, **k: None)
    monkeypatch.setattr(graph, "run_changed_lint", lambda *a, **k: None)
    monkeypatch.setattr(
        graph, "run_changed_test_modules", lambda *a, **k: pytest.fail("must not run tests when none changed")
    )

    reporter = _Reporter()
    graph.run_fast_feedback(_Session(), reporter, ["--base-rev", "BASE"])

    assert any("no authoritative targeted selection" in reason for _name, reason in reporter.skipped)


def _stub_fast_feedback_lanes(monkeypatch: pytest.MonkeyPatch, graph: ModuleType, calls: list[object]) -> None:
    monkeypatch.setattr(graph, "requirement_aware_policy_args", lambda *args: list(args))
    monkeypatch.setattr(graph, "run_hygiene", lambda *a, **k: calls.append(k["posargs"]))
    monkeypatch.setattr(graph, "run_policy", lambda *a, **k: None)
    monkeypatch.setattr(graph, "run_changed_lint", lambda *a, **k: None)
    monkeypatch.setattr(graph, "run_changed_test_modules", lambda *a, **k: pytest.fail("no test module changed"))


@pytest.mark.parametrize(
    "failure",
    [OperationalError("git diff failed with exit code 128"), InvalidInputError("--base-rev requires a revision")],
)
def test_fast_feedback_falls_back_when_change_classification_fails(
    monkeypatch: pytest.MonkeyPatch, graph: ModuleType, failure: Exception
) -> None:
    def unavailable(_root: object, _base: object) -> list[ChangeRecord]:
        raise failure

    calls: list[object] = []
    monkeypatch.setattr(graph, "collect_git_changes", unavailable)
    _stub_fast_feedback_lanes(monkeypatch, graph, calls)
    session = _Session()

    graph.run_fast_feedback(session, _Reporter(), ["--base-rev", "BASE"])

    assert calls == [["--all-files"]]
    assert session.logs == [f"fast-feedback change classification unavailable: {failure}"]


def test_fast_feedback_does_not_hide_a_defect_as_unavailable_classification(
    monkeypatch: pytest.MonkeyPatch, graph: ModuleType
) -> None:
    """A built-in ValueError is a defect; it fails the lane instead of degrading to the fallback."""

    def defect(_root: object, _base: object) -> list[ChangeRecord]:
        raise ValueError("synthetic defect")

    calls: list[object] = []
    monkeypatch.setattr(graph, "collect_git_changes", defect)
    _stub_fast_feedback_lanes(monkeypatch, graph, calls)

    session = _Session()
    reporter = _Reporter()
    with pytest.raises(ValueError, match="synthetic defect"):
        graph.run_fast_feedback(session, reporter, ["--base-rev", "BASE"])
    assert calls == []


def test_verify_shard_session_delegates(
    monkeypatch: pytest.MonkeyPatch, noxfile_module: ModuleType, tmp_path: Path
) -> None:
    captured: dict[str, object] = {}
    monkeypatch.setattr(
        noxfile_module,
        "run_shard_tests",
        lambda _session, _reporter, coverage_file, **kwargs: captured.update(
            {"coverage_file": coverage_file, **kwargs}
        ),
    )
    monkeypatch.setenv("RAES_SHARD_COUNT", "4")
    monkeypatch.setenv("RAES_SHARD_INDEX", "1")
    monkeypatch.setenv("RAES_VERIFY_COVERAGE_FILE", str(tmp_path / "out/.coverage.shard-1"))
    monkeypatch.setenv("RAES_SHARD_MANIFEST", str(tmp_path / "out/shard-1.json"))
    monkeypatch.setenv("RAES_SHARD_SOURCE_SHA", "abc123")

    noxfile_module.verify_shard(_Session())

    assert captured["shard_count"] == 4
    assert captured["shard_index"] == 1
    assert str(captured["coverage_file"]) == str(tmp_path / "out/.coverage.shard-1")
    assert str(captured["manifest_path"]) == str(tmp_path / "out/shard-1.json")
    assert captured["source_sha"] == "abc123"


def test_verify_coverage_reduce_session_delegates(
    monkeypatch: pytest.MonkeyPatch, noxfile_module: ModuleType, tmp_path: Path
) -> None:
    captured: dict[str, object] = {}
    monkeypatch.setattr(
        noxfile_module,
        "run_coverage_reduce",
        lambda _session, _reporter, reduce_dir, **kwargs: captured.update({"reduce_dir": reduce_dir, **kwargs}),
    )
    monkeypatch.setenv("RAES_COVERAGE_REDUCE_DIR", str(tmp_path / "reduce"))
    monkeypatch.setenv("RAES_SHARD_COUNT", "4")
    monkeypatch.setenv("RAES_SHARD_SOURCE_SHA", "def456")

    noxfile_module.verify_coverage_reduce(_Session())

    assert str(captured["reduce_dir"]) == str(tmp_path / "reduce")
    assert captured["shard_count"] == 4
    assert captured["source_sha"] == "def456"


def test_verify_fast_feedback_session_delegates(monkeypatch: pytest.MonkeyPatch, noxfile_module: ModuleType) -> None:
    calls: list[object] = []
    monkeypatch.setattr(noxfile_module, "run_fast_feedback", lambda *a, **k: calls.append(a))
    noxfile_module.verify_fast_feedback(_Session())
    assert len(calls) == 1


def test_required_env_helpers_fail_closed(monkeypatch: pytest.MonkeyPatch, noxfile_module: ModuleType) -> None:
    monkeypatch.delenv("RAES_SHARD_COUNT", raising=False)
    with pytest.raises(InvalidInputError, match="required"):
        noxfile_module._required_env("RAES_SHARD_COUNT")

    monkeypatch.setenv("RAES_SHARD_COUNT", "not-an-int-secret-sentinel")
    with pytest.raises(InvalidInputError, match="must be an integer") as raised:
        noxfile_module._required_env_int("RAES_SHARD_COUNT")
    assert "secret-sentinel" not in str(raised.value)

    monkeypatch.delenv(noxfile_module.VERIFY_COVERAGE_FILE_ENV, raising=False)
    with pytest.raises(InvalidInputError, match="required for an orchestrated coverage lane"):
        noxfile_module._required_coverage_file()


def test_hygiene_metadata_has_no_size_budget_but_keeps_other_checks(monkeypatch, graph):
    lanes = importlib.import_module("tools.nox_support.policy_lanes")
    metadata = [
        "implementations/architecture.json",
        "implementations/architecture-api/shared/decl.json",
        "implementations/architecture-api/planned/runtime.go",
        "implementations/go/runtime/httpapi/openapi.json",
    ]
    ordinary = [
        "sample.json",
        "implementations/architecture-api-copy/decl.json",
        "implementations/architecture.json.copy",
        "implementations/go/runtime/httpapi/openapi.json.copy",
    ]
    paths = metadata + ordinary
    calls = []
    scanned = []
    monkeypatch.setattr(lanes, "parse_hygiene_posargs", lambda *a, **k: SimpleNamespace(paths=paths, source="test"))
    monkeypatch.setattr(lanes, "select_text_paths", lambda paths: paths)
    monkeypatch.setattr(
        lanes, "run_pre_commit_hook", lambda _session, name, *args, **kwargs: calls.append((name, kwargs["paths"]))
    )
    monkeypatch.setattr(lanes, "run_gitleaks_dir_scan", lambda _session, paths: scanned.append(paths))
    graph.run_hygiene(_Session(), _Reporter(), posargs=paths, default_all_files=False)
    assert [selected for name, selected in calls if name == "check-added-large-files"] == [ordinary]
    for name in ("trailing-whitespace-fixer", "end-of-file-fixer", "check-merge-conflict", "detect-private-key"):
        assert [selected for check, selected in calls if check == name] == [paths]
    assert [selected for name, selected in calls if name == "check-json"] == [
        [path for path in paths if path.endswith(".json")]
    ]
    assert scanned == [paths]
