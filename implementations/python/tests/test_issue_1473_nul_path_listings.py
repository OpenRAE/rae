"""Git path listings that feed the gates return every name exactly as git stores it (#1473)."""

from __future__ import annotations

import importlib
import json
import os
import subprocess
import sys
from collections.abc import Callable
from pathlib import Path
from types import ModuleType, SimpleNamespace

import pytest
from tools import check_requirement_governance, check_schema_publication
from tools.policy.common import REPO_ROOT, changed_paths, load_yaml
from tools.policy.repo_policy import evaluate_repo_policy

# Without -z, git quotes a name with a byte above 0x80 (under the default core.quotePath=true), a control character
# or a double quote. Read in text mode, a carriage return or CRLF in a name becomes LF, and the old line split
# stripped spaces at either end of a path. Each stem names one schema publication record and one over-cap module.
_STEMS = ("plain", "naïve", "tab\tname", "new\nline", "carriage\rreturn", "crlf\r\nname", '"quoted"')
_RECORDS_DIR = "contracts/schema-publication/entries"
_RECORDS = sorted(f"{_RECORDS_DIR}/{stem}.json" for stem in _STEMS)
_MODULES = sorted(f"implementations/python/packages/raes/{stem}.py" for stem in _STEMS)
_NAMES = sorted((*_RECORDS, *_MODULES, " leading space.md", "trailing space.md "))
_BASE_FILES = (
    "README.md",
    "contracts/schema-publication-manifest.json",
    "tools/policy/adr_policy.yaml",
    "tools/policy/oversized_allowlist.yaml",
)
_SINCE_BASE = ["--base-rev", "HEAD~1"]
# Each mode's options for the listing helpers and the hygiene stages' arguments that select it.
_CHANGE_MODES: dict[str, tuple[dict[str, object], list[str]]] = {
    "staged": ({"staged": True}, ["--staged"]),
    "base revision": ({"base_rev": "HEAD~1"}, _SINCE_BASE),
    "working tree": ({}, []),
}
# A Latin-1 e acute, which is not UTF-8. An index entry needs no file, so filesystems that refuse the name run it too.
_NOT_UTF8_RECORD = _RECORDS_DIR.encode() + b"/caf\xe9.json"


def _git(repo: Path, *args: str | bytes, stdin: bytes | None = None) -> bytes:
    return subprocess.run(["git", *args], cwd=repo, input=stdin, check=True, capture_output=True).stdout


def _write(repo: Path, name: str, text: str) -> None:
    path = repo / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


