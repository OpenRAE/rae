"""Driver boundary of the PostgreSQL ledger: configuration, TLS, deadlines, rows, and transactions."""

from __future__ import annotations

import socket
import ssl
import threading
import time
from pathlib import Path

import pg8000.dbapi
import pytest
from postgresql_tls_fixtures import TEST_PASSWORD, create_identities
from pydantic import SecretStr
from raes_contracts.errors import EvidenceIntegrityError, OperationalError
from raes_runtime import control_plane_store_postgresql_session as session_module
from raes_runtime.control_plane_store_postgresql import PostgreSQLStoreConfiguration
from raes_runtime.control_plane_store_postgresql_schema import refuse_corrupted_ledger
from raes_runtime.control_plane_store_postgresql_session import (
    PostgreSQLLedgerSession,
    ledger_sqlstate,
    ledger_tls_context,
    open_ledger_session,
)


@pytest.fixture(scope="module")
def identities(tmp_path_factory):
    return create_identities(tmp_path_factory.mktemp("ledger-tls"))


@pytest.fixture(autouse=True)
def no_libpq_trust(monkeypatch, tmp_path):
    # Each test starts without the libpq root inputs that the provider refuses to ignore.
    for name in _LIBPQ_POLICY:
        monkeypatch.delenv(name, raising=False)
    monkeypatch.setenv("HOME", str(tmp_path / "home"))


_LIBPQ_POLICY = (
    "PGSSLROOTCERT",
    "PGSSLCRL",
    "PGSSLCRLDIR",
    "PGSSLMINPROTOCOLVERSION",
    "PGREQUIREAUTH",
    "PGCHANNELBINDING",
    "PGSERVICE",
)


def configuration(**options) -> PostgreSQLStoreConfiguration:
    return PostgreSQLStoreConfiguration(host="ledger.example", database="rae_ledger", user="rae_ledger", **options)


# Configuration


@pytest.mark.parametrize("field", ["sslrootcert", "sslcert", "sslkey"])
def test_disabled_tls_refuses_tls_files(field):
    with pytest.raises(ValueError, match="TLS settings require a TLS mode"):
        configuration(sslmode="disable", **{field: Path("/ledger/tls/file.pem")})


@pytest.mark.parametrize(
    "options",
    [
        {"sslcert": Path("/ledger/client.crt")},
        {"sslkey": Path("/ledger/client.key")},
        {"sslpassword": SecretStr("key")},
    ],
)
def test_client_credentials_must_be_complete(options):
    with pytest.raises(ValueError, match="client certificate"):
        configuration(**options)


@pytest.mark.parametrize(
    ("field", "value"),
    [("sslrootcert", "/ledger/ca.crt"), ("sslcert", b"/ledger/client.crt"), ("sslpassword", "key")],
)
def test_tls_settings_have_exact_types(field, value):
    options = {field: value}
    if field in {"sslcert", "sslpassword"}:
        options |= {"sslcert": Path("/ledger/client.crt"), "sslkey": Path("/ledger/client.key"), field: value}
    with pytest.raises(TypeError):
        configuration(**options)


def test_complete_tls_settings_are_accepted_and_keep_the_ledger_identity():
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore
    from raes_runtime.runtime_resource_ownership import ledger_identity

    plain = configuration()
    tls = configuration(
        sslrootcert=Path("/ledger/ca.crt"),
        sslcert=Path("/ledger/client.crt"),
        sslkey=Path("/ledger/client.key"),
        sslpassword=SecretStr("passphrase-2137"),
    )
    assert ledger_identity(PostgreSQLControlPlaneStore(tls)) == ledger_identity(PostgreSQLControlPlaneStore(plain))
    assert "passphrase-2137" not in repr(tls)


# TLS context


def test_disabled_tls_gives_no_context():
    assert ledger_tls_context(configuration(sslmode="disable")) is False


