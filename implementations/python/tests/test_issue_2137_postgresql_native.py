"""Native PostgreSQL witnesses for the pg8000 ledger driver: TLS, deadlines, transactions, and concurrency."""

from __future__ import annotations

import os
import ssl
from concurrent.futures import ThreadPoolExecutor
from dataclasses import replace

import pytest

pytestmark = pytest.mark.integration


@pytest.fixture(scope="module", autouse=True)
def integration_composition():
    if os.environ.get("RAES_EXECUTION_INTEGRATION") != "1":
        pytest.skip("requires the hosted runtime-execution integration composition")


@pytest.fixture(autouse=True)
def no_libpq_trust(monkeypatch, tmp_path):
    for name in (
        "PGSSLROOTCERT",
        "PGSSLCRL",
        "PGSSLCRLDIR",
        "PGSSLMINPROTOCOLVERSION",
        "PGREQUIREAUTH",
        "PGCHANNELBINDING",
        "PGSERVICE",
    ):
        monkeypatch.delenv(name, raising=False)
    monkeypatch.setenv("HOME", str(tmp_path / "home"))


@pytest.fixture(scope="module")
def identities(tmp_path_factory):
    from postgresql_tls_fixtures import create_identities

    return create_identities(tmp_path_factory.mktemp("ledger-tls"))


@pytest.fixture(scope="module")
def tls_port(identities):
    from postgresql_tls_fixtures import tls_postgresql_server

    with tls_postgresql_server(identities) as port:
        yield port


@pytest.fixture
def database():
    from postgresql_ledger_fixtures import disposable_ledger_database

    with disposable_ledger_database() as name:
        yield name


def _tls(identities, port, **options):
    from postgresql_tls_fixtures import CERTIFICATE_ROLE, DATABASE
    from raes_runtime.control_plane_store_postgresql import PostgreSQLStoreConfiguration

    values = {
        "host": "localhost",
        "port": port,
        "database": DATABASE,
        "user": CERTIFICATE_ROLE,
        "sslmode": "verify-full",
        "sslrootcert": identities.path("ca.crt"),
        "sslcert": identities.path("client.crt"),
        "sslkey": identities.path("client.key"),
    } | options
    return PostgreSQLStoreConfiguration(**values)


def _peer(configuration):
    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    with open_ledger_session(configuration) as session:
        return session.execute(
            "SELECT ssl, client_dn, current_user FROM pg_stat_ssl JOIN pg_stat_activity USING (pid) "
            "WHERE pid=pg_backend_pid()"
        ).fetchone()


def _refused(configuration, *errors):
    import pg8000.dbapi

    with pytest.raises((ssl.SSLError, OSError, pg8000.dbapi.Error, *errors)) as raised:
        _open_and_close(configuration)
    return raised.value


def _open_and_close(configuration):
    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    open_ledger_session(configuration).close()


# TLS


def test_verified_tls_ledger_round_trip_with_a_client_certificate(identities, tls_port):
    from postgresql_tls_fixtures import CERTIFICATE_ROLE
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore
    from test_issue_1181_unified_control_plane_mutations import _context, _running_record

    configuration = _tls(identities, tls_port, namespace="tls_ledger")
    assert _peer(configuration) == (True, f"/CN={CERTIFICATE_ROLE}", CERTIFICATE_ROLE)
    store = PostgreSQLControlPlaneStore(configuration)
    store.initialize_schema()
    context = _context()
    lease = store.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)
    try:
        record = _running_record("tls-operation")
        assert store.claim_record(record) == record
        assert store.load_records() == {record.receipt.operation_id: record}
    finally:
        store.close()
        lease.close()


def test_password_role_needs_its_password_and_a_protected_client_key(identities, tls_port):
    from postgresql_tls_fixtures import PASSWORD_ROLE, TEST_PASSWORD
    from pydantic import SecretStr
    from raes_runtime.control_plane_store_postgresql_session import ledger_sqlstate

    protected = _tls(
        identities,
        tls_port,
        user=PASSWORD_ROLE,
        password=SecretStr(TEST_PASSWORD),
        sslcert=identities.path("password-client.crt"),
        sslkey=identities.path("password-client.key"),
    )
    assert _peer(protected) == (True, f"/CN={PASSWORD_ROLE}", PASSWORD_ROLE)
    # pg8000 1.31.8 reports a SCRAM request without a password as AttributeError; the connection still fails.
    _refused(replace(protected, password=None), AttributeError)
    assert ledger_sqlstate(_refused(replace(protected, password=SecretStr("wrong")))) == "28P01"


