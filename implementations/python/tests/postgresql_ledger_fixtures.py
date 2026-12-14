"""Disposable PostgreSQL ledger databases for the hosted integration tests.

The CI service container provides one `rae_ledger` database. Each test gets its
own database so that tests on parallel workers never share ledger tables or the
single-owner advisory lock, which PostgreSQL scopes to one database.
"""

import os
from collections.abc import Iterator
from contextlib import contextmanager
from uuid import uuid4

_SERVICE_DATABASE = "rae_ledger"


def ledger_configuration(database: str):
    """Return the store configuration for one database on the CI service."""

    from pydantic import SecretStr
    from raes_runtime.control_plane_store_postgresql import PostgreSQLStoreConfiguration

    # Disposable fixture credentials; no production data or identities.
    return PostgreSQLStoreConfiguration(
        host=os.environ["RAES_TEST_PG_HOST"],
        port=int(os.environ.get("RAES_TEST_PG_PORT", "5432")),
        database=database,
        user="rae_ledger",
        password=SecretStr("integration-only"),
        sslmode="disable",
    )


def service_session(database: str = _SERVICE_DATABASE):
    """Open an administrative ledger session on the CI service, outside any store."""

    from raes_runtime.control_plane_store_postgresql_session import open_ledger_session

    return open_ledger_session(ledger_configuration(database))


@contextmanager
def disposable_ledger_database() -> Iterator[str]:
    """Create one empty ledger database and drop it after the test."""

    from pg8000.native import identifier

    database = f"{_SERVICE_DATABASE}_{uuid4().hex}"
    with service_session() as session:
        session.execute(f"CREATE DATABASE {identifier(database)}")
    try:
        yield database
    finally:
        with service_session() as session:
            # A crashed child process can leave a session open until the server
            # sees the closed socket. End every session before the drop.
            session.execute(
                "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = %s AND pid <> pg_backend_pid()",
                (database,),
            )
            session.execute(f"DROP DATABASE IF EXISTS {identifier(database)}")
