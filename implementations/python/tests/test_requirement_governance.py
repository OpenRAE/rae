from __future__ import annotations

import json
import shutil
import socket
import sys
import threading
from io import BytesIO
from pathlib import Path
from urllib.error import HTTPError, URLError

import pytest
from raes_contracts.errors import OperationalError

REPO_ROOT = Path(__file__).resolve().parents[3]
if str(REPO_ROOT) not in sys.path:
    sys.path.insert(0, str(REPO_ROOT))

from tools.check_requirement_governance import (
    _env_flag,
    classify_ground_control_error,
    emit_failures,
    evaluate_against_ground_control,
    governed_requirement_paths,
    is_dev_to_main_promotion,
    report_missing_uid,
    report_unevaluated,
)
from tools.policy import requirement_governance
from tools.policy.common import PolicyFailure
from tools.policy.requirement_governance import (
    GroundControlAuthRequired,
    GroundControlHttpClient,
    GroundControlUnavailable,
    detect_requirement_uid,
    evaluate_requirement_governance,
    requirement_uid_from_context,
    resolve_base_url,
    resolve_timeout_seconds,
    resolve_token,
)


class FakeClient:
    def __init__(self, requirements: dict[str, dict], traceability: dict[str, list[dict]]) -> None:
        self.requirements = requirements
        self.traceability = traceability

    def get_requirement(self, project: str, uid: str) -> dict:
        return self.requirements[uid]

    def get_traceability(self, requirement_id: str) -> list[dict]:
        return self.traceability.get(requirement_id, [])


