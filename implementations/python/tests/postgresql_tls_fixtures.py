"""Disposable TLS identities and a TLS PostgreSQL server for the ledger driver tests.

The identities exist only for one test run. They protect no production data.
"""

from __future__ import annotations

import hashlib
import json
import subprocess
import time
from collections.abc import Iterator
from contextlib import contextmanager
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from pathlib import Path
from uuid import uuid4

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID

_REPO_ROOT = Path(__file__).resolve().parents[3]
_ARTIFACT_LOCK = _REPO_ROOT / "implementations" / "tooling" / "artifacts.lock.json"
# The certificate-authenticated role, and the role that needs a password and a client certificate.
CERTIFICATE_ROLE = "rae_tls"
PASSWORD_ROLE = "rae_tls_password"
TEST_PASSWORD = "tls-integration-only"
DATABASE = "rae_tls"
_AUTHORITY = "raes ledger test CA"


@dataclass(frozen=True)
class TLSIdentities:
    """Paths of one disposable CA, server, and client identity set."""

    directory: Path

    def path(self, name: str) -> Path:
        return self.directory / name


def _name(common_name: str) -> x509.Name:
    return x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, common_name)])


def _builder(subject: str, issuer: x509.Name, key: ec.EllipticCurvePrivateKey, signer: ec.EllipticCurvePrivateKey):
    now = datetime.now(UTC)
    return (
        x509.CertificateBuilder()
        .subject_name(_name(subject))
        .issuer_name(issuer)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - timedelta(minutes=5))
        .not_valid_after(now + timedelta(days=1))
        .add_extension(x509.SubjectKeyIdentifier.from_public_key(key.public_key()), critical=False)
        .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(signer.public_key()), critical=False)
    )


def _authority(common_name: str) -> tuple[ec.EllipticCurvePrivateKey, x509.Certificate]:
    key = ec.generate_private_key(ec.SECP256R1())
    certificate = (
        _builder(common_name, _name(common_name), key, key)
        .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
        .add_extension(
            x509.KeyUsage(False, False, False, False, False, True, True, False, False),
            critical=True,
        )
        .sign(key, hashes.SHA256())
    )
    return key, certificate


def _leaf(
    common_name: str,
    authority: tuple[ec.EllipticCurvePrivateKey, x509.Certificate],
    usage: x509.ObjectIdentifier,
    names: list[x509.GeneralName] | None = None,
) -> tuple[ec.EllipticCurvePrivateKey, x509.Certificate]:
    key = ec.generate_private_key(ec.SECP256R1())
    builder = (
        _builder(common_name, authority[1].subject, key, authority[0])
        .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
        .add_extension(x509.ExtendedKeyUsage([usage]), critical=False)
    )
    if names:
        builder = builder.add_extension(x509.SubjectAlternativeName(names), critical=False)
    return key, builder.sign(authority[0], hashes.SHA256())


def _write(directory: Path, stem: str, key, certificate: x509.Certificate, *, password: bytes | None = None) -> None:
    (directory / f"{stem}.crt").write_bytes(certificate.public_bytes(serialization.Encoding.PEM))
    if key is None:
        return
    encryption = (
        serialization.BestAvailableEncryption(password) if password is not None else serialization.NoEncryption()
    )
    key_path = directory / f"{stem}.key"
    key_path.write_bytes(key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, encryption))
    key_path.chmod(0o600)


def _revocation_list(
    authority: tuple[ec.EllipticCurvePrivateKey, x509.Certificate], revoked: list[x509.Certificate]
) -> bytes:
    now = datetime.now(UTC)
    builder = (
        x509.CertificateRevocationListBuilder()
        .issuer_name(authority[1].subject)
        .last_update(now - timedelta(minutes=5))
        .next_update(now + timedelta(days=1))
        .add_extension(x509.AuthorityKeyIdentifier.from_issuer_public_key(authority[0].public_key()), critical=False)
        .add_extension(x509.CRLNumber(1), critical=False)
    )
    for certificate in revoked:
        builder = builder.add_revoked_certificate(
            x509.RevokedCertificateBuilder()
            .serial_number(certificate.serial_number)
            .revocation_date(now - timedelta(minutes=1))
            .build()
        )
    return builder.sign(authority[0], hashes.SHA256()).public_bytes(serialization.Encoding.PEM)


def _subject_hash(common_name: str) -> str:
    """Return OpenSSL's subject hash of a single common-name subject, as a hashed directory names it.

    OpenSSL hashes the DER of the name's relative distinguished names, with each
    value as a lowercase UTF8String with collapsed spaces, and keeps four
    little-endian bytes of the SHA-1 digest.
    """

    value = " ".join(common_name.lower().split()).encode("ascii")
    attribute = b"\x06\x03\x55\x04\x03" + b"\x0c" + bytes([len(value)]) + value
    sequence = b"\x30" + bytes([len(attribute)]) + attribute
    relative_name = b"\x31" + bytes([len(sequence)]) + sequence
    if len(relative_name) > 127:
        raise ValueError("test subject names stay short")
    return f"{int.from_bytes(hashlib.sha1(relative_name, usedforsecurity=False).digest()[:4], 'little'):08x}"


