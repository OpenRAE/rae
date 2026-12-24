"""Shared owners of repeated tool helpers (issue #1731, ADR-123 §2)."""

from __future__ import annotations

import argparse
import hashlib
import json
import json.decoder
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest
from raes_contracts.errors import InvalidInputError
from tools import maintained_client_acquisition as acquisition
from tools import tooling_policy_gate, vocabulary_snapshots
from tools import verified_tool_installation as installation
from tools.policy import checker_cli, common, record_shape
from tools.policy.common import PolicyFailure, failures_to_json


class _DigitError(InvalidInputError):
    pass


def test_bounded_integer_parser_returns_integers_and_raises_the_caller_error() -> None:
    parse = common.bounded_integer_parser(lambda: _DigitError("too many digits"))

    assert parse("-42") == -42
    with pytest.raises(_DigitError, match="too many digits") as excinfo:
        parse("9" * 5000)
    assert isinstance(excinfo.value.__cause__, ValueError)


def test_decode_bounded_json_names_the_source_in_each_limit_message(monkeypatch: pytest.MonkeyPatch) -> None:
    assert common.decode_bounded_json('{"a": [1, 2]}', "doc.json") == {"a": [1, 2]}
    with pytest.raises(InvalidInputError, match=r"^doc\.json contains an integer beyond the digit limit$"):
        common.decode_bounded_json("9" * 5000, "doc.json")

    # The decoder depth depends on the host stack; refuse the nesting as a host with a small stack does.
    def stack_limited(*_args: object, **_kwargs: object) -> tuple[object, int]:
        raise RecursionError("maximum recursion depth exceeded while decoding a JSON array")

    monkeypatch.setattr(json.decoder.JSONDecoder, "raw_decode", stack_limited)
    with pytest.raises(InvalidInputError, match=r"^doc\.json nests beyond the JSON decoder depth$") as excinfo:
        common.decode_bounded_json("[[]]", "doc.json")
    assert isinstance(excinfo.value.__cause__, RecursionError)


def test_decode_bounded_json_leaves_syntax_errors_to_the_caller() -> None:
    with pytest.raises(json.JSONDecodeError):
        common.decode_bounded_json("{", "doc.json")


def test_decode_bounded_json_keeps_duplicate_keys_as_the_json_module_does() -> None:
    assert common.decode_bounded_json('{"a": 1, "a": 2}', "doc.json") == {"a": 2}


# --- checker command line (tools.policy.checker_cli) ---


def _failure(rule: str = "rule-a") -> PolicyFailure:
    return PolicyFailure(rule, "message", "path/a")


def test_checker_options_keep_the_standard_help_text_and_default(tmp_path: Path) -> None:
    parser = argparse.ArgumentParser(description="d")
    checker_cli.add_repo_root_option(parser, tmp_path)
    checker_cli.add_json_option(parser)

    assert checker_cli.parse(parser, iter([])).repo_root == tmp_path
    parsed = checker_cli.parse(parser, ["--json", "--repo-root", "x"])
    assert parsed == argparse.Namespace(repo_root=Path("x"), json=True)
    help_text = " ".join(parser.format_help().split())
    assert "Repository root (defaults to the repo containing this file)." in help_text
    assert "Emit JSON failures." in help_text


def test_report_failures_renders_to_stderr_or_json_to_stdout(capsys: pytest.CaptureFixture[str]) -> None:
    assert checker_cli.report_failures([], as_json=False) == 0
    assert checker_cli.report_failures([], as_json=True) == 0
    assert capsys.readouterr() == ("", "")

    assert checker_cli.report_failures([_failure()], as_json=False) == 1
    assert capsys.readouterr() == ("", _failure().render() + "\n")
    assert checker_cli.report_failures([_failure()], as_json=True) == 1
    assert capsys.readouterr() == (failures_to_json([_failure()]) + "\n", "")


def test_report_failures_keeps_the_stdout_and_empty_json_variants(capsys: pytest.CaptureFixture[str]) -> None:
    assert checker_cli.report_failures([], as_json=True, empty_json=True) == 0
    assert capsys.readouterr() == (failures_to_json([]) + "\n", "")
    assert checker_cli.report_failures([_failure()], as_json=False, stream=sys.stdout) == 1
    assert capsys.readouterr() == (_failure().render() + "\n", "")