def write_text(path: Path, content: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")


def setup_policy_repo(tmp_path: Path) -> Path:
    policy_dir = tmp_path / "tools" / "policy"
    policy_dir.mkdir(parents=True, exist_ok=True)
    shutil.copy(REPO_ROOT / "tools" / "policy" / "requirement_order.yaml", policy_dir / "requirement_order.yaml")
    return tmp_path


def make_client(*, requirement_status: str = "DRAFT", api_412_status: str = "DRAFT") -> FakeClient:
    requirements = {
        "GOV-918": {"id": "req-gov-918", "uid": "GOV-918", "status": requirement_status},
        "API-412": {"id": "req-api-412", "uid": "API-412", "status": api_412_status},
        "RUN-300": {"id": "req-run-300", "uid": "RUN-300", "status": "ACTIVE"},
        "RUN-311": {"id": "req-run-311", "uid": "RUN-311", "status": "ACTIVE"},
        "RUN-313": {"id": "req-run-313", "uid": "RUN-313", "status": "DRAFT"},
        "EXP-701": {"id": "req-exp-701", "uid": "EXP-701", "status": "ACTIVE"},
        "GOV-917": {"id": "req-gov-917", "uid": "GOV-917", "status": "ACTIVE"},
        "GOV-919": {"id": "req-gov-919", "uid": "GOV-919", "status": "ACTIVE"},
        "GOV-920": {"id": "req-gov-920", "uid": "GOV-920", "status": "ACTIVE"},
        "GOV-921": {"id": "req-gov-921", "uid": "GOV-921", "status": "ACTIVE"},
        "GOV-922": {"id": "req-gov-922", "uid": "GOV-922", "status": "ACTIVE"},
    }
    traceability = {
        "req-gov-918": [
            {
                "artifact_identifier": "implementations/python/packages/raes_processor/bindings.py",
                "artifact_type": "CODE_FILE",
                "link_type": "IMPLEMENTS",
            },
            {
                "artifact_identifier": "implementations/python/tests/test_concept_authority.py",
                "artifact_type": "TEST",
                "link_type": "TESTS",
            },
        ],
        "req-api-412": [
            {
                "artifact_identifier": "implementations/python/packages/raes_processor/manifest.py",
                "artifact_type": "CODE_FILE",
                "link_type": "IMPLEMENTS",
            }
        ],
        "req-run-313": [],
        "req-exp-701": [
            {
                "artifact_identifier": "implementations/python/packages/raes_contracts/contracts.py",
                "artifact_type": "CODE_FILE",
                "link_type": "IMPLEMENTS",
            },
            {
                "artifact_identifier": "implementations/python/tests/test_runtime_contracts.py",
                "artifact_type": "TEST",
                "link_type": "TESTS",
            },
        ],
    }
    return FakeClient(requirements=requirements, traceability=traceability)


def test_detect_requirement_uid_from_branch_name() -> None:
    assert detect_requirement_uid("feature/GOV-918-cross-artifact-binding") == "GOV-918"
    assert detect_requirement_uid("15-gov-918-cross-artifact-concept-binding") == "GOV-918"
    assert detect_requirement_uid("feature/no-uid-here") is None


@pytest.mark.parametrize(
    ("path", "allowed"),
    [
        ("implementations/go/internal/sdl/authoring/substitution_scalar.go", True),
        ("implementations/go/sdl/numeric_derivations_test.go", True),
        ("implementations/go/contract/binding/instantiated-scenario-v1_generated.go", True),
        ("implementations/go/internal/contract/corpus/data/0014", True),
        ("implementations/go/runtime/control/provider_admission.go", False),
        ("implementations/go/unowned/driver.go", False),
    ],
)
def test_sdl_language_native_ownership_keeps_runtime_boundary(path, allowed):
    policy = requirement_governance.load_policy(REPO_ROOT)
    match = requirement_governance.match_phase(policy, "DSL-101")
    failures = requirement_governance._check_path_ownership(policy, match, [path], requirement_uid="DSL-101")
    assert (not failures) is allowed


def test_ground_control_http_client_bounds_external_requests(monkeypatch) -> None:
    observed: dict[str, float] = {}

    class Response:
        def __enter__(self):
            return self

        def __exit__(self, *args):
            return None

        def read(self) -> bytes:
            return b'{"id":"req-asr-535","uid":"ASR-535","status":"ACTIVE"}'

    def fake_urlopen(request, *, timeout: float):
        observed["timeout"] = timeout
        return Response()

    monkeypatch.setattr(requirement_governance, "urlopen", fake_urlopen)

    client = GroundControlHttpClient("http://ground-control.invalid")

    assert client.get_requirement("project", "ASR-535") == {"id": "req-asr-535", "uid": "ASR-535", "status": "ACTIVE"}
    assert observed["timeout"] == 5.0


@pytest.mark.parametrize(
    ("error", "message"),
    (
        (HTTPError("http://ground-control.invalid", 503, "unavailable", None, BytesIO(b"offline")), "^HTTP 503$"),
        (URLError("connection refused"), "^connection failed$"),
        (URLError(ConnectionRefusedError(111, "refused")), r"^connection failed \(ConnectionRefusedError\)$"),
        (TimeoutError(), "^request timed out$"),
        (ConnectionResetError("reset by peer"), r"^connection failed \(ConnectionResetError\)$"),
    ),
)
def test_ground_control_http_client_maps_transport_failures_to_unavailable(
    monkeypatch,
    error: Exception,
    message: str,
) -> None:
    def failing_urlopen(_request, *, timeout: float):
        assert timeout == 5.0
        raise error

    monkeypatch.setattr(requirement_governance, "urlopen", failing_urlopen)
    client = GroundControlHttpClient("http://ground-control.invalid")

    with pytest.raises(GroundControlUnavailable, match=message):
        client.get_requirement("project", "ASR-535")


def _raw_reply(
    status: str, body: bytes, *, declared_length: int | None = None, content_type: str = "application/json"
) -> bytes:
    length = len(body) if declared_length is None else declared_length
    head = f"HTTP/1.1 {status}\r\nContent-Type: {content_type}\r\nContent-Length: {length}\r\nConnection: close\r\n\r\n"
    return head.encode("ascii") + body


def _read_request_head(conn: socket.socket) -> None:
    received = b""
    while b"\r\n\r\n" not in received:
        chunk = conn.recv(4096)
        if not chunk:
            return
        received += chunk


@pytest.fixture
def one_shot_ground_control(monkeypatch):
    """Answer one request on localhost with a canned raw reply, then close the socket."""
    for name in ("http_proxy", "HTTP_PROXY"):
        monkeypatch.delenv(name, raising=False)
    threads: list[threading.Thread] = []

    def serve(reply: bytes) -> str:
        listener = socket.create_server(("127.0.0.1", 0))
        listener.settimeout(5)

        def answer() -> None:
            with listener:
                conn, _ = listener.accept()
                with conn:
                    conn.settimeout(5)
                    _read_request_head(conn)
                    conn.sendall(reply)

        thread = threading.Thread(target=answer, daemon=True)
        thread.start()
        threads.append(thread)
        host, port = listener.getsockname()[:2]
        return f"http://{host}:{port}"

    yield serve
    for thread in threads:
        thread.join(timeout=5)


@pytest.mark.parametrize(
    ("reply", "error_type", "message"),
    (
        pytest.param(
            b"", GroundControlUnavailable, r"^connection failed \(RemoteDisconnected\)$", id="closed-without-response"
        ),
        pytest.param(
            _raw_reply("200 OK", b'{"status":', declared_length=64),
            GroundControlUnavailable,
            r"^connection failed \(IncompleteRead\)$",
            id="truncated-body",
        ),
        pytest.param(
            _raw_reply("200 OK", b"<html><body>Sign in</body></html>", content_type="text/html"),
            GroundControlUnavailable,
            "^malformed response$",
            id="html-login-page",
        ),
        pytest.param(
            _raw_reply("200 OK", b'{"status": "\xff"}'),
            GroundControlUnavailable,
            "^malformed response$",
            id="non-utf8-json",
        ),
        pytest.param(
            _raw_reply("503 Service Unavailable", b"off", declared_length=64),
            GroundControlUnavailable,
            "^HTTP 503$",
            id="truncated-503-body",
        ),
        pytest.param(
            _raw_reply("401 Unauthorized", b"auth", declared_length=64),
            GroundControlAuthRequired,
            "^HTTP 401$",
            id="truncated-401-body",
        ),
    ),
)
def test_ground_control_http_client_classifies_malformed_replies(
    one_shot_ground_control,
    reply: bytes,
    error_type: type[Exception],
    message: str,
) -> None:
    client = GroundControlHttpClient(one_shot_ground_control(reply), timeout_seconds=5.0)

    with pytest.raises(error_type, match=message):
        client.get_requirement("project", "ASR-535")


def test_dropped_ground_control_reply_is_reported_as_unavailable(monkeypatch, capsys, one_shot_ground_control) -> None:
    base_url = one_shot_ground_control(b"")
    monkeypatch.setattr("tools.check_requirement_governance.resolve_base_url", lambda _root: base_url)

    exit_code = evaluate_against_ground_control([], "GOV-918", require_governance=True, as_json=False)

    assert exit_code == 1
    err = capsys.readouterr().err
    assert "ground-control-unavailable" in err
    assert "RemoteDisconnected" in err


def test_ground_control_failures_are_operational_errors() -> None:
    assert issubclass(requirement_governance.GroundControlError, OperationalError)
    assert issubclass(GroundControlUnavailable, requirement_governance.GroundControlError)
    assert issubclass(GroundControlAuthRequired, requirement_governance.GroundControlError)


@pytest.mark.parametrize("code", (401, 503))
def test_ground_control_error_output_never_carries_the_response_body(monkeypatch, capsys, code: int) -> None:
    sentinel = "SECRET-SENTINEL-gc-response-body"

    def failing_urlopen(_request, *, timeout: float):
        raise HTTPError("http://ground-control.invalid", code, "refused", None, BytesIO(sentinel.encode()))

    monkeypatch.setattr(requirement_governance, "urlopen", failing_urlopen)
    client = GroundControlHttpClient("http://ground-control.invalid", token="token")

    with pytest.raises(requirement_governance.GroundControlError) as raised:
        client.get_requirement("project", "ASR-1")
    assert str(code) in str(raised.value)
    assert sentinel not in str(raised.value)
    rule_id, message = classify_ground_control_error(raised.value)
    report_unevaluated(rule_id=rule_id, message=message, require_governance=True, as_json=False)
    report_unevaluated(rule_id=rule_id, message=message, require_governance=True, as_json=True)
    output = capsys.readouterr()
    assert sentinel not in output.out + output.err


def test_ground_control_transport_failure_never_carries_the_reason_text(monkeypatch) -> None:
    sentinel = "SECRET-SENTINEL-gc-host-detail"

    def failing_urlopen(_request, *, timeout: float):
        raise URLError(OSError(-2, sentinel))

    monkeypatch.setattr(requirement_governance, "urlopen", failing_urlopen)

    client = GroundControlHttpClient("http://ground-control.invalid")
    with pytest.raises(GroundControlUnavailable) as raised:
        client.get_requirement("project", "ASR-1")
    assert str(raised.value) == "connection failed (OSError)"
    assert sentinel not in str(raised.value)


def test_requirement_uid_context_precedence(monkeypatch) -> None:
    monkeypatch.setenv("RAES_REQUIREMENT_UID", "API-412")

    assert requirement_uid_from_context("feature/GOV-918-work", "ASR-535") == "ASR-535"
    assert requirement_uid_from_context("feature/GOV-918-work", None) == "API-412"

    monkeypatch.delenv("RAES_REQUIREMENT_UID")
    assert requirement_uid_from_context("feature/GOV-918-work", None) == "GOV-918"


def test_governed_requirement_paths_excludes_exempt_tooling_files() -> None:
    assert governed_requirement_paths(
        [
            "implementations/python/packages/raes_processor/manifest.py",
            "implementations/python/tests/test_repo_policy_tools.py",
            ".pre-commit-config.yaml",
            "tools/check_json_artifacts.py",
        ]
    ) == ["implementations/python/packages/raes_processor/manifest.py"]


def test_dev_to_main_promotion_is_detected(monkeypatch) -> None:
    monkeypatch.setenv("GITHUB_HEAD_REF", "dev")
    monkeypatch.setenv("GITHUB_BASE_REF", "main")

    assert is_dev_to_main_promotion()


def test_dev_to_non_main_is_not_a_promotion(monkeypatch) -> None:
    monkeypatch.setenv("GITHUB_HEAD_REF", "dev")
    monkeypatch.setenv("GITHUB_BASE_REF", "release")

    assert not is_dev_to_main_promotion()


def test_archived_requirements_are_rejected(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client(requirement_status="ARCHIVED")

    failures = evaluate_requirement_governance(
        repo_root,
        ["implementations/python/packages/raes_processor/bindings.py"],
        client=client,
        requirement_uid="GOV-918",
    )

    assert [failure.rule_id for failure in failures] == ["requirement-invalid-status"]


def test_blocked_phase_requires_previous_phase_completion(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client(api_412_status="DRAFT")
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_processor" / "manifest.py",
        "VALUE = 1\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        ["implementations/python/packages/raes_processor/manifest.py"],
        client=client,
        requirement_uid="API-412",
    )

    assert [failure.rule_id for failure in failures] == ["requirement-order-blocked"]


def test_manual_release_phase_blocks_without_status_lookup(tmp_path: Path, monkeypatch) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    canonical_project = requirement_governance.load_policy(repo_root)["project"]
    policy = {
        "project": canonical_project,
        "phases": [
            {"id": "manual-gate", "manual_release": True},
            {
                "id": "governed",
                "requirements": ["GOV-918"],
                "blocked_until": ["manual-gate"],
            },
        ],
        "ownership": {},
        "traceability": {
            "required_code_roots": [],
            "required_test_roots": [],
        },
    }
    monkeypatch.setattr(requirement_governance, "load_policy", lambda _repo_root: policy)

    failures = evaluate_requirement_governance(
        repo_root,
        [],
        client=client,
        requirement_uid="GOV-918",
    )

    assert [failure.rule_id for failure in failures] == ["requirement-order-blocked"]
    assert "explicitly released" in failures[0].message


@pytest.mark.parametrize(
    ("path", "expected_rules"),
    [
        ("contracts/profiles/backend/observability-evidence.json", []),
        ("contracts/fixtures/experiment-core/experiment-run-v1/valid/augmentation-classifications.json", []),
        ("contracts/fixtures/sdl/sdl-yaml-v1/valid/observability-native-no-demand.yaml", []),
        ("contracts/profiles/backend/provisioning-only.json", ["requirement-ownership-mismatch"]),
        ("contracts/schemas/experiment-core/experiment-run-v1.json", ["requirement-ownership-mismatch"]),
    ],
)
def test_observability_conformance_policy_bounds_artifact_ownership(
    tmp_path: Path, path: str, expected_rules: list[str]
) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = FakeClient(
        requirements={"ASR-525": {"id": "req-asr-525", "uid": "ASR-525", "status": "ACTIVE"}},
        traceability={},
    )
    failures = evaluate_requirement_governance(repo_root, [path], client=client, requirement_uid="ASR-525")
    assert [failure.rule_id for failure in failures] == expected_rules


@pytest.mark.parametrize(
    ("path", "expected_rules"),
    [
        ("implementations/python/packages/raes_contracts/contracts/evidence_satisfaction.py", []),
        ("implementations/python/tests/test_exp_732_evidence_provenance.py", []),
        ("docs/requirements/EXP-732/requirement.md", []),
        ("contracts/profiles/backend/provisioning-only.json", ["requirement-ownership-mismatch"]),
        ("implementations/python/packages/raes_unowned/driver.py", ["requirement-ownership-mismatch"]),
    ],
)
def test_evidence_provenance_policy_bounds_artifact_ownership(tmp_path: Path, path: str, expected_rules: list[str]):
    repo_root = setup_policy_repo(tmp_path)
    client = FakeClient(
        requirements={"EXP-732": {"id": "req-exp-732", "uid": "EXP-732", "status": "ACTIVE"}},
        traceability={
            "req-exp-732": [
                {"artifact_identifier": path, "artifact_type": "CODE_FILE", "link_type": "IMPLEMENTS"},
                {"artifact_identifier": path, "artifact_type": "TEST", "link_type": "TESTS"},
            ]
        },
    )
    failures = evaluate_requirement_governance(repo_root, [path], client=client, requirement_uid="EXP-732")
    assert [failure.rule_id for failure in failures] == expected_rules


@pytest.mark.parametrize(
    ("path", "expected_rules"),
    [
        ("docs/requirements/ACT-612/requirement.md", []),
        ("docs/requirements/SEM-209/requirement.md", []),
        ("contracts/schema-publication/entries/sdl-authoring-input-v1.json", []),
        ("contracts/profiles/backend/provisioning-only.json", ["requirement-ownership-mismatch"]),
        ("docs/research/unrelated.md", ["requirement-ownership-mismatch"]),
    ],
)
def test_participant_policy_tracks_local_requirements_and_publication_shards(
    tmp_path: Path, path: str, expected_rules: list[str]
) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = FakeClient(
        requirements={"ACT-612": {"id": "ACT-612", "uid": "ACT-612", "status": "ACTIVE"}},
        traceability={},
    )
    failures = evaluate_requirement_governance(repo_root, [path], client=client, requirement_uid="ACT-612")
    assert [failure.rule_id for failure in failures] == expected_rules


def test_unmapped_requirement_is_rejected(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    client.requirements["ASR-999"] = {"id": "req-asr-999", "uid": "ASR-999", "status": "ACTIVE"}

    failures = evaluate_requirement_governance(
        repo_root,
        [],
        client=client,
        requirement_uid="ASR-999",
    )

    assert [failure.rule_id for failure in failures] == ["requirement-policy-missing"]


def test_ownership_mismatch_is_reported(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_unowned" / "driver.py",
        "VALUE = 1\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        ["implementations/python/packages/raes_unowned/driver.py"],
        client=client,
        requirement_uid="GOV-918",
    )

    assert {failure.rule_id for failure in failures} == {
        "requirement-ownership-mismatch",
        "traceability-missing-implements",
    }


def test_missing_traceability_links_are_reported(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_processor" / "new_binding.py",
        "VALUE = 1\n",
    )
    write_text(
        repo_root / "implementations" / "python" / "tests" / "test_new_binding.py",
        "def test_value():\n    assert True\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        [
            "implementations/python/packages/raes_processor/new_binding.py",
            "implementations/python/tests/test_new_binding.py",
        ],
        client=client,
        requirement_uid="RUN-313",
    )

    assert {failure.rule_id for failure in failures} == {
        "traceability-missing-implements",
        "traceability-missing-tests",
    }


def test_requirement_governance_passes_for_allowed_paths_and_traceability(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_processor" / "bindings.py",
        "VALUE = 1\n",
    )
    write_text(
        repo_root / "implementations" / "python" / "tests" / "test_concept_authority.py",
        "def test_value():\n    assert True\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        [
            "implementations/python/packages/raes_processor/bindings.py",
            "implementations/python/tests/test_concept_authority.py",
        ],
        client=client,
        requirement_uid="GOV-918",
    )

    assert failures == []


def test_experiment_core_requirement_maps_allowed_contract_paths(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    client = make_client()
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_contracts" / "contracts.py",
        "VALUE = 1\n",
    )
    write_text(
        repo_root / "implementations" / "python" / "tests" / "test_runtime_contracts.py",
        "def test_value():\n    assert True\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        [
            "contracts/schema-publication-manifest.json",
            "contracts/schemas/backend-manifest/backend-manifest-v2.json",
            "contracts/schemas/experiment-core/experiment-task-v1.json",
            "docs/research/experiment-core/traceability-matrix-exp-701-705.md",
            "implementations/python/packages/raes_contracts/contracts.py",
            "implementations/python/tests/test_runtime_contracts.py",
            "specs/formal/experiment-core/README.md",
        ],
        client=client,
        requirement_uid="EXP-701",
    )

    assert failures == []


