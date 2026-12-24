"""Standard-library authority transport boundary tests."""

import ssl

import pytest
from raes_runtime.operation_remote_authority import HttpAuthorityTransport


def test_verified_tls_and_request_compatibility(monkeypatch):
    seen = {}

    class Response:
        def close(self):
            pass

        status = 200

        def getheader(self, name, default=None):
            return default

        done = False

        def read1(self, size):
            if self.done:
                return b""
            self.done = True
            return b'"progress"'

    class Connection:
        sock = None

        def __init__(self, host, port, *, timeout, context):
            seen.update(host=host, timeout=timeout, context=context)

        def connect(self):
            pass

        def request(self, method, path, body, headers):
            seen.update(method=method, path=path, body=body, headers=headers)

        def getresponse(self):
            return Response()

        def close(self):
            seen["closed"] = True

    monkeypatch.setattr("http.client.HTTPSConnection", Connection)
    transport = HttpAuthorityTransport()
    assert transport.request(
        "POST",
        "https://example.test/base/progress",
        headers={"Authorization": "Bearer token"},
        body=b"{}",
        timeout=1,
        max_response_bytes=100,
    ) == (200, b'"progress"')
    assert seen["context"].verify_mode == ssl.CERT_REQUIRED
    assert seen["context"].check_hostname
    assert seen["path"] == "/base/progress"
    assert seen["closed"]
    transport.close()


def test_loopback_requires_explicit_opt_in():
    transport = HttpAuthorityTransport()
    with pytest.raises(Exception, match="HTTPS"):
        transport.request("POST", "http://127.0.0.1:9/", headers={}, body=b"", timeout=0.01, max_response_bytes=10)
    transport.close()


def fake_connection(monkeypatch, *, status=200, encoding="identity", chunks=(b"{}",), fail=False):
    created = []

    class Response:
        def __init__(self):
            self.status = status
            self.chunks = iter(chunks)
            self.closed = False

        def close(self):
            self.closed = True

        def getheader(self, name, default=None):
            return encoding if name == "content-encoding" else default

        def read1(self, size):
            return next(self.chunks, b"")

    class Connection:
        sock = None
        closed = False

        def __init__(self, *args, **kwargs):
            created.append(self)

        def connect(self):
            pass

        def request(self, *args, **kwargs):
            if fail:
                raise OSError("private-credential")

        def getresponse(self):
            self.response = Response()
            return self.response

        def close(self):
            self.closed = True

    monkeypatch.setattr("http.client.HTTPSConnection", Connection)
    return created


@pytest.mark.parametrize("status", [301, 302, 307, 308, 401, 500])
def test_refuses_redirects_and_errors_and_releases_slots(monkeypatch, status):
    created = fake_connection(monkeypatch, status=status)
    transport = HttpAuthorityTransport()
    for _ in range(3):
        with pytest.raises(Exception, match="refused or unavailable"):
            transport.request("GET", "https://example.test/", headers={}, body=b"", timeout=0.1, max_response_bytes=10)
    assert len(created) == 3
    assert all(connection.closed for connection in created)
    transport.close()


@pytest.mark.parametrize(
    "encoding,chunks,message", [("gzip", (b"{}",), "encoding"), ("identity", (b"12345", b"678901"), "bound")]
)
def test_encoding_and_byte_bounds(monkeypatch, encoding, chunks, message):
    created = fake_connection(monkeypatch, encoding=encoding, chunks=chunks)
    transport = HttpAuthorityTransport()
    with pytest.raises(Exception, match=message):
        transport.request("GET", "https://example.test/", headers={}, body=b"", timeout=0.1, max_response_bytes=10)
    assert created[0].closed
    assert created[0].response.closed
    transport.close()


def test_closed_transport_refuses_calls(monkeypatch):
    created = fake_connection(monkeypatch)
    transport = HttpAuthorityTransport()
    transport.close()
    with pytest.raises(Exception, match="closed"):
        transport.request("GET", "https://example.test/", headers={}, body=b"", timeout=0.1, max_response_bytes=10)
    assert created[0].closed


def test_two_connection_limit_and_deadline(monkeypatch):
    import concurrent.futures
    import threading

    entered = threading.Barrier(3)
    release = threading.Event()
    created = fake_connection(monkeypatch)
    original = __import__("http.client", fromlist=["HTTPSConnection"]).HTTPSConnection.request

    def block(self, *args, **kwargs):
        entered.wait(timeout=5.0)
        assert release.wait(timeout=5.0)
        return original(self, *args, **kwargs)

    monkeypatch.setattr("http.client.HTTPSConnection.request", block)
    transport = HttpAuthorityTransport()

    def call(timeout=5.0):
        return transport.request(
            "GET", "https://example.test/", headers={}, body=b"", timeout=timeout, max_response_bytes=10
        )

    with concurrent.futures.ThreadPoolExecutor(2) as pool:
        pending = [pool.submit(call) for _ in range(2)]
        try:
            entered.wait(timeout=5.0)
            with pytest.raises(Exception, match="deadline"):
                call(timeout=0.1)
            assert len(created) == 2
        finally:
            release.set()
        for future in pending:
            assert future.result(timeout=5.0) == (200, b"{}")
    assert all(connection.closed for connection in created)
    transport.close()


