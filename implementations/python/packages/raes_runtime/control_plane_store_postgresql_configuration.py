"""Host-owned connection settings of the PostgreSQL ledger."""

from __future__ import annotations

import re
from dataclasses import dataclass
from pathlib import Path

from pydantic import SecretStr

from .operation_execution_adapter import require_budget_ms

_IDENTIFIER = re.compile(r"[A-Za-z][A-Za-z0-9_.-]{0,62}\Z")
_NAMESPACE = re.compile(r"[a-z][a-z0-9_]{0,62}\Z")
TLS_MODES = frozenset({"verify-full", "verify-ca", "require", "disable"})
DEFAULT_TLS_MIN_VERSION = "TLSv1.2"
TLS_MIN_VERSIONS = frozenset({DEFAULT_TLS_MIN_VERSION, "TLSv1.3"})


@dataclass(frozen=True, kw_only=True)
class PostgreSQLStoreConfiguration:
    """Endpoint, role, credentials, TLS policy, deadlines, and optional ledger namespace.

    ``sslrootcert`` selects the trust anchors; without it, verification uses the
    system trust store. ``sslcert`` and ``sslkey`` give the client certificate.
    ``sslpassword`` decrypts a protected client key. ``sslcrl`` and
    ``sslcrldir`` give certificate revocation lists; they need server
    certificate verification. ``ssl_min_protocol_version`` is ``TLSv1.2`` or
    ``TLSv1.3``.
    """

    host: str
    database: str
    user: str
    password: SecretStr | None = None
    port: int = 5432
    sslmode: str = "verify-full"
    sslrootcert: Path | None = None
    sslcert: Path | None = None
    sslkey: Path | None = None
    sslpassword: SecretStr | None = None
    sslcrl: Path | None = None
    sslcrldir: Path | None = None
    ssl_min_protocol_version: str = DEFAULT_TLS_MIN_VERSION
    connect_timeout_ms: int = 2000
    statement_timeout_ms: int = 2000
    lock_timeout_ms: int = 1000
    namespace: str | None = None

    def __post_init__(self) -> None:
        self._require_namespace()
        if (
            not isinstance(self.host, str)
            or not self.host
            or len(self.host) > 255
            or any(c.isspace() or ord(c) < 32 for c in self.host)
        ):
            raise ValueError("PostgreSQL host is invalid")
        self._require_connection_configuration()
        self._require_tls_selection()
        self._require_tls_files()

    def _require_namespace(self) -> None:
        if self.namespace is not None and (
            not isinstance(self.namespace, str)
            or not _NAMESPACE.fullmatch(self.namespace)
            or self.namespace in {"public", "information_schema"}
            or self.namespace.startswith("pg_")
        ):
            raise ValueError("PostgreSQL namespace must be a bounded non-system lowercase identifier")

    def _require_connection_configuration(self) -> None:
        if any(not isinstance(value, str) or not _IDENTIFIER.fullmatch(value) for value in (self.database, self.user)):
            raise ValueError("PostgreSQL database and role must be bounded identifiers")
        if type(self.port) is not int or not 1 <= self.port <= 65535:
            raise ValueError("PostgreSQL port is invalid")
        for secret in (self.password, self.sslpassword):
            if secret is not None and not isinstance(secret, SecretStr):
                raise TypeError("PostgreSQL password requires an explicit secret value")
        for value in (self.connect_timeout_ms, self.statement_timeout_ms, self.lock_timeout_ms):
            require_budget_ms(value)

    def _require_tls_selection(self) -> None:
        if self.sslmode not in TLS_MODES:
            raise ValueError("PostgreSQL TLS selection is invalid")
        if self.ssl_min_protocol_version not in TLS_MIN_VERSIONS:
            raise ValueError("PostgreSQL minimum TLS version is invalid")

    def _require_tls_files(self) -> None:
        files = (self.sslrootcert, self.sslcert, self.sslkey, self.sslcrl, self.sslcrldir)
        if any(value is not None and not isinstance(value, Path) for value in files):
            raise TypeError("PostgreSQL TLS files require explicit paths")
        tls_settings = any(value is not None for value in files) or (
            self.ssl_min_protocol_version != DEFAULT_TLS_MIN_VERSION
        )
        if self.sslmode == "disable" and tls_settings:
            raise ValueError("PostgreSQL TLS settings require a TLS mode")
        self._require_tls_pairs()

    def _require_tls_pairs(self) -> None:
        if (self.sslcrl is not None or self.sslcrldir is not None) and not self.verifies_server_chain:
            raise ValueError("PostgreSQL revocation lists require server certificate verification")
        if (self.sslcert is None) != (self.sslkey is None) or (self.sslpassword is not None and self.sslkey is None):
            raise ValueError("PostgreSQL client certificate, key, and key password must be configured together")

    @property
    def verifies_server_chain(self) -> bool:
        """Return whether TLS verifies the server certificate chain, as libpq does for this mode."""

        return self.sslmode in {"verify-full", "verify-ca"} or (
            self.sslmode == "require" and self.sslrootcert is not None
        )