def test_run_failure_check_reports_an_expected_error_with_its_label(capsys: pytest.CaptureFixture[str]) -> None:
    def broken() -> list[PolicyFailure]:
        raise InvalidInputError("bad input")

    assert checker_cli.run_failure_check(broken, label="demo-check", as_json=False) == 1
    assert capsys.readouterr() == ("", "demo-check: bad input\n")
    assert checker_cli.run_failure_check(lambda: [_failure()], label="demo-check", as_json=False) == 1
    assert capsys.readouterr().err == _failure().render() + "\n"


def test_run_failure_check_lets_an_unexpected_error_reach_the_application_boundary() -> None:
    def broken() -> list[PolicyFailure]:
        raise KeyError("defect")

    with pytest.raises(KeyError):
        checker_cli.run_failure_check(broken, label="demo-check", as_json=False)


def test_repository_waivers_apply_the_exceptions_file(tmp_path: Path) -> None:
    failures = [_failure("waived-rule"), _failure("kept-rule")]
    assert checker_cli.apply_repository_waivers(failures, tmp_path, optional=True) == failures
    with pytest.raises(FileNotFoundError):
        checker_cli.apply_repository_waivers(failures, tmp_path)

    exceptions = tmp_path / "tools" / "policy" / "exceptions.yaml"
    exceptions.parent.mkdir(parents=True)
    exceptions.write_text("exceptions:\n  - rule_id: waived-rule\n    paths: [path/a]\n", encoding="utf-8")
    assert checker_cli.apply_repository_waivers(failures, tmp_path, optional=True) == [_failure("kept-rule")]
    assert checker_cli.apply_repository_waivers(failures, tmp_path) == [_failure("kept-rule")]


# --- locked single-binary installation (tools.verified_tool_installation.ensure_locked_tool) ---


def _locked_selection(*, sources: int = 1, raw: int = 1, installed: int = 1) -> SimpleNamespace:
    return SimpleNamespace(
        source_urls=[f"https://example.test/{index}" for index in range(sources)],
        raw_manifest=[SimpleNamespace(path=f"raw-{index}") for index in range(raw)],
        installed_manifest=[SimpleNamespace(path=f"bin-{index}") for index in range(installed)],
    )


