"""Private driver sessions of the PostgreSQL ledger provider.

A session wraps one pg8000 DB-API connection in autocommit mode. It returns tuple
rows, owns explicit transactions and savepoints, and closes the connection. It is
not a general database interface.
"""

from __future__ import annotations

import os
import re
import socket
import ssl
from collections.abc import Callable, Iterator
from contextlib import suppress
from pathlib import Path
from typing import TYPE_CHECKING

from raes_contracts.errors import OperationalError

if TYPE_CHECKING:
    from pg8000.dbapi import Connection as DriverConnection

    from .control_plane_store_postgresql_configuration import PostgreSQLStoreConfiguration

_SAVEPOINT = "raes_savepoint_{}"
_TLS_VERSIONS = {"TLSv1.2": ssl.TLSVersion.TLSv1_2, "TLSv1.3": ssl.TLSVersion.TLSv1_3}
_WEAKER_LIBPQ_MINIMUMS = frozenset({"TLSv1", "TLSv1.1", "TLSv1.2"})
_PEM_LABEL = re.compile(r"-----BEGIN ([A-Z0-9 ]+)-----")
# OpenSSL looks up a certificate in a hashed directory as `<hash>.<n>` and a revocation list as `<hash>.r<n>`.
_HASHED_CERTIFICATE = re.compile(r"[\da-f]{8}\.\d+", re.ASCII)


class PostgreSQLLedgerRows:
    """The rows of one statement, as tuples, with the driver's row count."""

    def __init__(self, rows: tuple[list[object], ...], rowcount: int) -> None:
        self._rows = iter(tuple(row) for row in rows)
        self.rowcount = rowcount

    def __iter__(self) -> Iterator[tuple[object, ...]]:
        return self._rows

    def fetchone(self) -> tuple[object, ...] | None:
        return next(self._rows, None)

    def fetchall(self) -> list[tuple[object, ...]]:
        return list(self._rows)


class PostgreSQLLedgerSession:
    """One ledger connection. Driver autocommit is on; ``transaction()`` makes every transaction explicit."""

    def __init__(self, driver: DriverConnection) -> None:
        driver.autocommit = True
        self._driver = driver
        # One failure flag for each open transaction scope, innermost last.
        self._scopes: list[bool] = []
        self.closed = False

    def __enter__(self) -> PostgreSQLLedgerSession:
        return self

    def __exit__(self, *_exc: object) -> None:
        self.close()

    def execute(self, statement: str, parameters: tuple[object, ...] = ()) -> PostgreSQLLedgerRows:
        cursor = self._driver.cursor()
        try:
            cursor.execute(statement, parameters)
            # DB-API gives no description for a statement without a result set.
            rows = cursor.fetchall() if cursor.description is not None else ()
            return PostgreSQLLedgerRows(rows, cursor.rowcount)
        except BaseException as exc:
            if self._scopes:
                self._scopes[-1] = True
            if _ends_session(exc):
                # A closed session reports the loss to every later caller, as owner checks expect.
                self.close()
            raise
        finally:
            cursor.close()

    def transaction(self) -> _TransactionScope:
        """Return a scope that commits once on success and rolls back only itself on failure."""

        return _TransactionScope(self, self._begin_scope, self._end_scope)

    def _begin_scope(self) -> int:
        depth = len(self._scopes)
        self._run("BEGIN" if depth == 0 else f"SAVEPOINT {_SAVEPOINT.format(depth)}")
        self._scopes.append(False)
        return depth

    def _end_scope(self, depth: int, error: BaseException | None) -> None:
        savepoint = _SAVEPOINT.format(depth)
        if error is not None:
            self._end_failed_scope(depth, savepoint, error)
            return
        if self._scopes[depth]:
            failure = OperationalError("PostgreSQL transaction failed")
            self._end_failed_scope(depth, savepoint, failure)
            raise failure
        del self._scopes[depth:]
        self._run("COMMIT" if depth == 0 else f"RELEASE SAVEPOINT {savepoint}")

    def _end_failed_scope(self, depth: int, savepoint: str, error: BaseException) -> None:
        del self._scopes[depth:]
        if self.closed:
            # The server ends the open transaction of a lost session.
            return
        statements = (
            ("ROLLBACK",) if depth == 0 else (f"ROLLBACK TO SAVEPOINT {savepoint}", f"RELEASE SAVEPOINT {savepoint}")
        )
        from pg8000.dbapi import Error as DriverError

        try:
            for statement in statements:
                self._run(statement)
        except (DriverError, OSError) as rollback_error:
            # The original error stays authoritative; the session owner closes a broken session.
            error.add_note(f"PostgreSQL rollback also failed: {type(rollback_error).__name__}")

    def _run(self, statement: str) -> None:
        # A failed control statement also aborts the enclosing transaction.
        self.execute(statement)

    def close(self) -> None:
        if self.closed:
            return
        self.closed = True
        from pg8000.dbapi import InterfaceError

        # On InterfaceError pg8000 has already released the socket of the lost session.
        with suppress(InterfaceError):
            self._driver.close()


