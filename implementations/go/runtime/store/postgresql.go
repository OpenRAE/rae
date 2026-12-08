package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const defaultPGNamespace = "public"

type postgresql struct {
	driver                    *pgx.ConnConfig
	namespace                 string
	queries                   ledgerQueries
	createSchema, createTable string
	lock                      int64
}

// NewPostgreSQL prepares a store in an explicitly initialized PostgreSQL namespace.
//
//nolint:ireturn // The runtime composes the durable provider interface.
func NewPostgreSQL(config PostgreSQLConfig, password string) (DurableStore, error) {
	resolved, backend, err := newPostgreSQL(config, password)
	if err != nil {
		return nil, err
	}
	coordinates := []any{resolved.Host, int(resolved.Port), resolved.Database, resolved.User}
	if resolved.Namespace != "" {
		coordinates = append(coordinates, resolved.Namespace)
	}
	s := newLedger(provider.LedgerIdentity{Kind: "postgresql-ledger", Coordinates: coordinates}, true)
	return &durableLedger{ledger: s, acquireOwner: backend.acquire}, nil
}

func newPostgreSQL(config PostgreSQLConfig, password string) (PostgreSQLConfig, *postgresql, error) {
	resolved, driver, err := postgresqlOptions(config, password)
	if err != nil {
		return PostgreSQLConfig{}, nil, err
	}
	namespace := resolved.Namespace
	if namespace == "" {
		namespace = defaultPGNamespace
	}
	hash := sha256.Sum256([]byte("raes-go-store:owner/v1\x00" + namespace))
	lock := int64(binary.BigEndian.Uint64(hash[:8]) & (1<<63 - 1))
	table := pgx.Identifier{namespace, ledgerTable}.Sanitize()
	return resolved, &postgresql{
		driver: driver, namespace: namespace, lock: lock, queries: newLedgerQueries(table),
		createSchema: "CREATE SCHEMA IF NOT EXISTS " + pgx.Identifier{namespace}.Sanitize(),
		createTable:  newLedgerTable(table, "BYTEA"),
	}, nil
}

func (p *postgresql) open(ctx context.Context) (*sqlStore, error) {
	db := stdlib.OpenDB(*p.driver)
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, sqlFailure(ctx, err)
	}
	return &sqlStore{connection: conn, queries: p.queries, closeConnection: func() error {
		closeErr := conn.Close()
		if errors.Is(closeErr, sql.ErrConnDone) {
			closeErr = nil
		}
		if err := errors.Join(closeErr, db.Close()); err != nil {
			return errUnavailableStore
		}
		return nil
	}}, nil
}

func (p *postgresql) acquire(ctx context.Context) (*leaseResources, error) {
	store, err := p.open(ctx)
	if err != nil {
		return nil, err
	}
	var acquired bool
	if err := store.connection.QueryRowContext(ctx, "SELECT pg_catalog.pg_try_advisory_lock($1)", p.lock).Scan(&acquired); err != nil {
		_ = store.close()
		return nil, sqlFailure(ctx, err)
	}
	if !acquired {
		_ = store.close()
		return nil, provider.ErrConflict
	}
	return &leaseResources{
		check: func(ctx context.Context) error { return p.checkLock(ctx, store.connection) },
		open: func(ctx context.Context) (storage, error) {
			if err := p.validate(ctx, store.connection); err != nil {
				return nil, err
			}
			return &sqlStore{connection: store.connection, queries: store.queries}, nil
		},
		close: store.close,
	}, nil
}

func (p *postgresql) checkLock(ctx context.Context, conn *sql.Conn) error {
	const query = "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_locks WHERE locktype='advisory' AND pid=pg_catalog.pg_backend_pid() " +
		"AND classid::bigint=$1 AND objid::bigint=$2 AND objsubid=1 AND granted)"
	var owned bool
	if err := conn.QueryRowContext(ctx, query, p.lock>>32, p.lock&0xffffffff).Scan(&owned); err != nil || !owned {
		return errOwnerLost
	}
	return nil
}

type postgresCatalog interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (p *postgresql) validate(ctx context.Context, conn postgresCatalog) error {
	const query = "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace " +
		"WHERE n.nspname=$1 AND c.relname=$2 AND c.relkind='r' AND c.relpersistence='p' AND " +
		"(SELECT pg_catalog.string_agg(a.attname || ':' || pg_catalog.format_type(a.atttypid,a.atttypmod),',' ORDER BY a.attnum) " +
		"FROM pg_catalog.pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attnotnull) " +
		"='family:text,coordinate:text,payload:bytea,digest:text' AND " +
		"EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=c.oid AND k.contype='p' " +
		"AND pg_catalog.pg_get_constraintdef(k.oid)='PRIMARY KEY (family, coordinate)'))"
	var valid bool
	if err := conn.QueryRowContext(ctx, query, p.namespace, ledgerTable).Scan(&valid); err != nil {
		return sqlFailure(ctx, err)
	}
	if !valid {
		return errUnsupportedFormat
	}
	return nil
}

// InitializePostgreSQL creates a Go ledger in the configured PostgreSQL namespace.
func InitializePostgreSQL(ctx context.Context, config PostgreSQLConfig, password string) error {
	_, backend, err := newPostgreSQL(config, password)
	if err != nil {
		return err
	}
	store, err := backend.open(ctx)
	if err != nil {
		return err
	}
	initErr := store.withTransaction(ctx, func(rows *sqlCells) error {
		return backend.initialize(ctx, rows.tx, rows)
	})
	return errors.Join(initErr, store.close())
}

func (p *postgresql) initialize(ctx context.Context, tx *sql.Tx, rows cells) error {
	var acquired bool
	if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.pg_try_advisory_xact_lock($1)", p.lock).Scan(&acquired); err != nil {
		return sqlFailure(ctx, err)
	}
	if !acquired {
		return provider.ErrConflict
	}
	created, err := p.prepareSchema(ctx, tx)
	if err != nil {
		return err
	}
	if created {
		return writeCatalog(ctx, rows, catalog{Version: formatVersion})
	}
	meta, found, err := readCatalog(ctx, rows)
	if err != nil {
		return err
	}
	if !found {
		return errCorruptStore
	}
	return validateLedger(ctx, rows, meta)
}

func (p *postgresql) prepareSchema(ctx context.Context, tx *sql.Tx) (bool, error) {
	const exists = "SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace " +
		"WHERE n.nspname=$1 AND c.relname=$2)"
	var present bool
	if err := tx.QueryRowContext(ctx, exists, p.namespace, ledgerTable).Scan(&present); err != nil {
		return false, sqlFailure(ctx, err)
	}
	if present {
		return false, p.validate(ctx, tx)
	}
	if err := tx.QueryRowContext(ctx, exists, p.namespace, "raes_ledger_metadata").Scan(&present); err != nil {
		return false, sqlFailure(ctx, err)
	}
	if present {
		return false, errUnsupportedFormat
	}
	if p.namespace != defaultPGNamespace {
		if _, err := tx.ExecContext(ctx, p.createSchema); err != nil {
			return false, sqlFailure(ctx, err)
		}
	}
	if _, err := tx.ExecContext(ctx, p.createTable); err != nil {
		return false, sqlFailure(ctx, err)
	}
	return true, p.validate(ctx, tx)
}