def test_requirement_governance_accepts_camel_case_traceability_payload(tmp_path: Path) -> None:
    repo_root = setup_policy_repo(tmp_path)
    requirements = {
        "GOV-918": {"id": "req-gov-918", "uid": "GOV-918", "status": "ACTIVE"},
    }
    client = FakeClient(
        requirements=requirements,
        traceability={
            "req-gov-918": [
                {
                    "artifactIdentifier": "implementations/python/packages/raes_contracts/contracts.py",
                    "artifactType": "CODE_FILE",
                    "linkType": "IMPLEMENTS",
                },
                {
                    "artifactIdentifier": "implementations/python/tests/test_requirement_governance.py",
                    "artifactType": "TEST",
                    "linkType": "TESTS",
                },
            ]
        },
    )
    write_text(
        repo_root / "implementations" / "python" / "packages" / "raes_contracts" / "contracts.py",
        "VALUE = 1\n",
    )
    write_text(
        repo_root / "implementations" / "python" / "tests" / "test_requirement_governance.py",
        "def test_value():\n    assert True\n",
    )

    failures = evaluate_requirement_governance(
        repo_root,
        [
            "implementations/python/packages/raes_contracts/contracts.py",
            "implementations/python/tests/test_requirement_governance.py",
        ],
        client=client,
        requirement_uid="GOV-918",
    )

    assert failures == []