class _TransactionScope:
    """One outer transaction or savepoint of a ledger session."""

    def __init__(
        self,
        session: PostgreSQLLedgerSession,
        begin: Callable[[], int],
        end: Callable[[int, BaseException | None], None],
    ) -> None:
        self._session, self._begin, self._end = session, begin, end
        self._depth = 0

    def __enter__(self) -> PostgreSQLLedgerSession:
        self._depth = self._begin()
        return self._session

    def __exit__(self, _type: type[BaseException] | None, error: BaseException | None, _trace: object) -> None:
        # The scope never suppresses ``error``; it only ends the transaction work.
        self._end(self._depth, error)


def _ends_session(error: BaseException) -> bool:
    """Return whether the driver connection can carry no further statement after ``error``."""

    from pg8000.dbapi import DatabaseError, InterfaceError

    # pg8000 raises InterfaceError for a transport failure or a broken protocol state.
    if isinstance(error, InterfaceError):
        return True
    if not isinstance(error, DatabaseError) or not error.args or not isinstance(error.args[0], dict):
        return False
    # The server closes the backend after a FATAL or PANIC error.
    return error.args[0].get("V") in {"FATAL", "PANIC"}


def ledger_sqlstate(error: BaseException) -> str | None:
    """Return the SQLSTATE of a pg8000 database error, or ``None`` for other or malformed errors."""

    from pg8000.dbapi import DatabaseError

    if not isinstance(error, DatabaseError) or not error.args or not isinstance(error.args[0], dict):
        return None
    code = error.args[0].get("C")
    return code if isinstance(code, str) else None


class _LedgerTLSContext(ssl.SSLContext):
    """A per-connection client context that records the TLS socket the driver creates from it."""

    tls_socket: ssl.SSLSocket | None = None

    def wrap_socket(self, *args: object, **kwargs: object) -> ssl.SSLSocket:
        self.tls_socket = super().wrap_socket(*args, **kwargs)
        return self.tls_socket


def _libpq_default_file(name: str) -> bool:
    if os.name == "nt":
        appdata = os.environ.get("APPDATA")
        return appdata is not None and (Path(appdata) / "postgresql" / name).exists()
    return Path(os.path.expanduser(f"~/.postgresql/{name}")).exists()


def refuse_unread_libpq_policy(configuration: PostgreSQLStoreConfiguration) -> None:
    """Refuse libpq security inputs that the ledger does not read, so none of them is silently lost."""

    _refuse_libpq_authentication_policy()
    if configuration.sslmode != "disable":
        _refuse_unread_libpq_trust(configuration)
        _refuse_unread_libpq_minimum(configuration)


def _refuse_libpq_authentication_policy() -> None:
    # pg8000 cannot restrict authentication methods or require channel binding before it sends a password.
    if os.environ.get("PGREQUIREAUTH"):
        raise OperationalError("PostgreSQL libpq PGREQUIREAUTH is not supported by the ledger driver")
    if os.environ.get("PGCHANNELBINDING") == "require":
        raise OperationalError("PostgreSQL libpq PGCHANNELBINDING=require is not supported by the ledger driver")
    if os.environ.get("PGSERVICE"):
        raise OperationalError("PostgreSQL libpq service settings are not read; set them in the store configuration")


def _refuse_unread_libpq_trust(configuration: PostgreSQLStoreConfiguration) -> None:
    if configuration.sslrootcert is None and (os.environ.get("PGSSLROOTCERT") or _libpq_default_file("root.crt")):
        raise OperationalError(
            "PostgreSQL libpq root certificate inputs are not read; set sslrootcert to keep that trust anchor"
        )
    configured = configuration.sslcrl is not None or configuration.sslcrldir is not None
    libpq_lists = os.environ.get("PGSSLCRL") or os.environ.get("PGSSLCRLDIR") or _libpq_default_file("root.crl")
    if configuration.verifies_server_chain and not configured and libpq_lists:
        raise OperationalError(
            "PostgreSQL libpq revocation list inputs are not read; set sslcrl or sslcrldir to keep them"
        )


def _refuse_unread_libpq_minimum(configuration: PostgreSQLStoreConfiguration) -> None:
    minimum = os.environ.get("PGSSLMINPROTOCOLVERSION")
    # The ledger never accepts a version below TLS 1.2, so only a stricter libpq minimum can be lost.
    if minimum and minimum not in _WEAKER_LIBPQ_MINIMUMS and minimum != configuration.ssl_min_protocol_version:
        raise OperationalError(
            "PostgreSQL libpq minimum TLS version is not read; set ssl_min_protocol_version to keep it"
        )