def test_deadline_interrupts_waiting_for_headers(monkeypatch):
    import threading
    import time

    from raes_contracts.errors import OperationalError

    interrupted = threading.Event()
    waiting_for_headers = threading.Event()

    class Socket:
        def shutdown(self, how):
            interrupted.set()

        def settimeout(self, value):
            pass

    closed = threading.Event()

    class Connection:
        sock = Socket()

        def __init__(self, *args, **kwargs):
            pass

        def connect(self):
            pass

        def request(self, *args, **kwargs):
            pass

        def getresponse(self):
            waiting_for_headers.set()
            assert interrupted.wait(timeout=2.0), "request deadline did not interrupt headers"
            raise TimeoutError("credential-marker")

        def close(self):
            closed.set()

    monkeypatch.setattr("http.client.HTTPSConnection", Connection)
    transport = HttpAuthorityTransport()
    started = time.monotonic()
    with pytest.raises(
        OperationalError,
        match="worker authority (?:response could not be established|(?:connection|request) deadline exceeded)",
    ) as raised:
        transport.request("POST", "https://example.test/", headers={}, body=b"", timeout=0.2, max_response_bytes=10)
    assert time.monotonic() - started < 2.0
    assert waiting_for_headers.is_set()
    assert interrupted.wait(timeout=2.0)
    assert closed.wait(timeout=2.0)
    assert "credential-marker" not in str(raised.value)
    transport.close()


def test_remote_request_format_and_close(monkeypatch):
    import json

    from pydantic import SecretStr
    from raes_runtime.control_plane_security import ControlPlaneIdentity, ControlPlaneRole
    from raes_runtime.operation_remote_authority import RemoteAuthorityConfiguration, RemoteOperationAuthority

    class Executor:
        def __init__(self, **kwargs):
            pass

        def call(self, lane, invoke, **kwargs):
            return invoke()

        def drain(self, **kwargs):
            return True

        def close(self, **kwargs):
            return True

    class Transport:
        closed = False

        def connect(self):
            pass

        def request(self, method, url, **kwargs):
            self.sent = (method, url, kwargs)
            return 200, b'"progress"'

        def close(self):
            self.closed = True

    monkeypatch.setattr("raes_runtime.operation_remote_authority.LocalExecutionAdapter", Executor)
    transport = Transport()
    authority = RemoteOperationAuthority(
        RemoteAuthorityConfiguration(
            base_url="https://example.test/base/",
            identity=ControlPlaneIdentity(
                identity="worker", roles=frozenset({ControlPlaneRole.BACKEND}), target_name="stub"
            ),
            bearer_token=SecretStr("credential-marker"),
        ),
        transport=transport,
    )
    try:
        assert authority._rpc("GET", "operations/a%2Fb/invocation") == "progress"
        method, url, kwargs = transport.sent
        assert method == "GET"
        assert url == "https://example.test/base/operations/a%2Fb/invocation"
        assert kwargs["body"] == b""
        assert kwargs["headers"] == {"Authorization": "Bearer credential-marker"}
        assert kwargs["timeout"] == 2
        assert kwargs["max_response_bytes"] == 1_000_000
        assert authority._rpc("POST", "runtime/progress", {"field": 42}) == "progress"
        assert json.loads(transport.sent[2]["body"]) == {"field": 42}
    finally:
        assert authority.close()
    assert transport.closed


def test_connection_establishment_past_deadline_sends_no_request_bytes(monkeypatch):
    from raes_contracts.errors import OperationalError
    from raes_runtime import operation_remote_authority as remote

    clock = [10.0]
    transmitted = bytearray()
    created = []

    class Connection:
        sock = None
        closed = False

        def __init__(self, *args, **kwargs):
            created.append(self)

        def connect(self):
            assert 0 < self.timeout <= 0.1
            clock[0] += 1  # Establishment completes after the caller's budget.

        def request(self, *args, **kwargs):
            transmitted.extend(b"POST /state HTTP/1.1\r\n")

        def close(self):
            self.closed = True

    monkeypatch.setattr(remote.time, "monotonic", lambda: clock[0])
    monkeypatch.setattr(remote.http.client, "HTTPSConnection", Connection)
    transport = HttpAuthorityTransport()
    try:
        with pytest.raises(OperationalError, match="deadline"):
            transport.request(
                "POST", "https://example.test/state", headers={}, body=b"{}", timeout=0.1, max_response_bytes=10
            )
        assert transmitted == b""
        assert created[0].closed
    finally:
        transport.close()