class _StubResponse:
    def __init__(self, payload: bytes = b'{"id":"req-asr-535","uid":"ASR-535","status":"ACTIVE"}') -> None:
        self._payload = payload

    def __enter__(self) -> _StubResponse:
        return self

    def __exit__(self, *_args: object) -> None:
        return None

    def read(self) -> bytes:
        return self._payload


def test_resolve_timeout_seconds_defaults_and_env_override(monkeypatch) -> None:
    monkeypatch.delenv("GC_HTTP_TIMEOUT_SECONDS", raising=False)
    assert resolve_timeout_seconds() == 5.0

    monkeypatch.setenv("GC_HTTP_TIMEOUT_SECONDS", "12.5")
    assert resolve_timeout_seconds() == 12.5

    # A non-numeric or non-positive override falls back to the safe default
    # rather than disabling the timeout.
    monkeypatch.setenv("GC_HTTP_TIMEOUT_SECONDS", "not-a-number")
    assert resolve_timeout_seconds() == 5.0
    monkeypatch.setenv("GC_HTTP_TIMEOUT_SECONDS", "0")
    assert resolve_timeout_seconds() == 5.0


def test_ground_control_http_client_sends_bearer_auth(monkeypatch) -> None:
    captured: dict[str, str | None] = {}

    def fake_urlopen(request, *, timeout: float):
        captured["auth"] = request.get_header("Authorization")
        return _StubResponse()

    monkeypatch.setattr(requirement_governance, "urlopen", fake_urlopen)
    client = GroundControlHttpClient("http://ground-control.invalid", token="secret-token")

    assert client.get_requirement("project", "ASR-535") == {"id": "req-asr-535", "uid": "ASR-535", "status": "ACTIVE"}
    assert captured["auth"] == "Bearer secret-token"