def test_server_identity_is_verified(identities, tls_port):
    # The server certificate names only `localhost`.
    by_address = _tls(identities, tls_port, host="127.0.0.1")
    with pytest.raises(ssl.SSLCertVerificationError, match="match|mismatch"):
        _peer(by_address)
    assert _peer(_tls(identities, tls_port, host="127.0.0.1", sslmode="verify-ca"))[0] is True
    for mode in ("verify-full", "verify-ca", "require"):
        foreign_trust = _tls(identities, tls_port, sslmode=mode, sslrootcert=identities.path("foreign-ca.crt"))
        with pytest.raises(ssl.SSLCertVerificationError):
            _peer(foreign_trust)


def test_revocation_lists_and_the_minimum_version_apply_to_the_ledger_server(identities, tls_port):
    for field, suffix in (("sslcrl", ".crl"), ("sslcrldir", "-crls")):
        assert _peer(_tls(identities, tls_port, **{field: identities.path(f"ca{suffix}")}))[0] is True
        revoked = _tls(identities, tls_port, **{field: identities.path(f"revoked{suffix}")})
        with pytest.raises(ssl.SSLCertVerificationError, match="revoked"):
            _peer(revoked)
    assert _peer(_tls(identities, tls_port, ssl_min_protocol_version="TLSv1.3"))[0] is True


def test_server_requires_a_verified_client_certificate(identities, tls_port):
    from raes_runtime.control_plane_store_postgresql_session import ledger_sqlstate

    without_certificate = _refused(_tls(identities, tls_port, sslcert=None, sslkey=None))
    assert ledger_sqlstate(without_certificate) == "28000"
    foreign = _refused(
        _tls(
            identities,
            tls_port,
            sslcert=identities.path("foreign-client.crt"),
            sslkey=identities.path("foreign-client.key"),
        )
    )
    assert ledger_sqlstate(foreign) in {None, "28000"}


def test_required_tls_never_falls_back_to_plaintext(identities, tls_port):
    import pg8000.dbapi
    from postgresql_ledger_fixtures import ledger_configuration
    from raes_runtime.control_plane_store_postgresql_session import ledger_sqlstate

    plaintext = ledger_configuration("rae_ledger")
    for mode, root in (("require", None), ("verify-ca", identities.path("ca.crt")), ("verify-full", None)):
        refused = _refused(replace(plaintext, sslmode=mode, sslrootcert=root))
        assert isinstance(refused, pg8000.dbapi.InterfaceError)
        assert "refuses SSL" in str(refused)
    # The TLS server rejects a plaintext client.
    disabled = _tls(identities, tls_port, sslmode="disable", sslrootcert=None, sslcert=None, sslkey=None)
    assert ledger_sqlstate(_refused(disabled)) == "28000"


# Deadlines


def test_statement_and_lock_deadlines_are_server_enforced(database):
    from postgresql_ledger_fixtures import ledger_configuration
    from raes_runtime.control_plane_store_postgresql_session import ledger_sqlstate, open_ledger_session

    base = ledger_configuration(database)
    with open_ledger_session(replace(base, statement_timeout_ms=300)) as session:
        with pytest.raises(Exception) as raised:
            session.execute("SELECT pg_sleep(2)")
        assert ledger_sqlstate(raised.value) == "57014"
    with (
        open_ledger_session(base) as holder,
        open_ledger_session(replace(base, lock_timeout_ms=200, statement_timeout_ms=5000)) as waiter,
    ):
        holder.execute("CREATE TABLE deadline_probe(value INTEGER)")
        with holder.transaction():
            holder.execute("LOCK TABLE deadline_probe IN ACCESS EXCLUSIVE MODE")
            with pytest.raises(Exception) as raised:
                waiter.execute("SELECT count(*) FROM deadline_probe")
            assert ledger_sqlstate(raised.value) == "55P03"