def test_ensure_locked_tool_selects_the_host_profile_and_threads_the_lock_into_acquisition(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    selection = _locked_selection()
    requested: dict[str, object] = {}
    acquired: dict[str, object] = {}
    installed: dict[str, object] = {}

    def select(**kwargs: object) -> SimpleNamespace:
        requested.update(kwargs)
        return selection

    def acquire(**kwargs: object) -> bytes:
        acquired.update(kwargs)
        return b"raw bytes"

    def install(repo_root: Path, selected: object, **kwargs: object) -> Path:
        installed.update(kwargs, repo_root=repo_root, selected=selected, raw=kwargs["acquire"]())
        return tmp_path / "bin"

    monkeypatch.setattr(tooling_policy_gate, "host_platform_id", lambda: "linux-test")
    monkeypatch.setattr(tooling_policy_gate, "load_tooling_artifact_selection", select)
    monkeypatch.setattr(installation, "ensure_verified_installation", install)
    local_input = tmp_path / "replica"

    result = installation.ensure_locked_tool(
        tmp_path,
        installation.LockedTool("demo-tool", "demo", installation.materialize_direct),
        version="1.2.3",
        acquire=acquire,
        legacy_path=tmp_path / "legacy",
        local_input=local_input,
        installation_root=tmp_path / "installations",
    )

    assert result == tmp_path / "bin"
    assert requested == {
        "artifact_id": "demo-tool",
        "version": "1.2.3",
        "platform_id": "linux-test",
        "profile_id": "public-linux-test",
    }
    assert acquired == {
        "artifact_id": "demo-tool",
        "source_url": "https://example.test/0",
        "expected": selection.raw_manifest[0],
        "local_input": local_input,
    }
    assert installed["selected"] is selection
    assert installed["raw"] == b"raw bytes"
    assert installed["materialize"] is installation.materialize_direct
    assert installed["legacy_path"] == tmp_path / "legacy"
    assert installed["installation_root"] == tmp_path / "installations"


@pytest.mark.parametrize("shape", [{"sources": 2}, {"raw": 0}, {"installed": 2}])
def test_ensure_locked_tool_refuses_a_lock_that_is_not_one_source_one_asset_one_binary(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path, shape: dict[str, int]
) -> None:
    monkeypatch.setattr(tooling_policy_gate, "host_platform_id", lambda: "linux-test")
    monkeypatch.setattr(tooling_policy_gate, "load_tooling_artifact_selection", lambda **_: _locked_selection(**shape))

    def never(**_kwargs: object) -> bytes:
        raise AssertionError("acquisition must not run")

    tool = installation.LockedTool("demo-tool", "demo", installation.materialize_tar_gz)
    with pytest.raises(tooling_policy_gate.ArtifactPolicyError) as excinfo:
        installation.ensure_locked_tool(
            tmp_path,
            tool,
            version="1",
            acquire=never,
            legacy_path=tmp_path / "legacy",
        )
    assert str(excinfo.value) == "demo lock selection must contain one source, raw asset, and installed binary"


# --- vocabulary source snapshots (tools.vocabulary_snapshots) ---


def test_field_and_citation_failures_keep_the_field_order_and_message_form() -> None:
    actual = {"a": 1, "b": "x", "c": None}
    expected = {"c": None, "b": "y", "a": 2}

    assert vocabulary_snapshots.field_failures("doc: ", actual, expected) == [
        "doc: b is 'x'; expected 'y'",
        "doc: a is 1; expected 2",
    ]
    assert vocabulary_snapshots.citation_failures("doc: ", ["u1"], ("u1", "u2")) == [
        "doc: citation_urls must include u2"
    ]


@pytest.mark.parametrize(
    "url",
    ["http://good.example/x", "https://bad.example/x", "https://[::1/x", "ftp://good.example/x"],
)
def test_pinned_url_failure_requires_https_and_the_source_rule(url: str) -> None:
    def allowed(parsed: object) -> bool:
        return parsed.netloc == "good.example"

    assert vocabulary_snapshots.pinned_url_failure("https://good.example/x", allowed, "pinned") is None
    assert vocabulary_snapshots.pinned_url_failure(url, allowed, "pinned") == "pinned"


def test_select_snapshot_refuses_a_lock_without_one_source_and_one_raw_object(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    requested: dict[str, object] = {}

    def select(**kwargs: object) -> SimpleNamespace:
        requested.update(kwargs)
        return SimpleNamespace(source_urls=["a", "b"], raw_manifest=["raw"])

    monkeypatch.setattr(tooling_policy_gate, "load_tooling_artifact_selection", select)

    with pytest.raises(tooling_policy_gate.ArtifactPolicyError, match="^Demo lock selection must contain"):
        vocabulary_snapshots.select_snapshot(artifact_id="demo-snapshot", version="1", lock_name="Demo")
    assert requested == {
        "artifact_id": "demo-snapshot",
        "version": "1",
        "platform_id": "source-any",
        "profile_id": "source-snapshot",
    }


def test_verify_snapshot_stops_on_a_url_failure_before_any_transport() -> None:
    def never(**_kwargs: object) -> bytes:
        raise AssertionError("acquisition must not run")

    failures = vocabulary_snapshots.verify_snapshot(
        SimpleNamespace(source_urls=["u"], raw_manifest=["raw"]),
        source_path="doc.json",
        artifact_id="demo",
        url_failure="doc.json: pinned",
        acquire=never,
        compare=lambda _data: ["unreachable"],
    )

    assert failures == ["doc.json: pinned"]


def test_verify_snapshot_reports_an_acquisition_refusal_and_compares_admitted_bytes(tmp_path: Path) -> None:
    selection = SimpleNamespace(source_urls=["https://good.example/x"], raw_manifest=["raw"])
    seen: dict[str, object] = {}

    def refuse(**kwargs: object) -> bytes:
        seen.update(kwargs)
        raise acquisition.ArtifactAcquisitionError("local input failed locked identity validation")

    assert vocabulary_snapshots.verify_snapshot(
        selection,
        source_path="doc.json",
        artifact_id="demo",
        url_failure=None,
        acquire=refuse,
        compare=lambda _data: ["unreachable"],
        local_input=tmp_path,
    ) == ["doc.json: local input failed locked identity validation"]
    assert seen == {
        "artifact_id": "demo",
        "source_url": "https://good.example/x",
        "expected": "raw",
        "local_input": tmp_path,
    }
    assert vocabulary_snapshots.verify_snapshot(
        selection,
        source_path="doc.json",
        artifact_id="demo",
        url_failure=None,
        acquire=lambda **_kwargs: b"bytes",
        compare=lambda data: [data.decode()],
    ) == ["bytes"]


def test_require_verify_remote_names_every_local_input_option() -> None:
    parser = argparse.ArgumentParser(prog="demo")
    parser.add_argument("--verify-remote", action="store_true")
    parser.add_argument("--a-input")
    parser.add_argument("--b-input")

    vocabulary_snapshots.require_verify_remote(
        parser, parser.parse_args(["--verify-remote", "--a-input", "x"]), "--a-input"
    )
    arguments = parser.parse_args(["--b-input", "x"])
    with pytest.raises(SystemExit):
        vocabulary_snapshots.require_verify_remote(parser, arguments, "--a-input", "--b-input")


def test_require_verify_remote_message_matches_the_option_count(capsys: pytest.CaptureFixture[str]) -> None:
    parser = argparse.ArgumentParser(prog="demo")
    parser.add_argument("--verify-remote", action="store_true")
    parser.add_argument("--a-input")
    parser.add_argument("--b-input")
    for options, message in (
        (("--a-input",), "--a-input requires --verify-remote"),
        (("--a-input", "--b-input"), "--a-input and --b-input require --verify-remote"),
    ):
        arguments = parser.parse_args(["--a-input", "x"])
        with pytest.raises(SystemExit):
            vocabulary_snapshots.require_verify_remote(parser, arguments, *options)
        assert capsys.readouterr().err.rstrip().endswith(f"error: {message}")


def test_run_snapshot_checker_prefixes_each_line_with_the_label(capsys: pytest.CaptureFixture[str]) -> None:
    assert vocabulary_snapshots.run_snapshot_checker("demo", lambda: [], (InvalidInputError,)) == 0
    assert vocabulary_snapshots.run_snapshot_checker("demo", lambda: ["one", "two"], (InvalidInputError,)) == 1
    assert capsys.readouterr() == ("", "[demo] one\n[demo] two\n")

    def broken() -> list[str]:
        raise InvalidInputError("bad snapshot")

    assert vocabulary_snapshots.run_snapshot_checker("demo", broken, (InvalidInputError,)) == 1
    assert capsys.readouterr().err == "[demo] bad snapshot\n"


# --- authored record shapes (tools.policy.record_shape) and file digests ---


def test_exact_keys_requires_an_object_with_exactly_the_expected_fields() -> None:
    failures: list[PolicyFailure] = []
    shape = {"rule_id": "r", "label": "record", "path": "doc.json"}

    assert record_shape.exact_keys({"a": 1, "b": 2}, {"a", "b"}, failures, **shape)
    assert not record_shape.exact_keys([], {"a"}, failures, **shape)
    assert not record_shape.exact_keys({"a": 1}, {"a", "b"}, failures, **shape)
    assert failures == [
        PolicyFailure("r", "record must be an object", "doc.json"),
        PolicyFailure("r", "record fields must exactly match ['a', 'b']; got ['a']", "doc.json"),
    ]


def test_bounded_list_reports_a_non_list_and_an_entry_count_above_the_limit() -> None:
    failures: list[PolicyFailure] = []
    shape = {"rule_id": "r", "label": "items", "path": "doc.json"}

    assert record_shape.bounded_list([1, 2], 2, failures, **shape) == [1, 2]
    assert record_shape.bounded_list("x", 2, failures, **shape) == []
    assert record_shape.bounded_list([1, 2, 3], 2, failures, **shape) == []
    assert [failure.message for failure in failures] == ["items must be a list", "items exceeds the 2-entry limit"]


def test_record_ids_collects_valid_ids_and_reports_invalid_and_duplicate_ids() -> None:
    failures: list[PolicyFailure] = []
    records = [{"id": "a-1"}, {"id": "a-1"}, {"id": "Bad"}, "not-a-record", {"id": "b"}]

    ids = record_shape.record_ids(records, "id", failures, rule_id="r", label="source", path="doc.json")

    assert ids == {"a-1", "b"}
    assert [failure.message for failure in failures] == [
        "source has invalid id 'Bad'",
        "duplicate source ids: ['a-1']",
    ]


def test_identifier_text_and_membership_predicates() -> None:
    assert record_shape.valid_id("abc-12")
    assert not record_shape.valid_id("abc--12")
    assert not record_shape.valid_id(12)
    assert record_shape.bounded_text("x" * 6000)
    assert not record_shape.bounded_text("x" * 6001)
    assert not record_shape.bounded_text("   ")
    assert record_shape.bounded_text("abcd", maximum=4)
    assert not record_shape.member(["unhashable"], {"a"})
    assert record_shape.member("a", {"a"})
    assert not record_shape.hashable({})
    assert list(record_shape.members(5)) == []


def test_sha256_file_reads_the_file_in_chunks(tmp_path: Path) -> None:
    payload = b"a" * (3 * 1024 * 1024 + 7)
    path = tmp_path / "payload.bin"
    path.write_bytes(payload)

    assert common.sha256_file(path) == hashlib.sha256(payload).hexdigest()


# --- hardened boundaries ---


def _observe_validator(monkeypatch: pytest.MonkeyPatch) -> list[list[str]]:
    observed: list[list[str]] = []

    def run(argv: list[str], **_kwargs: object) -> SimpleNamespace:
        observed.append(argv)
        return SimpleNamespace(returncode=1, stdout="", stderr="")

    monkeypatch.setattr(tooling_policy_gate.shutil, "which", lambda _name: "/usr/bin/uv")
    monkeypatch.setattr(tooling_policy_gate.subprocess, "run", run)
    return observed


def test_a_reviewed_selection_identity_reaches_the_validator_as_an_option_value(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    observed = _observe_validator(monkeypatch)

    with pytest.raises(tooling_policy_gate.ArtifactPolicyError, match="selection rejected$"):
        tooling_policy_gate.load_tooling_artifact_selection(
            artifact_id="vale", version="3.9.1+build", platform_id="linux-x86_64", profile_id="public-linux-x86_64"
        )

    assert observed[0][-4:] == [
        "--select-artifact=vale",
        "--version=3.9.1+build",
        "--platform-id=linux-x86_64",
        "--profile-id=public-linux-x86_64",
    ]


@pytest.mark.parametrize(
    "identity",
    ["--select-host-profile=x", "-v", "", " vale", "vale tool", "vale;id", "vale/../x", "v\u00e5le", "vale\n"],
)
def test_a_selection_identity_outside_the_reviewed_token_form_never_reaches_the_validator(
    monkeypatch: pytest.MonkeyPatch, identity: str
) -> None:
    observed = _observe_validator(monkeypatch)

    with pytest.raises(tooling_policy_gate.ArtifactPolicyError, match="selection rejected$"):
        tooling_policy_gate.load_tooling_artifact_selection(
            artifact_id="vale", version="1", platform_id=identity, profile_id="public-linux-x86_64"
        )
    with pytest.raises(tooling_policy_gate.ArtifactPolicyError, match="selection rejected$"):
        tooling_policy_gate.load_tooling_host_profile_selection(identity)

    assert observed == []


def test_every_reviewed_lock_and_host_selection_reaches_the_validator(monkeypatch: pytest.MonkeyPatch) -> None:
    observed = _observe_validator(monkeypatch)
    tooling = Path(tooling_policy_gate.REPO_ROOT) / "implementations" / "tooling"
    lock = json.loads((tooling / "artifacts.lock.json").read_text(encoding="utf-8"))
    profiles = json.loads((tooling / "profiles" / "development-profiles.json").read_text(encoding="utf-8"))
    selections = [
        (artifact["artifact_id"], artifact["version"], platform["platform_id"], profile_id)
        for artifact in lock["artifacts"]
        for platform in artifact["platforms"]
        for profile_id in platform["profile_ids"]
    ]
    hosts = [host["host_profile_id"] for host in profiles["host_profiles"]]

    for artifact_id, version, platform_id, profile_id in selections:
        with pytest.raises(tooling_policy_gate.ArtifactPolicyError):
            tooling_policy_gate.load_tooling_artifact_selection(
                artifact_id=artifact_id, version=version, platform_id=platform_id, profile_id=profile_id
            )
    for host_profile_id in hosts:
        with pytest.raises(tooling_policy_gate.ArtifactPolicyError):
            tooling_policy_gate.load_tooling_host_profile_selection(host_profile_id)

    assert selections
    assert hosts
    assert len(observed) == len(selections) + len(hosts)


def test_safe_repo_path_refuses_an_escape_before_and_after_link_resolution(tmp_path: Path) -> None:
    root = tmp_path / "repo"
    (root / "inside").mkdir(parents=True)
    (tmp_path / "outside").mkdir()
    (root / "link").symlink_to(tmp_path / "outside")

    assert common.safe_repo_path(root, "inside") == (root / "inside").resolve()
    assert common.safe_repo_path(root, "../outside") is None
    assert common.safe_repo_path(root, "/etc") is None
    assert common.safe_repo_path(root, "link") is None