def test_ground_control_http_client_omits_auth_without_token(monkeypatch) -> None:
    captured: dict[str, str | None] = {}

    def fake_urlopen(request, *, timeout: float):
        captured["auth"] = request.get_header("Authorization")
        return _StubResponse()

    monkeypatch.setattr(requirement_governance, "urlopen", fake_urlopen)

    GroundControlHttpClient("http://ground-control.invalid").get_requirement("project", "ASR-1")
    assert captured["auth"] is None


@pytest.mark.parametrize("code", (401, 403))
def test_auth_rejection_raises_auth_required(monkeypatch, code: int) -> None:
    def failing_urlopen(_request, *, timeout: float):
        raise HTTPError("http://ground-control.invalid", code, "auth", None, BytesIO(b"authentication_required"))

    monkeypatch.setattr(requirement_governance, "urlopen", failing_urlopen)
    client = GroundControlHttpClient("http://ground-control.invalid", token="token")

    with pytest.raises(GroundControlAuthRequired, match=str(code)):
        client.get_requirement("project", "ASR-1")


def test_non_auth_http_error_raises_unavailable(monkeypatch) -> None:
    def failing_urlopen(_request, *, timeout: float):
        raise HTTPError("http://ground-control.invalid", 503, "down", None, BytesIO(b"offline"))

    monkeypatch.setattr(requirement_governance, "urlopen", failing_urlopen)
    client = GroundControlHttpClient("http://ground-control.invalid")

    # A 503 is transport-unavailable, not an auth rejection.
    with pytest.raises(GroundControlUnavailable, match="^HTTP 503$"):
        client.get_requirement("project", "ASR-1")
    # The two conditions are disjoint: an unavailable error must not be
    # catchable as an auth-required error.
    assert not issubclass(GroundControlUnavailable, GroundControlAuthRequired)