def test_a_short_connection_deadline_does_not_shorten_a_statement(database):
    from postgresql_ledger_fixtures import ledger_configuration
    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    configuration = replace(ledger_configuration(database), connect_timeout_ms=200, statement_timeout_ms=3000)
    with open_ledger_session(configuration) as session:
        assert session.execute("SELECT pg_sleep(0.8), 1").fetchone() == ("", 1)


# Transactions


def _values(session):
    return [row[0] for row in session.execute("SELECT value FROM probe ORDER BY value").fetchall()]


def test_commit_rollback_and_nested_savepoints(database):
    from postgresql_ledger_fixtures import ledger_configuration
    from raes_contracts.errors import OperationalError
    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    with open_ledger_session(ledger_configuration(database)) as session:
        session.execute("CREATE TABLE probe(value INTEGER PRIMARY KEY)")
        with session.transaction():
            session.execute(_INSERT_PROBE, (1,))
        with pytest.raises(KeyError):
            _refuse_after_insert(session, 2)
        with session.transaction():
            with pytest.raises(KeyError):
                _refuse_after_insert(session, 3)
            with session.transaction():
                session.execute(_INSERT_PROBE, (4,))
        with pytest.raises(KeyError):
            # An outer refusal also removes the work of a released inner scope.
            _refuse_after_released_insert(session, 5)
        with pytest.raises(OperationalError, match="transaction failed"):
            _commit_after_failed_statement(session)
        assert _values(session) == [1, 4]


_INSERT_PROBE = "INSERT INTO probe VALUES (%s)"


def _refuse_after_insert(session, value):
    with session.transaction():
        session.execute(_INSERT_PROBE, (value,))
        raise KeyError("refusal")


def _refuse_after_released_insert(session, value):
    with session.transaction():
        with session.transaction():
            session.execute(_INSERT_PROBE, (value,))
        raise KeyError("outer refusal")


def _commit_after_failed_statement(session):
    import pg8000.dbapi

    with session.transaction():
        session.execute(_INSERT_PROBE, (6,))
        with pytest.raises(pg8000.dbapi.DatabaseError):
            session.execute(_INSERT_PROBE, (1,))


def _admitted(database, namespace=None):
    from postgresql_ledger_fixtures import ledger_configuration
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore
    from test_issue_1181_unified_control_plane_mutations import _context

    store = PostgreSQLControlPlaneStore(replace(ledger_configuration(database), namespace=namespace))
    store.initialize_schema()
    context = _context()
    return store, store.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)


def _save_with_a_failing_commit(store, mutations, snapshot):
    with store._connection() as connection:
        mutations.save_snapshot(store, connection, snapshot, expected_revision=0)
        # The deferred constraint fails the COMMIT itself.
        connection.execute("INSERT INTO commit_probe VALUES (1), (1)")


def test_a_failed_commit_publishes_no_snapshot(database):
    import pg8000.dbapi
    from participant_control_contract_fixtures import evaluation_payload
    from raes_contracts.runtime_state import RuntimeSnapshot
    from raes_runtime import control_plane_store_postgresql_mutations as mutations

    store, lease = _admitted(database)
    try:
        with store._connection() as connection:
            connection.execute("CREATE TABLE commit_probe(value INTEGER UNIQUE DEFERRABLE INITIALLY DEFERRED)")
        payload = evaluation_payload()
        participant = payload["request"]["context"]["participant_address"]
        snapshot = RuntimeSnapshot(participant_control_evaluation_history={participant: [payload]})
        with pytest.raises(pg8000.dbapi.DatabaseError):
            _save_with_a_failing_commit(store, mutations, snapshot)
        assert store._snapshot_cache is None
        assert store.load_snapshot_state().revision == 0
        assert store.save_snapshot(snapshot, expected_revision=0).revision == 1
        assert store.load_snapshot() == snapshot
    finally:
        store.close()
        lease.close()


# Concurrency