@pytest.mark.parametrize(
    ("mode", "hostname", "verify"),
    [
        ("verify-full", True, ssl.CERT_REQUIRED),
        ("verify-ca", False, ssl.CERT_REQUIRED),
        ("require", False, ssl.CERT_NONE),
    ],
)
def test_every_tls_mode_gives_an_explicit_context(mode, hostname, verify):
    context = ledger_tls_context(configuration(sslmode=mode))
    # A context, never the driver's None (fallback) or True value, makes TLS necessary.
    assert isinstance(context, ssl.SSLContext)
    assert (context.check_hostname, context.verify_mode) == (hostname, verify)
    assert context.minimum_version >= ssl.TLSVersion.TLSv1_2
    assert context.verify_flags & ssl.VERIFY_X509_STRICT


@pytest.mark.parametrize("mode", ["verify-full", "verify-ca", "require"])
def test_a_root_certificate_selects_the_only_trust_anchor(identities, mode):
    context = ledger_tls_context(configuration(sslmode=mode, sslrootcert=identities.path("ca.crt")))
    assert context.verify_mode == ssl.CERT_REQUIRED
    assert [dict(item[0] for item in ca["subject"])["commonName"] for ca in context.get_ca_certs()] == [
        "raes ledger test CA"
    ]


def test_client_certificate_and_protected_key_load(identities):
    ledger_tls_context(configuration(sslcert=identities.path("client.crt"), sslkey=identities.path("client.key")))
    ledger_tls_context(
        configuration(
            sslcert=identities.path("client.crt"),
            sslkey=identities.path("protected-client.key"),
            sslpassword=SecretStr(TEST_PASSWORD),
        )
    )
    wrong_password = configuration(
        sslcert=identities.path("client.crt"),
        sslkey=identities.path("protected-client.key"),
        sslpassword=SecretStr("wrong"),
    )
    with pytest.raises(ssl.SSLError):
        ledger_tls_context(wrong_password)


def test_missing_tls_files_fail_the_connection(tmp_path):
    options = configuration(sslrootcert=tmp_path / "absent.crt")
    with pytest.raises(FileNotFoundError):
        ledger_tls_context(options)


@pytest.mark.parametrize("mode", ["verify-full", "verify-ca", "require"])
def test_libpq_root_inputs_without_sslrootcert_are_refused(monkeypatch, tmp_path, identities, mode):
    monkeypatch.setenv("PGSSLROOTCERT", str(identities.path("ca.crt")))
    options = configuration(sslmode=mode)
    with pytest.raises(OperationalError, match="sslrootcert"):
        ledger_tls_context(options)
    monkeypatch.delenv("PGSSLROOTCERT")
    default_root = tmp_path / "home" / ".postgresql" / "root.crt"
    default_root.parent.mkdir(parents=True)
    default_root.write_bytes(identities.path("ca.crt").read_bytes())
    options = configuration(sslmode=mode)
    with pytest.raises(OperationalError, match="sslrootcert"):
        ledger_tls_context(options)
    # An explicit root certificate, or disabled TLS, does not depend on the libpq inputs.
    assert ledger_tls_context(configuration(sslmode=mode, sslrootcert=identities.path("ca.crt")))
    assert ledger_tls_context(configuration(sslmode="disable")) is False


@pytest.mark.parametrize(
    "options",
    [
        {"sslmode": "require", "sslcrl": Path("/ledger/ca.crl")},
        {"sslmode": "require", "sslcrldir": Path("/ledger/crls")},
    ],
)
def test_revocation_lists_need_server_verification(options):
    with pytest.raises(ValueError, match="revocation lists require server certificate verification"):
        configuration(**options)
    assert configuration(**options, sslrootcert=Path("/ledger/ca.crt")).verifies_server_chain