def test_resolve_base_url_prefers_env_then_mcp(monkeypatch, tmp_path: Path) -> None:
    write_text(
        tmp_path / ".mcp.json",
        json.dumps({"mcpServers": {"ground-control": {"env": {"GC_BASE_URL": "http://from-mcp:8000"}}}}),
    )

    monkeypatch.setenv("GC_BASE_URL", "http://from-env:8000")
    assert resolve_base_url(tmp_path) == "http://from-env:8000"

    monkeypatch.delenv("GC_BASE_URL")
    assert resolve_base_url(tmp_path) == "http://from-mcp:8000"


def test_resolve_base_url_is_none_without_env_or_mcp(monkeypatch, tmp_path: Path) -> None:
    monkeypatch.delenv("GC_BASE_URL", raising=False)
    # No .mcp.json in tmp_path and no baked-in gc-dev default.
    assert resolve_base_url(tmp_path) is None


def test_resolve_token_prefers_env_then_mcp(monkeypatch, tmp_path: Path) -> None:
    write_text(
        tmp_path / ".mcp.json",
        json.dumps({"mcpServers": {"ground-control": {"env": {"GROUND_CONTROL_API_TOKEN": "mcp-token"}}}}),
    )

    monkeypatch.setenv("GROUND_CONTROL_API_TOKEN", "env-token")
    assert resolve_token(tmp_path) == "env-token"

    monkeypatch.delenv("GROUND_CONTROL_API_TOKEN")
    assert resolve_token(tmp_path) == "mcp-token"