def create_identities(directory: Path) -> TLSIdentities:
    """Write a CA, a foreign CA, a `localhost` server, and client identities into ``directory``.

    ``client`` and ``protected-client`` (key password ``TEST_PASSWORD``) have the
    certificate-role name. ``password-client`` has the password-role name.
    ``foreign-client`` has the certificate-role name but chains to the foreign CA.
    ``ca.crl`` and the hashed ``ca-crls`` directory revoke nothing.
    ``revoked.crl`` and ``revoked-crls`` revoke the server certificate.
    """

    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    authority = _authority(_AUTHORITY)
    foreign = _authority("raes foreign test CA")
    _write(directory, "ca", None, authority[1])
    _write(directory, "foreign-ca", None, foreign[1])
    server = _leaf("localhost", authority, ExtendedKeyUsageOID.SERVER_AUTH, [x509.DNSName("localhost")])
    _write(directory, "server", *server)
    client = _leaf(CERTIFICATE_ROLE, authority, ExtendedKeyUsageOID.CLIENT_AUTH)
    _write(directory, "client", *client)
    _write(directory, "protected-client", *client, password=TEST_PASSWORD.encode())
    _write(directory, "password-client", *_leaf(PASSWORD_ROLE, authority, ExtendedKeyUsageOID.CLIENT_AUTH))
    _write(directory, "foreign-client", *_leaf(CERTIFICATE_ROLE, foreign, ExtendedKeyUsageOID.CLIENT_AUTH))
    issuer_hash = _subject_hash(_AUTHORITY)
    for stem, revoked in (("ca", []), ("revoked", [server[1]])):
        crl = _revocation_list(authority, revoked)
        (directory / f"{stem}.crl").write_bytes(crl)
        (directory / f"{stem}-crls").mkdir(mode=0o700)
        (directory / f"{stem}-crls" / f"{issuer_hash}.r0").write_bytes(crl)
    # The server accepts only TLS. Each role needs a verified client certificate.
    (directory / "pg_hba.conf").write_text(
        "local all all trust\n"
        f"hostssl all {CERTIFICATE_ROLE} all cert\n"
        f"hostssl all {PASSWORD_ROLE} all scram-sha-256 clientcert=verify-full\n"
        "hostnossl all all all reject\n",
        encoding="utf-8",
    )
    (directory / "init.sql").write_text(
        f"CREATE ROLE {CERTIFICATE_ROLE} LOGIN;\n"
        f"CREATE ROLE {PASSWORD_ROLE} LOGIN PASSWORD '{TEST_PASSWORD}';\n"
        f"CREATE DATABASE {DATABASE} OWNER {CERTIFICATE_ROLE};\n"
        f"GRANT ALL ON DATABASE {DATABASE} TO {PASSWORD_ROLE};\n",
        encoding="utf-8",
    )
    return TLSIdentities(directory)


def postgresql_test_image() -> str:
    """Return the pinned PostgreSQL test image for this host from the artifact lock."""

    document = json.loads(_ARTIFACT_LOCK.read_text(encoding="utf-8"))
    artifact = next(item for item in document["artifacts"] if item["artifact_id"] == "postgresql-runtime-test")
    platform = next(item for item in artifact["platforms"] if item["platform_id"] == "linux-x86_64")
    return f"{artifact['source']['asset']}@sha256:{platform['raw_manifest'][0]['sha256']}"


_SERVER_SCRIPT = (
    "set -eu; install -d -o postgres -m 700 /var/lib/postgresql/tls; "
    "install -o postgres -m 600 /raes-tls/server.crt /raes-tls/server.key /raes-tls/ca.crt "
    "/raes-tls/pg_hba.conf /var/lib/postgresql/tls/; "
    "cp /raes-tls/init.sql /docker-entrypoint-initdb.d/raes-tls.sql; "
    "exec docker-entrypoint.sh postgres -c ssl=on "
    "-c ssl_cert_file=/var/lib/postgresql/tls/server.crt -c ssl_key_file=/var/lib/postgresql/tls/server.key "
    "-c ssl_ca_file=/var/lib/postgresql/tls/ca.crt -c hba_file=/var/lib/postgresql/tls/pg_hba.conf"
)


def _docker(*arguments: str) -> str:
    return subprocess.run(["docker", *arguments], check=True, capture_output=True, text=True).stdout.strip()


@contextmanager
def tls_postgresql_server(identities: TLSIdentities) -> Iterator[int]:
    """Run a loopback-only TLS PostgreSQL server and yield its port."""

    # The container root reads the owner-only identity directory through a read-only mount.
    name = f"raes-ledger-tls-{uuid4().hex[:12]}"
    _docker(
        "run",
        "--detach",
        "--rm",
        "--name",
        name,
        "--publish",
        "127.0.0.1::5432",
        "--env",
        f"POSTGRES_PASSWORD={uuid4().hex}",
        "--volume",
        f"{identities.directory}:/raes-tls:ro",
        "--entrypoint",
        "bash",
        postgresql_test_image(),
        "-c",
        _SERVER_SCRIPT,
    )
    try:
        port = int(_docker("port", name, "5432/tcp").splitlines()[0].rsplit(":", 1)[1])
        _await_server(name)
        yield port
    finally:
        subprocess.run(["docker", "rm", "--force", name], check=False, capture_output=True)


def _await_server(name: str) -> None:
    deadline = time.monotonic() + 90
    while time.monotonic() < deadline:
        # The entrypoint restarts the server after initialization. Probe only the final server.
        logs = subprocess.run(["docker", "logs", name], check=False, capture_output=True, text=True)
        if "PostgreSQL init process complete" in logs.stdout + logs.stderr:
            probe = subprocess.run(
                ["docker", "exec", name, "psql", "-U", "postgres", "-d", DATABASE, "-tAc", "SHOW ssl"],
                check=False,
                capture_output=True,
                text=True,
            )
            if probe.returncode == 0 and probe.stdout.strip() == "on":
                return
        time.sleep(0.5)
    raise TimeoutError("TLS PostgreSQL test server did not start")