@pytest.mark.parametrize("field", ["sslcrl", "sslcrldir"])
def test_disabled_tls_refuses_revocation_lists_and_versions(field):
    with pytest.raises(ValueError, match="TLS settings require a TLS mode"):
        configuration(sslmode="disable", **{field: Path("/ledger/crl")})
    with pytest.raises(ValueError, match="TLS settings require a TLS mode"):
        configuration(sslmode="disable", ssl_min_protocol_version="TLSv1.3")


@pytest.mark.parametrize("version", ["TLSv1.1", "tlsv1.3", "", None])
def test_minimum_tls_version_is_bounded(version):
    with pytest.raises(ValueError, match="minimum TLS version"):
        configuration(ssl_min_protocol_version=version)


def test_minimum_tls_version_reaches_the_context(identities):
    root = identities.path("ca.crt")
    assert ledger_tls_context(configuration(sslrootcert=root)).minimum_version is ssl.TLSVersion.TLSv1_2
    context = ledger_tls_context(configuration(sslrootcert=root, ssl_min_protocol_version="TLSv1.3"))
    assert context.minimum_version is ssl.TLSVersion.TLSv1_3


def _handshake(context, identities):
    """Run one TLS handshake against the `localhost` test server identity."""

    server_context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    server_context.load_cert_chain(identities.path("server.crt"), identities.path("server.key"))
    client_end, server_end = socket.socketpair()
    errors = []

    def serve():
        try:
            with server_context.wrap_socket(server_end, server_side=True):
                pass
        except (ssl.SSLError, OSError) as error:
            errors.append(error)

    server = threading.Thread(target=serve)
    server.start()
    try:
        with context.wrap_socket(client_end, server_hostname="localhost") as tls:
            return tls.version()
    finally:
        server.join(5)


@pytest.mark.parametrize("field", ["sslcrl", "sslcrldir"])
def test_revocation_lists_refuse_a_revoked_server(identities, field):
    root = identities.path("ca.crt")
    suffix = ".crl" if field == "sslcrl" else "-crls"
    current, revoked = identities.path(f"ca{suffix}"), identities.path(f"revoked{suffix}")
    assert _handshake(ledger_tls_context(configuration(sslrootcert=root, **{field: current})), identities)
    context = ledger_tls_context(configuration(sslrootcert=root, **{field: revoked}))
    with pytest.raises(ssl.SSLCertVerificationError, match="revoked"):
        _handshake(context, identities)
    assert context.verify_flags & ssl.VERIFY_CRL_CHECK_CHAIN == ssl.VERIFY_CRL_CHECK_CHAIN


def test_a_revocation_list_location_cannot_add_trust_anchors(identities, tmp_path):
    root = identities.path("ca.crt")
    mixed = tmp_path / "mixed.crl"
    mixed.write_bytes(identities.path("ca.crl").read_bytes() + identities.path("foreign-ca.crt").read_bytes())
    options = configuration(sslrootcert=root, sslcrl=mixed)
    with pytest.raises(OperationalError, match="only PEM revocation lists"):
        ledger_tls_context(options)
    certificate_only = tmp_path / "certificate.crl"
    certificate_only.write_bytes(identities.path("foreign-ca.crt").read_bytes())
    options = configuration(sslrootcert=root, sslcrl=certificate_only)
    with pytest.raises(OperationalError, match="only PEM revocation lists"):
        ledger_tls_context(options)
    hashed = tmp_path / "crls"
    hashed.mkdir()
    (hashed / "0a1b2c3d.0").write_bytes(identities.path("foreign-ca.crt").read_bytes())
    options = configuration(sslrootcert=root, sslcrldir=hashed)
    with pytest.raises(OperationalError, match="must not hold certificates"):
        ledger_tls_context(options)


