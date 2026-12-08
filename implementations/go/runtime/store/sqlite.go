package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"

	_ "modernc.org/sqlite" // Registers the SQLite database/sql driver.
)

const (
	defaultStoreTimeout = 2 * time.Second
	sqliteApplicationID = 1380013395
	walJournalMode      = "wal"
	setWALJournal       = "PRAGMA journal_mode=WAL"
)

// NewSQLite prepares the private directory-based SQLite store.
//
//nolint:ireturn // The runtime composes the durable provider interface.
func NewSQLite(directory string) (DurableStore, error) {
	return newSQLite(directory, true, false)
}

func newSQLite(directory string, create, strict bool) (*durableLedger, error) {
	path, err := storeDirectory(directory)
	if err != nil {
		return nil, err
	}
	identity := provider.LedgerIdentity{Kind: "local-ledger", Coordinates: []any{filepath.Join(path, databaseName)}}
	if _, err := provider.RuntimeStoreDigest(identity); err != nil {
		return nil, errInvalidScope
	}
	return &durableLedger{ledger: newLedger(identity, true), acquireOwner: func(ctx context.Context) (*leaseResources, error) {
		owner, err := acquireLocal(ctx, path, create, strict)
		if err != nil {
			return nil, err
		}
		return &leaseResources{open: owner.open, check: owner.check, close: owner.close}, nil
	}}, nil
}

//nolint:ireturn // Admission opens the configured backend behind the storage boundary.
func (l *localOwner) open(ctx context.Context) (storage, error) {
	info, err := inspectedFile(l.root, databaseName, true)
	if err != nil {
		return nil, err
	}
	if info == nil {
		if !l.create {
			return nil, errUnavailableStore
		}
		if initializeErr := l.initialize(ctx); initializeErr != nil {
			return nil, initializeErr
		}
		info, err = inspectedFile(l.root, databaseName, false)
		if err != nil || info == nil {
			return nil, errUnavailableStore
		}
	}
	l.dbID = info
	connection, err := openSQLite(ctx, filepath.Join(l.path, databaseName), "rw")
	if err != nil {
		return nil, err
	}
	if err := l.validateConnection(ctx, connection); err != nil {
		_ = connection.close()
		return nil, err
	}
	connection.beforeCommit = l.check
	return connection, nil
}

func (l *localOwner) validateConnection(ctx context.Context, conn *sqlStore) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	if err := validateSQLite(ctx, conn); err != nil {
		return err
	}
	var mode string
	if err := conn.connection.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return sqlFailure(ctx, err)
	}
	if mode != walJournalMode {
		return errCorruptStore
	}
	return nil
}

func sqliteURI(path, mode string) string {
	name := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(2000)", "synchronous(FULL)", "foreign_keys(ON)", "trusted_schema(OFF)"}}
	if mode == "ro" {
		// Restore admits only a standalone backup with no journal sidecars.
		query.Set("immutable", "1")
	} else {
		query.Set("_txlock", "immediate")
	}
	name.RawQuery = query.Encode()
	return name.String()
}

func openSQLite(ctx context.Context, path, mode string) (*sqlStore, error) {
	db, err := sql.Open("sqlite", sqliteURI(path, mode))
	if err != nil {
		return nil, errUnavailableStore
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, sqlFailure(ctx, err)
	}
	return &sqlStore{connection: conn, queries: newLedgerQueries(ledgerTable), closeConnection: func() error {
		if err := errors.Join(conn.Close(), db.Close()); err != nil && !errors.Is(err, sql.ErrConnDone) {
			return errUnavailableStore
		}
		return nil
	}}, nil
}

func validateSQLite(ctx context.Context, conn *sqlStore) error {
	var id int
	if err := conn.connection.QueryRowContext(ctx, "PRAGMA application_id").Scan(&id); err != nil {
		return sqlFailure(ctx, err)
	}
	if id != sqliteApplicationID {
		return errUnsupportedFormat
	}
	var version int
	if err := conn.connection.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return sqlFailure(ctx, err)
	}
	if version != formatVersion {
		return errUnsupportedFormat
	}
	var result string
	if err := conn.connection.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return sqlFailure(ctx, err)
	}
	if result != "ok" {
		return errCorruptStore
	}
	var ddl string
	err := conn.connection.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name=$1 AND type='table'", ledgerTable).Scan(&ddl)
	if err != nil || ddl != newLedgerTable(ledgerTable, "BLOB")+" STRICT" {
		return errCorruptStore
	}
	return nil
}

func (l *localOwner) initialize(ctx context.Context) error {
	if err := verifySidecars(l.root, databaseName, false); err != nil {
		return err
	}
	name := ".new-ledger-" + rand.Text()
	file, err := l.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, privateFile)
	if err != nil {
		return errUnavailableStore
	}
	defer func() { _ = l.root.Remove(name) }()
	if closeErr := file.Close(); closeErr != nil {
		return errUnavailableStore
	}
	conn, err := openSQLite(ctx, filepath.Join(l.path, name), "rw")
	if err != nil {
		return err
	}
	err = initializeSQLite(ctx, conn)
	if closeErr := conn.close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if err := verifySidecars(l.root, name, false); err != nil {
		return err
	}
	if err := syncFile(l.root, name); err != nil {
		return err
	}
	if err := l.check(ctx); err != nil {
		return err
	}
	if existing, err := inspectedFile(l.root, databaseName, false); err != nil || existing != nil {
		return provider.ErrConflict
	}
	if err := l.root.Rename(name, databaseName); err != nil {
		return errUnavailableStore
	}
	return syncDirectory(l.dir)
}

func initializeSQLite(ctx context.Context, conn *sqlStore) error {
	var mode string
	if err := conn.connection.QueryRowContext(ctx, setWALJournal).Scan(&mode); err != nil {
		return sqlFailure(ctx, err)
	}
	if mode != walJournalMode {
		return errUnavailableStore
	}
	return conn.withTransaction(ctx, func(rows *sqlCells) error {
		tx := rows.tx
		for _, statement := range []string{"PRAGMA application_id=1380013395", "PRAGMA user_version=1", newLedgerTable(ledgerTable, "BLOB") + " STRICT"} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return sqlFailure(ctx, err)
			}
		}
		return writeCatalog(ctx, rows, catalog{Version: formatVersion})
	})
}

func syncFile(root *os.Root, name string) error {
	file, err := root.Open(name)
	if err != nil {
		return errUnavailableStore
	}
	err = errors.Join(file.Sync(), file.Close())
	if err != nil {
		return errUnavailableStore
	}
	return nil
}