def test_report_unevaluated_skips_by_default(capsys) -> None:
    exit_code = report_unevaluated(
        rule_id="ground-control-unavailable",
        message="connection refused",
        require_governance=False,
        as_json=False,
    )
    assert exit_code == 0
    err = capsys.readouterr().err
    assert "ground-control-unavailable" in err
    assert "skipping governance check" in err


def test_report_unevaluated_fails_when_governance_required(capsys) -> None:
    exit_code = report_unevaluated(
        rule_id="ground-control-unavailable",
        message="connection refused",
        require_governance=True,
        as_json=False,
    )
    assert exit_code == 1
    assert "failing" in capsys.readouterr().err


def test_report_unevaluated_json_status_separates_skip_from_pass(capsys) -> None:
    exit_code = report_unevaluated(
        rule_id="ground-control-auth-required",
        message="401: authentication_required",
        require_governance=False,
        as_json=True,
    )
    assert exit_code == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload == [
        {
            "rule_id": "ground-control-auth-required",
            "message": "401: authentication_required",
            "path": None,
            "status": "skipped-unavailable",
        }
    ]


def test_env_flag_parses_truthy_and_falsy_values(monkeypatch) -> None:
    for truthy in ("1", "true", "YES", "on"):
        monkeypatch.setenv("GC_REQUIRE_GOVERNANCE", truthy)
        assert _env_flag("GC_REQUIRE_GOVERNANCE")

    monkeypatch.setenv("GC_REQUIRE_GOVERNANCE", "0")
    assert not _env_flag("GC_REQUIRE_GOVERNANCE")
    monkeypatch.delenv("GC_REQUIRE_GOVERNANCE")
    assert not _env_flag("GC_REQUIRE_GOVERNANCE")