@pytest.mark.parametrize(
    ("name", "value"),
    [("PGREQUIREAUTH", "scram-sha-256"), ("PGCHANNELBINDING", "require"), ("PGSERVICE", "ledger")],
)
@pytest.mark.parametrize("mode", ["verify-full", "require", "disable"])
def test_unsupported_libpq_authentication_policy_is_refused(monkeypatch, identities, name, value, mode):
    monkeypatch.setenv(name, value)
    root = {} if mode == "disable" else {"sslrootcert": identities.path("ca.crt")}
    options = configuration(sslmode=mode, **root)
    with pytest.raises(OperationalError, match="libpq"):
        ledger_tls_context(options)


@pytest.mark.parametrize("value", ["prefer", "disable"])
def test_optional_channel_binding_is_not_refused(monkeypatch, identities, value):
    monkeypatch.setenv("PGCHANNELBINDING", value)
    assert ledger_tls_context(configuration(sslrootcert=identities.path("ca.crt")))


@pytest.mark.parametrize("source", ["PGSSLCRL", "PGSSLCRLDIR", "default"])
def test_libpq_revocation_inputs_without_a_typed_list_are_refused(monkeypatch, tmp_path, identities, source):
    root = identities.path("ca.crt")
    if source == "default":
        default = tmp_path / "home" / ".postgresql" / "root.crl"
        default.parent.mkdir(parents=True)
        default.write_bytes(identities.path("ca.crl").read_bytes())
    else:
        monkeypatch.setenv(source, str(identities.path("ca.crl")))
    for mode in ("verify-full", "verify-ca", "require"):
        options = configuration(sslmode=mode, sslrootcert=root)
        with pytest.raises(OperationalError, match="sslcrl or sslcrldir"):
            ledger_tls_context(options)
    # libpq reads no revocation list when it does not verify the server chain.
    assert ledger_tls_context(configuration(sslmode="require"))
    assert ledger_tls_context(configuration(sslrootcert=root, sslcrl=identities.path("ca.crl")))


@pytest.mark.parametrize(
    ("value", "configured", "refused"),
    [
        ("TLSv1.3", "TLSv1.2", True),
        ("TLSv1.3", "TLSv1.3", False),
        ("TLSv1.2", "TLSv1.2", False),
        ("TLSv1", "TLSv1.2", False),
        ("SSLv3", "TLSv1.2", True),
    ],
)
def test_a_stricter_libpq_minimum_tls_version_is_not_lost(monkeypatch, identities, value, configured, refused):
    monkeypatch.setenv("PGSSLMINPROTOCOLVERSION", value)
    options = configuration(sslrootcert=identities.path("ca.crt"), ssl_min_protocol_version=configured)
    if refused:
        with pytest.raises(OperationalError, match="ssl_min_protocol_version"):
            ledger_tls_context(options)
    else:
        assert ledger_tls_context(options)


# Connection deadlines


@pytest.fixture
def stalled_listener():
    """A loopback listener that accepts connections and never answers."""

    server = socket.create_server(("127.0.0.1", 0))
    accepted = []
    stop = threading.Event()

    def accept():
        server.settimeout(0.1)
        while not stop.is_set():
            try:
                accepted.append(server.accept()[0])
            except TimeoutError:
                continue

    thread = threading.Thread(target=accept, daemon=True)
    thread.start()
    yield server.getsockname()[1], accepted
    stop.set()
    thread.join()
    for connection in accepted:
        connection.close()
    server.close()


@pytest.mark.parametrize("mode", ["disable", "require"])
def test_connection_deadline_bounds_a_stalled_peer(stalled_listener, mode):
    port, accepted = stalled_listener
    config = PostgreSQLStoreConfiguration(
        host="127.0.0.1", port=port, database="rae_ledger", user="rae_ledger", sslmode=mode, connect_timeout_ms=200
    )
    started = time.monotonic()
    with pytest.raises((TimeoutError, pg8000.dbapi.InterfaceError)):
        open_ledger_session(config)
    assert time.monotonic() - started < 2
    # The provider closes the socket of the failed connection.
    accepted[0].settimeout(2)
    while accepted[0].recv(64):
        pass


