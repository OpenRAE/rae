"""Maintained curl qualification against a local HTTPS server (issues #1217 and #1220).

The bootstrap qualification workflow runs this whole module with ``-m integration``
on each supported platform. Keep every real-curl test and its helpers here, so the
trigger guard can account for the module and all of its imports.
"""

from __future__ import annotations

import datetime as dt
import ipaddress
import socket
import ssl
import threading
import time
from dataclasses import replace
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import pytest
from tools import bootstrap_profile
from tools import maintained_client_acquisition as client


class _CurlFixture(BaseHTTPRequestHandler):
    retries: dict[str, int] = {}

    def log_message(self, _format: str, *_args: object) -> None:
        return

    def do_GET(self) -> None:  # noqa: N802
        if self.path in {"/retry429", "/retry503"} and type(self).retries.get(self.path, 0) == 0:
            type(self).retries[self.path] = 1
            self.send_response(429 if self.path == "/retry429" else 503)
            self.end_headers()
            return
        if self.path == "/disconnect":
            self.send_response(200)
            self.send_header("Content-Length", "1024")
            self.end_headers()
            self.wfile.write(b"partial")
            self.connection.shutdown(socket.SHUT_RDWR)
            self.connection.close()
            return
        if self.path == "/slow":
            time.sleep(2)
        if self.path == "/trickle":
            self.send_response(200)
            self.end_headers()
            try:
                for _ in range(40):
                    self.wfile.write(b"x")
                    self.wfile.flush()
                    time.sleep(0.25)
            except BrokenPipeError, ConnectionResetError:
                pass
            return
        if self.path == "/redirect":
            self.send_response(302)
            self.send_header("Location", f"https://127.0.0.1:{self.server.server_port}/small")
            self.end_headers()
            return
        self.send_response(200)
        self.end_headers()
        try:
            self.wfile.write(b"ok" if self.path in {"/small", "/retry429", "/retry503"} else b"x" * 4096)
        except BrokenPipeError, ConnectionResetError:
            return


def _https_fixture(tmp_path: Path) -> tuple[ThreadingHTTPServer, Path]:
    # Only the opt-in real-curl TLS fixtures need certificate generation.
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import rsa
    from cryptography.x509.oid import NameOID

    curl_version = bootstrap_profile.observe_executable(
        "curl-unknown-length-max-filesize",
        Path("/usr/bin/curl"),
        ("--version",),
        minimum_version=(8, 4, 0),
    )
    if curl_version["outcome"] != "passed":
        pytest.skip("real curl qualification requires curl 8.4.0 or newer")
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    now = dt.datetime.now(dt.UTC)
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "RAES curl qualification fixture")])
    cert = (
        x509.CertificateBuilder()
        .subject_name(name)
        .issuer_name(name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - dt.timedelta(minutes=1))
        .not_valid_after(now + dt.timedelta(minutes=10))
        .add_extension(x509.SubjectAlternativeName([x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]), critical=False)
        .sign(key, hashes.SHA256())
    )
    cert_path = tmp_path / "ca.pem"
    key_path = tmp_path / "server-key.pem"
    cert_path.write_bytes(cert.public_bytes(serialization.Encoding.PEM))
    key_path.write_bytes(
        key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption())
    )
    server = ThreadingHTTPServer(("127.0.0.1", 0), _CurlFixture)
    server.daemon_threads = True
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_cert_chain(cert_path, key_path)
    # Offer HTTP/2 first, as most download hosts do (#1475). http.server speaks only HTTP/1.x, so a client that
    # accepted h2 would fail every transfer here.
    context.set_alpn_protocols(["h2", "http/1.1"])
    server.socket = context.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server, cert_path


@pytest.mark.parametrize(("path", "status"), [("/retry429", 429), ("/retry503", 503)])
@pytest.mark.integration
def test_real_curl_enforces_unknown_length_limit_and_native_retry(
    monkeypatch: pytest.MonkeyPatch,
    tmp_path: Path,
    path: str,
    status: int,
) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    try:
        oversize = bootstrap_profile.run_curl_qualification(
            Path("/usr/bin/curl"),
            f"https://127.0.0.1:{server.server_port}/oversize",
            tmp_path / "oversize",
            ca_cert=ca_cert,
            max_bytes=1024,
        )
        assert oversize == {"outcome": "passed", "reason_code": "curl-size-limit-enforced"}
        monkeypatch.setattr(_CurlFixture, "retries", {})
        retry = bootstrap_profile.run_curl_qualification(
            Path("/usr/bin/curl"),
            f"https://127.0.0.1:{server.server_port}{path}",
            tmp_path / "retry",
            ca_cert=ca_cert,
            max_bytes=1024,
        )
        assert retry == {"outcome": "passed", "reason_code": "curl-transfer-qualified"}
        assert _CurlFixture.retries[path] == 1, status
    finally:
        server.shutdown()