def test_report_missing_uid_text_and_json(capsys) -> None:
    assert report_missing_uid(False) == 1
    assert "requirement-context-missing" in capsys.readouterr().err

    assert report_missing_uid(True) == 1
    payload = json.loads(capsys.readouterr().out)
    assert payload[0]["rule_id"] == "requirement-context-missing"


def test_classify_ground_control_error_distinguishes_auth_from_unavailable() -> None:
    auth_rule, auth_message = classify_ground_control_error(GroundControlAuthRequired("401: nope"))
    assert auth_rule == "ground-control-auth-required"
    assert "401" in auth_message

    down_rule, down_message = classify_ground_control_error(GroundControlUnavailable("connection refused"))
    assert down_rule == "ground-control-unavailable"
    assert down_message == "connection refused"


def test_emit_failures_returns_zero_when_empty(capsys) -> None:
    assert emit_failures([], as_json=False) == 0
    assert capsys.readouterr().err == ""


def test_emit_failures_reports_and_returns_one(capsys) -> None:
    assert emit_failures([PolicyFailure("rule-x", "boom")], as_json=False) == 1
    assert "rule-x" in capsys.readouterr().err


def test_evaluate_against_ground_control_config_missing_skips_by_default(monkeypatch, capsys) -> None:
    monkeypatch.setattr("tools.check_requirement_governance.resolve_base_url", lambda _root: None)
    exit_code = evaluate_against_ground_control([], "GOV-918", require_governance=False, as_json=False)
    assert exit_code == 0
    assert "ground-control-config-missing" in capsys.readouterr().err


def test_evaluate_against_ground_control_config_missing_fails_when_required(monkeypatch, capsys) -> None:
    monkeypatch.setattr("tools.check_requirement_governance.resolve_base_url", lambda _root: None)
    exit_code = evaluate_against_ground_control([], "GOV-918", require_governance=True, as_json=False)
    assert exit_code == 1
    assert "ground-control-config-missing" in capsys.readouterr().err


def test_main_reports_a_malformed_governance_input_as_a_message(monkeypatch, capsys) -> None:
    from raes_contracts.errors import InvalidInputError
    from tools import check_requirement_governance as gate

    def malformed(*_args, **_kwargs):
        raise InvalidInputError("policy exception expires_at must be an ISO date")

    monkeypatch.setattr(gate.sys, "argv", ["check_requirement_governance.py", "docs/requirements/x.md"])
    monkeypatch.setattr(gate, "resolve_requirement_context", lambda *_args: ("ASR-1", None))
    monkeypatch.setattr(gate, "_evaluate_legacy_context", malformed)

    assert gate.main() == 1
    assert "requirement-governance: policy exception expires_at must be an ISO date" in capsys.readouterr().err