class _DriverCursor:
    def __init__(self, connection):
        self.connection = connection
        self.rowcount = -1
        self.description = None
        self._rows = None

    def execute(self, statement, args=()):
        self.connection.statements.append((statement, tuple(args)))
        failure = self.connection.failures.pop(statement, None)
        if failure is not None:
            raise failure
        self._rows = iter(self.connection.results.pop(statement, []))
        self.description = None if statement.isupper() or statement.startswith("INSERT") else [("column",)]
        self.rowcount = 1

    def fetchone(self):
        return next(self._rows, None)

    def fetchall(self):
        return tuple(self._rows)

    def close(self):
        self.closed = True


class _DriverConnection:
    """DB-API connection that records statements and returns list rows, as pg8000 does."""

    def __init__(self):
        self.statements = []
        self.results = {}
        self.failures = {}
        self.autocommit = False
        self.closed = False

    def cursor(self):
        return _DriverCursor(self)

    def close(self):
        if self.closed:
            raise pg8000.dbapi.InterfaceError("connection is closed")
        self.closed = True


def test_session_uses_documented_driver_options_and_lifts_the_connect_deadline(monkeypatch):
    calls = []
    created = []
    driver = _DriverConnection()

    def create_connection(address, timeout):
        sock = socket.socket()
        sock.settimeout(timeout)
        created.append((address, timeout, sock))
        return sock

    def connect(**options):
        calls.append(options)
        return driver

    monkeypatch.setattr(session_module.socket, "create_connection", create_connection)
    monkeypatch.setattr(pg8000.dbapi, "connect", connect)
    config = configuration(
        sslmode="disable",
        password=SecretStr("pw"),
        namespace="trial_one",
        connect_timeout_ms=250,
        statement_timeout_ms=4000,
        lock_timeout_ms=1500,
    )
    session = open_ledger_session(config)
    ((address, timeout, sock),) = created
    assert (address, timeout) == (("ledger.example", 5432), 0.25)
    assert sock.getsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE)
    assert calls == [
        {
            "user": "rae_ledger",
            "host": "ledger.example",
            "port": 5432,
            "database": "rae_ledger",
            "password": "pw",
            "sock": sock,
            "ssl_context": False,
            "startup_params": {"options": "-c statement_timeout=4000 -c lock_timeout=1500"},
        }
    ]
    assert driver.autocommit is True
    # After authentication, the statement deadline plus the connection deadline bounds each read.
    assert sock.gettimeout() == pytest.approx(4.25)
    assert driver.statements == [('SET search_path TO "trial_one", pg_temp', ())]
    session.close()
    sock.close()


def test_failed_setup_closes_the_socket(monkeypatch):
    sockets = []

    def create_connection(address, timeout):
        sockets.append(socket.socket())
        return sockets[-1]

    def connect(**_options):
        raise pg8000.dbapi.InterfaceError("authentication failed")

    monkeypatch.setattr(session_module.socket, "create_connection", create_connection)
    monkeypatch.setattr(pg8000.dbapi, "connect", connect)
    options = configuration(sslmode="disable")
    with pytest.raises(pg8000.dbapi.InterfaceError, match="authentication failed"):
        open_ledger_session(options)
    assert sockets[0].fileno() == -1


def test_a_changed_driver_parameter_style_is_refused(monkeypatch):
    monkeypatch.setattr(pg8000.dbapi, "paramstyle", "named")
    options = configuration(sslmode="disable")
    with pytest.raises(OperationalError, match="parameter style"):
        open_ledger_session(options)


# Rows and transactions


def _session():
    driver = _DriverConnection()
    return PostgreSQLLedgerSession(driver), driver