def _load_revocation_lists(context: ssl.SSLContext, configuration: PostgreSQLStoreConfiguration) -> None:
    # OpenSSL also trusts certificates found in these locations, so they must hold only revocation lists.
    if configuration.sslcrl is not None:
        text = configuration.sslcrl.read_text(encoding="ascii")
        labels = _PEM_LABEL.findall(text)
        if not labels or any(label != "X509 CRL" for label in labels):
            raise OperationalError("PostgreSQL revocation list file must hold only PEM revocation lists")
        context.load_verify_locations(cafile=configuration.sslcrl)
    if configuration.sslcrldir is not None:
        if any(_HASHED_CERTIFICATE.fullmatch(entry.name) for entry in configuration.sslcrldir.iterdir()):
            raise OperationalError("PostgreSQL revocation list directory must not hold certificates")
        context.load_verify_locations(capath=configuration.sslcrldir)
    if configuration.sslcrl is not None or configuration.sslcrldir is not None:
        # libpq checks every certificate in the chain against the revocation lists.
        context.verify_flags |= ssl.VERIFY_CRL_CHECK_CHAIN


def ledger_tls_context(configuration: PostgreSQLStoreConfiguration) -> _LedgerTLSContext | bool:
    """Return the client context for one connection, or ``False`` when TLS is disabled.

    A TLS mode always gives a context, so the driver never falls back to plaintext.
    """

    refuse_unread_libpq_policy(configuration)
    if configuration.sslmode == "disable":
        return False
    # PROTOCOL_TLS_CLIENT starts with hostname checks and required certificates.
    context = _LedgerTLSContext(ssl.PROTOCOL_TLS_CLIENT)
    context.minimum_version = _TLS_VERSIONS[configuration.ssl_min_protocol_version]
    context.verify_flags |= ssl.VERIFY_X509_STRICT | ssl.VERIFY_X509_PARTIAL_CHAIN
    if configuration.sslmode != "verify-full":
        context.check_hostname = False
    if configuration.sslrootcert is not None:
        context.load_verify_locations(cafile=configuration.sslrootcert)
    elif configuration.sslmode == "require":
        # libpq `require` verifies the chain only with an explicit root certificate.
        context.verify_mode = ssl.CERT_NONE
    else:
        context.load_default_certs(ssl.Purpose.SERVER_AUTH)
    _load_revocation_lists(context, configuration)
    if configuration.sslcert is not None:
        password = configuration.sslpassword
        context.load_cert_chain(
            configuration.sslcert,
            configuration.sslkey,
            password=None if password is None else password.get_secret_value(),
        )
    return context


def connect_driver(configuration: PostgreSQLStoreConfiguration) -> DriverConnection:
    """Open one authenticated pg8000 connection under the configured deadlines."""

    import pg8000.dbapi

    if pg8000.dbapi.paramstyle != "format":
        raise OperationalError("PostgreSQL ledger requires the driver's default parameter style")
    tls = ledger_tls_context(configuration)
    connect_seconds = configuration.connect_timeout_ms / 1000
    # The connection deadline bounds the TCP connection, the TLS handshake, and authentication.
    raw = socket.create_connection((configuration.host, configuration.port), timeout=connect_seconds)
    try:
        raw.setsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE, 1)
        options: dict[str, object] = {
            "user": configuration.user,
            "host": configuration.host,
            "port": configuration.port,
            "database": configuration.database,
            "sock": raw,
            "ssl_context": tls,
            "startup_params": {
                "options": (
                    f"-c statement_timeout={configuration.statement_timeout_ms} "
                    f"-c lock_timeout={configuration.lock_timeout_ms}"
                )
            },
        }
        if configuration.password is not None:
            options["password"] = configuration.password.get_secret_value()
        driver = pg8000.dbapi.connect(**options)
    except BaseException:
        _close_sockets(raw, tls)
        raise
    live = tls.tls_socket if tls else raw
    # A short connection deadline must not shorten a statement; each read waits for the server deadline.
    live.settimeout((configuration.statement_timeout_ms + configuration.connect_timeout_ms) / 1000)
    return driver


def _close_sockets(raw: socket.socket, tls: _LedgerTLSContext | bool) -> None:
    for candidate in (getattr(tls, "tls_socket", None), raw):
        if candidate is not None:
            candidate.close()


def open_ledger_session(configuration: PostgreSQLStoreConfiguration) -> PostgreSQLLedgerSession:
    """Open a session that resolves unqualified names only in the configured ledger namespace."""

    from pg8000.native import identifier

    session = PostgreSQLLedgerSession(connect_driver(configuration))
    try:
        session.execute(f"SET search_path TO {identifier(configuration.namespace or 'public')}, pg_temp")
    except BaseException:
        session.close()
        raise
    return session