def test_concurrent_owner_access_and_atomic_claims(database):
    from raes_runtime.runtime_decisions import RunOperationGuaranteesDecision
    from test_issue_1181_unified_control_plane_mutations import _context, _running_record

    store, lease = _admitted(database, namespace="concurrent")
    try:
        with ThreadPoolExecutor(max_workers=8) as pool:
            list(pool.map(lambda _: lease.assert_owner(), range(64)))
            decision = RunOperationGuaranteesDecision(run_scope=_context().run_scope, required_guarantees=())
            claimed = list(pool.map(lambda _: store.claim_runtime_decision(decision), range(8)))
            record = _running_record("concurrent-operation")
            replies = list(pool.map(lambda _: store.claim_record(record), range(8)))
        assert claimed.count(True) == 1
        assert store.load_runtime_decisions() == (decision,)
        assert replies == [record] * 8
        assert store.load_records() == {record.receipt.operation_id: record}
    finally:
        store.close()
        lease.close()


# Corruption and recovery


def test_corrupted_rows_and_columns_are_refused_and_repair_reopens(database):
    from raes_contracts.errors import EvidenceIntegrityError
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore
    from test_issue_1181_unified_control_plane_mutations import _context, _running_record

    store, lease = _admitted(database)
    record = _running_record("corruption-operation")
    store.claim_record(record)
    with store._connection() as connection:
        digest = connection.execute("SELECT digest FROM raes_ledger_operations").fetchone()[0]
        connection.execute("UPDATE raes_ledger_operations SET digest=%s", ("0" * len(digest),))
    with pytest.raises(EvidenceIntegrityError):
        store.load_records()
    with store._connection() as connection:
        connection.execute("UPDATE raes_ledger_operations SET digest=%s", (digest,))
        connection.execute("ALTER TABLE raes_ledger_audit RENAME COLUMN digest TO lost")
    store.close()
    lease.close()
    context = _context()
    reopened = PostgreSQLControlPlaneStore(store._configuration)
    with pytest.raises(EvidenceIntegrityError, match="missing a required table or column"):
        reopened.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)
    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    with open_ledger_session(store._configuration) as session:
        session.execute("ALTER TABLE raes_ledger_audit RENAME COLUMN lost TO digest")
    lease = reopened.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)
    try:
        assert reopened.admit_execution_generation() == 2
        assert reopened.load_records() == {record.receipt.operation_id: record}
    finally:
        reopened.close()
        lease.close()


# Owner locks and generation fencing


def test_a_lost_owner_lock_ends_the_old_owner_and_frees_the_namespace(database):
    from postgresql_ledger_fixtures import service_session
    from raes_contracts.errors import ConflictError, OperationalError
    from raes_runtime.control_plane_store_postgresql import PostgreSQLControlPlaneStore
    from test_issue_1181_unified_control_plane_mutations import _context

    first, lease = _admitted(database, namespace="fenced")
    context = _context()
    assert first.admit_execution_generation() == 1
    second = PostgreSQLControlPlaneStore(first._configuration)
    with pytest.raises(ConflictError, match="runtime owner"):
        second.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)
    owner_pid = lease._connection.execute("SELECT pg_backend_pid()").fetchone()[0]
    with service_session(database) as admin:
        admin.execute("SELECT pg_terminate_backend(%s, 5000)", (owner_pid,))
    for _ in range(2):
        with pytest.raises(OperationalError, match="ownership has ended"), first._connection():
            pytest.fail("a lost owner reached the ledger")
    replacement = second.admit_runtime(target_scope=context.target_scope, run_scope=context.run_scope)
    try:
        assert second.admit_execution_generation() == 2
        with second._connection():
            pass
    finally:
        second.close()
        replacement.close()
        first.close()
        lease.close()


def test_a_newer_owner_generation_fences_the_current_owner(database):
    from postgresql_ledger_fixtures import service_session
    from raes_contracts.errors import ConflictError

    store, lease = _admitted(database, namespace="generation")
    try:
        assert store.admit_execution_generation() == 1
        with service_session(database) as admin:
            admin.execute("UPDATE generation.raes_ledger_metadata SET value='2' WHERE key='owner-generation'")
        with pytest.raises(ConflictError, match="owner is stale"), store._connection():
            pytest.fail("a stale generation reached the ledger")
    finally:
        store.close()
        lease.close()