def test_rows_are_tuples_and_absent_rows_are_none():
    session, driver = _session()
    driver.results["SELECT a"] = [[True, None], [False, "x"]]
    assert session.execute("SELECT a").fetchone() == (True, None)
    driver.results["SELECT a"] = [[True, None], [False, "x"]]
    assert session.execute("SELECT a").fetchall() == [(True, None), (False, "x")]
    driver.results["SELECT a"] = [[1]]
    assert list(session.execute("SELECT a")) == [(1,)]
    assert session.execute("SELECT b").fetchone() is None
    assert session.execute("INSERT c", ("v",)).rowcount == 1
    assert driver.statements[-1] == ("INSERT c", ("v",))


def _refuse_in_transaction(session, statement):
    with session.transaction():
        session.execute(statement)
        raise KeyError("domain refusal")


def test_outer_transaction_commits_once_and_rolls_back_on_error():
    session, driver = _session()
    with session.transaction():
        session.execute("INSERT a")
    with pytest.raises(KeyError):
        _refuse_in_transaction(session, "INSERT b")
    assert [statement for statement, _ in driver.statements] == [
        "BEGIN",
        "INSERT a",
        "COMMIT",
        "BEGIN",
        "INSERT b",
        "ROLLBACK",
    ]


def test_nested_scopes_use_savepoints():
    session, driver = _session()
    with session.transaction():
        with session.transaction():
            session.execute("INSERT inner")
        with pytest.raises(KeyError), session.transaction():
            raise KeyError("inner refusal")
        session.execute("INSERT outer")
    assert [statement for statement, _ in driver.statements] == [
        "BEGIN",
        "SAVEPOINT raes_savepoint_1",
        "INSERT inner",
        "RELEASE SAVEPOINT raes_savepoint_1",
        "SAVEPOINT raes_savepoint_1",
        "ROLLBACK TO SAVEPOINT raes_savepoint_1",
        "RELEASE SAVEPOINT raes_savepoint_1",
        "INSERT outer",
        "COMMIT",
    ]


def test_a_scope_with_a_failed_statement_never_commits():
    session, driver = _session()
    driver.failures["INSERT bad"] = pg8000.dbapi.DatabaseError({"C": "23505"})
    with (
        pytest.raises(OperationalError, match="transaction failed"),
        session.transaction(),
        pytest.raises(pg8000.dbapi.DatabaseError),
    ):
        session.execute("INSERT bad")
    assert [statement for statement, _ in driver.statements][-1] == "ROLLBACK"
    assert "COMMIT" not in [statement for statement, _ in driver.statements]


def test_a_rolled_back_inner_failure_does_not_block_the_outer_commit():
    session, driver = _session()
    driver.failures["INSERT bad"] = pg8000.dbapi.DatabaseError({"C": "23505"})
    with session.transaction(), pytest.raises(pg8000.dbapi.DatabaseError), session.transaction():
        session.execute("INSERT bad")
    assert [statement for statement, _ in driver.statements][-1] == "COMMIT"


def test_a_failed_rollback_keeps_the_original_error():
    session, driver = _session()
    driver.failures["ROLLBACK"] = pg8000.dbapi.InterfaceError("network error")
    with pytest.raises(KeyError, match="domain refusal") as raised, session.transaction():
        raise KeyError("domain refusal")
    assert any("rollback" in note for note in raised.value.__notes__)


def test_a_failed_rollback_closes_the_lost_session():
    session, driver = _session()
    driver.failures["ROLLBACK"] = pg8000.dbapi.InterfaceError("network error")
    with pytest.raises(KeyError), session.transaction():
        raise KeyError("domain refusal")
    assert session.closed
    assert driver.closed


@pytest.mark.parametrize(
    "error",
    [
        pg8000.dbapi.InterfaceError("network error"),
        pg8000.dbapi.DatabaseError({"S": "FATAL", "V": "FATAL", "C": "57P01"}),
        pg8000.dbapi.DatabaseError({"S": "PANIC", "V": "PANIC", "C": "XX000"}),
    ],
)
def test_a_lost_connection_closes_the_session_and_skips_rollback(error):
    session, driver = _session()
    driver.failures["SELECT lost"] = error
    with pytest.raises(type(error)) as raised, session.transaction():
        session.execute("SELECT lost")
    assert raised.value is error
    assert session.closed
    assert driver.closed
    assert "ROLLBACK" not in [statement for statement, _ in driver.statements]