@pytest.mark.integration
def test_real_curl_keeps_tls_and_https_redirect_enforcement(tmp_path: Path) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    try:
        redirected = bootstrap_profile.run_curl_qualification(
            Path("/usr/bin/curl"),
            f"https://127.0.0.1:{server.server_port}/redirect",
            tmp_path / "redirect",
            ca_cert=ca_cert,
            max_bytes=1024,
        )
        assert redirected == {"outcome": "passed", "reason_code": "curl-transfer-qualified"}
        rejected = bootstrap_profile.run_curl_qualification(
            Path("/usr/bin/curl"),
            f"https://127.0.0.1:{server.server_port}/small",
            tmp_path / "tls-rejected",
            ca_cert=tmp_path / "wrong-ca.pem",
            max_bytes=1024,
        )
        assert rejected == {"outcome": "failed", "reason_code": "curl-tls-rejected"}
    finally:
        server.shutdown()


@pytest.mark.parametrize(
    ("path", "expected"),
    [
        ("/disconnect", {"outcome": "failed", "reason_code": "curl-transfer-failed"}),
        ("/slow", {"outcome": "failed", "reason_code": "curl-transfer-deadline"}),
    ],
)
@pytest.mark.integration
def test_real_curl_fails_closed_on_disconnect_and_total_deadline(
    tmp_path: Path,
    path: str,
    expected: dict[str, str],
) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    try:
        result = bootstrap_profile.run_curl_qualification(
            Path("/usr/bin/curl"),
            f"https://127.0.0.1:{server.server_port}{path}",
            tmp_path / "transfer",
            ca_cert=ca_cert,
            max_bytes=1024,
            max_time_seconds=1,
        )
        assert result == expected
    finally:
        server.shutdown()


def _large_object_transfer(
    server_port: int,
    path: str,
    output: Path,
    *,
    ca_cert: Path,
    budget: client.TransferBudget = client.LARGE_OBJECT_TRANSFER_BUDGET,
    max_time_seconds: int | None = None,
) -> dict[str, str]:
    return client.run_curl_transfer(
        client.SYSTEM_CURL,
        f"https://127.0.0.1:{server_port}{path}",
        output,
        ca_cert=ca_cert,
        max_bytes=1024,
        max_time_seconds=max_time_seconds,
        budget=budget,
    )


@pytest.mark.integration
def test_real_curl_large_object_budget_keeps_size_redirect_tls_and_disconnect_enforcement(tmp_path: Path) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    port = server.server_port
    try:
        assert _large_object_transfer(port, "/oversize", tmp_path / "oversize", ca_cert=ca_cert) == {
            "outcome": "failed",
            "reason_code": "curl-size-limit-enforced",
        }
        assert not (tmp_path / "oversize").exists()
        assert _large_object_transfer(port, "/redirect", tmp_path / "redirect", ca_cert=ca_cert) == {
            "outcome": "passed",
            "reason_code": "curl-transfer-qualified",
        }
        assert _large_object_transfer(port, "/small", tmp_path / "tls", ca_cert=tmp_path / "wrong-ca.pem") == {
            "outcome": "failed",
            "reason_code": "curl-tls-rejected",
        }
        assert _large_object_transfer(port, "/disconnect", tmp_path / "disconnect", ca_cert=ca_cert) == {
            "outcome": "failed",
            "reason_code": "curl-transfer-failed",
        }
    finally:
        server.shutdown()


@pytest.mark.integration
def test_real_curl_large_object_budget_uses_native_bounded_retry(
    monkeypatch: pytest.MonkeyPatch,
    tmp_path: Path,
) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    monkeypatch.setattr(_CurlFixture, "retries", {})
    try:
        result = _large_object_transfer(server.server_port, "/retry503", tmp_path / "retry", ca_cert=ca_cert)
    finally:
        server.shutdown()

    assert result == {"outcome": "passed", "reason_code": "curl-transfer-qualified"}
    assert _CurlFixture.retries["/retry503"] == 1


@pytest.mark.integration
def test_real_curl_large_object_budget_aborts_stalled_and_overdue_transfers(tmp_path: Path) -> None:
    server, ca_cert = _https_fixture(tmp_path)
    stalled_budget = replace(
        client.LARGE_OBJECT_TRANSFER_BUDGET,
        low_speed_bytes_per_second=1024 * 1024,
        low_speed_seconds=1,
        retries=0,
    )
    try:
        began = time.monotonic()
        stalled = _large_object_transfer(
            server.server_port,
            "/trickle",
            tmp_path / "stalled",
            ca_cert=ca_cert,
            budget=stalled_budget,
            max_time_seconds=30,
        )
        stalled_seconds = time.monotonic() - began
        overdue = _large_object_transfer(
            server.server_port,
            "/slow",
            tmp_path / "overdue",
            ca_cert=ca_cert,
            max_time_seconds=1,
        )
    finally:
        server.shutdown()

    assert stalled == {"outcome": "failed", "reason_code": "curl-transfer-deadline"}
    assert stalled_seconds < 15
    assert overdue == {"outcome": "failed", "reason_code": "curl-transfer-deadline"}