@pytest.fixture
def repo(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """A real repository: the gates' configuration in one commit, and every name staged on top of it."""

    # Use git's built-in defaults, as CI runners do, whatever the developer's global or system configuration says.
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", os.devnull)
    monkeypatch.setenv("GIT_CONFIG_NOSYSTEM", "1")
    _git(tmp_path, "init", "-q")
    _git(tmp_path, "config", "user.email", "tests@example.invalid")
    _git(tmp_path, "config", "user.name", "Tests")
    _write(tmp_path, "README.md", "base\n")
    manifest = {"schema_version": check_schema_publication.SCHEMA_VERSION, "entries_directory": _RECORDS_DIR}
    _write(tmp_path, "contracts/schema-publication-manifest.json", json.dumps(manifest))
    _write(tmp_path, "tools/policy/adr_policy.yaml", (REPO_ROOT / "tools/policy/adr_policy.yaml").read_text("utf-8"))
    _write(tmp_path, "tools/policy/oversized_allowlist.yaml", "files: []\n")
    _git(tmp_path, "add", ".")
    _git(tmp_path, "commit", "-q", "-m", "base")
    line_cap = load_yaml(tmp_path / "tools/policy/adr_policy.yaml")["oversized_source_files"]["line_cap"]
    for stem, record, module in zip(_STEMS, _RECORDS, _MODULES, strict=True):
        _write(tmp_path, record, json.dumps({"contract_id": stem}))
        _write(tmp_path, module, "value = 0\n" * (line_cap + 1))
    for name in set(_NAMES) - {*_RECORDS, *_MODULES}:
        _write(tmp_path, name, "text\n")
    _git(tmp_path, "add", ".")
    return tmp_path


@pytest.fixture
def runner(repo: Path, monkeypatch: pytest.MonkeyPatch) -> ModuleType:
    """Import the nox runner against a stand-in nox (the project env has no nox), rooted at ``repo``."""

    monkeypatch.setitem(sys.modules, "nox", SimpleNamespace(Session=object))
    # Registering the key makes monkeypatch remove the stand-in import afterward.
    monkeypatch.setitem(sys.modules, "tools.nox_support.runner", None)
    monkeypatch.delitem(sys.modules, "tools.nox_support.runner")
    module = importlib.import_module("tools.nox_support.runner")
    monkeypatch.setattr(module, "REPO_ROOT", repo)
    return module


def _oversized_paths(repo: Path, listed: list[str]) -> list[str | None]:
    """The paths the repository policy's configured line cap rejects; the scratch repository holds no other package roots."""

    failures = evaluate_repo_policy(repo, listed, check_set="file-local", structural_runner=lambda _: [])
    return sorted(failure.path for failure in failures if failure.rule_id == "oversized-source-file")


@pytest.mark.parametrize("mode", list(_CHANGE_MODES))
def test_changed_path_listings_keep_every_name(repo: Path, runner: ModuleType, mode: str) -> None:
    if mode == "base revision":
        _git(repo, "commit", "-q", "-m", "names")
    options, hygiene_args = _CHANGE_MODES[mode]
    listed = changed_paths(repo, **options)

    assert sorted(listed) == _NAMES
    assert sorted(runner._changed_paths(**options)) == _NAMES
    assert sorted(runner._parse_hygiene_posargs(hygiene_args, default_all_files=False).paths) == _NAMES
    assert _oversized_paths(repo, listed) == _MODULES


def test_repository_listings_keep_every_name(repo: Path, runner: ModuleType) -> None:
    _git(repo, "commit", "-q", "-m", "names")
    tracked = sorted((*_BASE_FILES, *_NAMES))

    assert sorted(runner._tracked_repo_paths()) == tracked
    assert sorted(runner._parse_hygiene_posargs(["--all-files"], default_all_files=False).paths) == tracked
    assert check_schema_publication._git_paths(repo, "HEAD", _RECORDS_DIR) == _RECORDS
    entries, error = check_schema_publication._load_base_manifest(repo, "HEAD")
    assert error is None
    assert entries is not None
    assert sorted(entries) == sorted(_STEMS)


@pytest.mark.parametrize("staged", [True, False])
def test_merge_listing_keeps_every_name(repo: Path, monkeypatch: pytest.MonkeyPatch, staged: bool) -> None:
    """While dev is merged in, the requirement gate lists the delivery diff against the merge parent."""

    _git(repo, "commit", "-q", "-m", "names")
    _git(repo, "checkout", "-q", "-b", "integration", "HEAD~1")
    _write(repo, "upstream.md", "integration\n")
    _git(repo, "add", "upstream.md")
    _git(repo, "commit", "-q", "-m", "integration")
    _git(repo, "update-ref", "refs/remotes/origin/dev", "HEAD")
    _git(repo, "checkout", "-q", "-")
    _git(repo, "merge", "-q", "--no-ff", "--no-commit", "integration")
    monkeypatch.setattr(check_requirement_governance, "REPO_ROOT", repo)

    assert sorted(check_requirement_governance.requirement_changed_paths(staged=staged, base_rev=None)) == _NAMES


_LISTINGS: dict[str, Callable[[Path, ModuleType], object]] = {
    "policy changes": lambda repo, _runner: changed_paths(repo, base_rev="HEAD~1"),
    "hygiene changes": lambda _repo, runner: runner._parse_hygiene_posargs(_SINCE_BASE, default_all_files=False),
    "hygiene all files": lambda _repo, runner: runner._parse_hygiene_posargs(["--all-files"], default_all_files=False),
    "schema publication records": lambda repo, _runner: check_schema_publication._load_base_manifest(repo, "HEAD"),
}


@pytest.mark.parametrize("listing", list(_LISTINGS))
def test_a_name_that_is_not_utf8_stops_the_listing(repo: Path, runner: ModuleType, listing: str) -> None:
    """Names decode as strict UTF-8, like the repository's other -z listings, so the gate fails instead of skipping."""

    blob = _git(repo, "hash-object", "-w", "--stdin", stdin=b"{}\n").strip()
    _git(repo, "update-index", "--add", "--cacheinfo", b"100644," + blob + b"," + _NOT_UTF8_RECORD)
    _git(repo, "commit", "-q", "-m", "names")

    with pytest.raises(UnicodeDecodeError):
        _LISTINGS[listing](repo, runner)


@pytest.mark.parametrize("mode", ["explicit", "changed", "staged", "all-files"])
@pytest.mark.parametrize("linked_parent", [False, True])
def test_hygiene_refuses_external_links_in_every_selection(
    repo: Path, runner: ModuleType, tmp_path: Path, mode: str, linked_parent: bool
) -> None:
    from raes_contracts.errors import InvalidInputError

    _git(repo, "commit", "-qm", "prior names")
    name = "linked/selected.txt" if linked_parent else "selected.txt"
    _write(repo, name, "original\n")
    _git(repo, "add", name)
    _git(repo, "commit", "-qm", "selected file")
    _write(repo, name, "staged change\n")
    _git(repo, "add", name)
    outside = tmp_path.parent / (tmp_path.name + "-outside")
    outside.mkdir()
    target = outside / "selected.txt"
    target.write_bytes(b"synthetic host data  \n")
    (repo / name).unlink()
    if linked_parent:
        (repo / "linked").rmdir()
        (repo / "linked").symlink_to(outside, target_is_directory=True)
    else:
        (repo / name).symlink_to(target)
    options = {
        "explicit": [name],
        "changed": ["--base-rev", "HEAD~1"],
        "staged": ["--staged"],
        "all-files": ["--all-files"],
    }
    with pytest.raises(InvalidInputError):
        runner._parse_hygiene_posargs(options[mode], default_all_files=False)
    assert target.read_bytes() == b"synthetic host data  \n"


def test_hygiene_consumers_recheck_links_after_selection(
    repo: Path, runner: ModuleType, tmp_path: Path, monkeypatch
) -> None:
    from raes_contracts.errors import InvalidInputError

    _write(repo, "selected.txt", "original\n")
    assert runner._normalize_paths(["selected.txt"]) == ["selected.txt"]
    target = tmp_path.parent / (tmp_path.name + "-outside.txt")
    target.write_bytes(b"synthetic host data  \n")
    (repo / "selected.txt").unlink()
    (repo / "selected.txt").symlink_to(target)
    monkeypatch.setattr(
        runner, "_run_external_subprocess", lambda *a, **k: pytest.fail("consumer ran on an external link")
    )
    for consumer in (
        lambda: runner._text_paths(["selected.txt"]),
        lambda: runner._run_pre_commit_hook(None, "trailing-whitespace-fixer", paths=["selected.txt"]),
        lambda: runner._run_gitleaks_dir_scan(None, ["selected.txt"]),
    ):
        with pytest.raises(InvalidInputError):
            consumer()
    assert target.read_bytes() == b"synthetic host data  \n"


def test_hygiene_fixers_use_private_copies_and_preserve_index(repo: Path, runner: ModuleType, monkeypatch) -> None:
    from raes_contracts.errors import OperationalError

    _write(repo, "selected.txt", "staged\n")
    _git(repo, "add", "selected.txt")
    _write(repo, "selected.txt", "unstaged  \n")
    before = _git(repo, "write-tree")

    def fixer(*args, cwd, env):
        assert cwd != repo
        assert env["GIT_WORK_TREE"] == str(cwd)
        assert (cwd / "selected.txt").read_bytes() == b"unstaged  \n"
        (cwd / "selected.txt").write_bytes(b"unstaged\n")
        raise OperationalError("fixer applied a correction")

    monkeypatch.setattr(runner, "_run_external_subprocess", fixer)
    with pytest.raises(OperationalError):
        runner._run_pre_commit_hook(None, "trailing-whitespace-fixer", paths=["selected.txt"])
    assert (repo / "selected.txt").read_bytes() == b"unstaged\n"
    assert _git(repo, "write-tree") == before


def test_hygiene_scanner_refuses_a_linked_configuration(
    repo: Path, runner: ModuleType, tmp_path: Path, monkeypatch
) -> None:
    from raes_contracts.errors import InvalidInputError

    _write(repo, "selected.txt", "public fixture\n")
    target = tmp_path.parent / (tmp_path.name + "-outside.toml")
    target.write_bytes(b"synthetic host configuration\n")
    (repo / ".gitleaks.toml").symlink_to(target)
    monkeypatch.setattr(
        runner, "ensure_gitleaks", lambda *_: pytest.fail("scanner acquisition preceded safe input selection")
    )
    with pytest.raises(InvalidInputError):
        runner._run_gitleaks_dir_scan(None, ["selected.txt"])
    assert target.read_bytes() == b"synthetic host configuration\n"


def test_hygiene_snapshot_keeps_fixer_writes_on_the_opened_inode(
    repo: Path, runner: ModuleType, tmp_path: Path
) -> None:
    from tools.nox_support.hygiene_files import hygiene_snapshot

    _write(repo, "selected.txt", "original\n")
    outside = tmp_path.parent / (tmp_path.name + "-outside.txt")
    outside.write_bytes(b"synthetic host data\n")
    with hygiene_snapshot(repo, ["selected.txt"], writable=True) as snapshot:
        (repo / "selected.txt").unlink()
        (repo / "selected.txt").symlink_to(outside)
        (snapshot / "selected.txt").write_bytes(b"fixed\n")
    assert outside.read_bytes() == b"synthetic host data\n"


def test_hygiene_snapshot_enforces_its_resource_limits(repo: Path, runner: ModuleType, monkeypatch) -> None:
    from raes_contracts.errors import InvalidInputError
    from tools.nox_support import hygiene_files

    _write(repo, "one.txt", "one\n")
    _write(repo, "two.txt", "two\n")
    monkeypatch.setattr(hygiene_files, "_PATH_LIMIT", 1)
    with pytest.raises(InvalidInputError), hygiene_files.hygiene_snapshot(repo, ["one.txt", "two.txt"]):
        pytest.fail("excessive path count was accepted")
    monkeypatch.setattr(hygiene_files, "_PATH_LIMIT", 2)
    monkeypatch.setattr(hygiene_files, "_TOTAL_LIMIT", 4)
    with pytest.raises(InvalidInputError), hygiene_files.hygiene_snapshot(repo, ["one.txt", "two.txt"]):
        pytest.fail("excessive snapshot bytes were accepted")
    monkeypatch.setattr(hygiene_files, "_FILE_LIMIT", 3)
    with pytest.raises(InvalidInputError), hygiene_files.hygiene_snapshot(repo, ["one.txt"]):
        pytest.fail("excessive file bytes were accepted")


def test_hygiene_private_tools_preserve_a_relative_alternate_index(repo: Path, runner: ModuleType, monkeypatch) -> None:
    monkeypatch.setenv("GIT_INDEX_FILE", ".git/alternate-index")
    _git(repo, "read-tree", "HEAD")
    _write(repo, "selected.json", "{}\n")
    _git(repo, "add", "selected.json")
    observed = []

    def inspect(*args, cwd, env):
        assert env["GIT_INDEX_FILE"] == str(repo / ".git/alternate-index")
        result = subprocess.run(
            ["git", "diff", "--cached", "--name-only"], cwd=cwd, env=env, check=True, capture_output=True
        )
        observed.append(result.stdout)

    monkeypatch.setattr(runner, "_run_external_subprocess", inspect)
    runner._run_pre_commit_hook(None, "check-json", paths=["selected.json"])
    assert observed == [b"selected.json\n"]


def test_hygiene_private_tools_keep_unstaged_git_attributes(repo: Path, runner: ModuleType, monkeypatch) -> None:
    _write(repo, "selected.txt", "public fixture\n")
    _write(repo, ".gitattributes", "selected.txt filter=lfs\n")
    _git(repo, "add", "selected.txt", ".gitattributes")
    _write(repo, ".gitattributes", "selected.txt -filter\n")
    observed = []

    def inspect(*args, cwd, env):
        assert (cwd / ".gitattributes").read_bytes() == b"selected.txt -filter\n"
        result = subprocess.run(
            ["git", "check-attr", "filter", "--", "selected.txt"], cwd=cwd, env=env, check=True, capture_output=True
        )
        observed.append(result.stdout)

    monkeypatch.setattr(runner, "_run_external_subprocess", inspect)
    runner._run_pre_commit_hook(None, "check-added-large-files", "--maxkb", "500", paths=["selected.txt"])
    assert observed == [b"selected.txt: filter: unset\n"]