@pytest.mark.parametrize(
    "error",
    [
        pg8000.dbapi.DatabaseError({"S": "ERROR", "V": "ERROR", "C": "57014"}),
        pg8000.dbapi.DatabaseError("unstructured"),
        KeyError("caller"),
    ],
)
def test_a_statement_error_keeps_the_session_open(error):
    session, driver = _session()
    driver.failures["SELECT refused"] = error
    with pytest.raises(type(error)):
        session.execute("SELECT refused")
    assert not session.closed
    assert not driver.closed


_OWNER_QUERY = "SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND pid=pg_backend_pid() "


def _owner_with(error):
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore, _PostgreSQLOwner

    session, driver = _session()
    original = driver.cursor

    def failing_cursor():
        cursor = original()
        execute = cursor.execute

        def run(statement, args=()):
            if statement.startswith(_OWNER_QUERY):
                raise error
            execute(statement, args)

        cursor.execute = run
        return cursor

    driver.cursor = failing_cursor
    store = PostgreSQLControlPlaneStore(PostgreSQLStoreConfiguration(host="db", database="ledger", user="rae"))
    return _PostgreSQLOwner(store, session, 7)


def test_a_lost_owner_session_reports_ended_ownership():
    lost = pg8000.dbapi.InterfaceError("network error")
    owner = _owner_with(lost)
    with pytest.raises(OperationalError, match="ownership has ended") as raised:
        owner.assert_owner()
    assert raised.value.__cause__ is lost
    with pytest.raises(OperationalError, match="ownership has ended"):
        owner.assert_owner()


def test_an_owner_statement_error_is_not_reported_as_ended_ownership():
    cancelled = pg8000.dbapi.DatabaseError({"S": "ERROR", "V": "ERROR", "C": "57014"})
    owner = _owner_with(cancelled)
    with pytest.raises(pg8000.dbapi.DatabaseError) as raised:
        owner.assert_owner()
    assert raised.value is cancelled


def test_close_is_idempotent_and_context_exit_closes():
    session, driver = _session()
    with session:
        assert not session.closed
    assert session.closed
    assert driver.closed
    session.close()


# Errors


@pytest.mark.parametrize(
    ("error", "code"),
    [
        (pg8000.dbapi.DatabaseError({"C": "XX001", "M": "damaged"}), "XX001"),
        (pg8000.dbapi.DatabaseError({"M": "no code"}), None),
        (pg8000.dbapi.DatabaseError({"C": 1}), None),
        (pg8000.dbapi.DatabaseError("text only"), None),
        (pg8000.dbapi.DatabaseError(), None),
        (ValueError({"C": "XX001"}), None),
    ],
)
def test_sqlstate_reads_only_a_well_formed_driver_field_map(error, code):
    assert ledger_sqlstate(error) == code


@pytest.mark.parametrize("code", ["XX001", "XX002"])
def test_damaged_storage_becomes_an_integrity_error(code):
    with pytest.raises(EvidenceIntegrityError, match="damaged"), refuse_corrupted_ledger():
        raise pg8000.dbapi.DatabaseError({"C": code})


@pytest.mark.parametrize(
    "error",
    [pg8000.dbapi.DatabaseError({"C": "40001"}), pg8000.dbapi.DatabaseError("XX001"), pg8000.dbapi.InterfaceError()],
)
def test_other_driver_errors_propagate_unchanged(error):
    with pytest.raises(type(error)) as raised, refuse_corrupted_ledger():
        raise error
    assert raised.value is error
