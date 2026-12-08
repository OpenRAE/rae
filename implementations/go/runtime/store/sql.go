package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const ledgerTable = "raes_go_runtime_ledger"

type sqlStore struct {
	connection      *sql.Conn
	queries         ledgerQueries
	closeConnection func() error
	beforeCommit    func(context.Context) error
}

type sqlCells struct {
	tx      *sql.Tx
	queries ledgerQueries
}

type ledgerQueries struct {
	readCell, writeCell, scanCells, removeRange string
}

func newLedgerQueries(table string) ledgerQueries {
	// The engine supplies either the fixed SQLite table or a quoted PostgreSQL identifier.
	return ledgerQueries{
		readCell: "SELECT payload, digest FROM " + table + " WHERE family = $1 AND coordinate = $2",
		writeCell: "INSERT INTO " + table + " (family, coordinate, payload, digest) VALUES ($1, $2, $3, $4) " +
			"ON CONFLICT (family, coordinate) DO UPDATE SET payload = excluded.payload, digest = excluded.digest",
		scanCells:   "SELECT coordinate, payload, digest FROM " + table + " WHERE family = $1 ORDER BY coordinate",
		removeRange: "DELETE FROM " + table + " WHERE family = $1 AND coordinate >= $2 AND coordinate < $3",
	}
}

func (s *sqlStore) transact(ctx context.Context, apply func(cells) error) error {
	return s.withTransaction(ctx, func(rows *sqlCells) error { return apply(rows) })
}

func (s *sqlStore) withTransaction(ctx context.Context, apply func(*sqlCells) error) error {
	tx, err := s.connection.BeginTx(ctx, nil)
	if err != nil {
		return sqlFailure(ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := apply(&sqlCells{tx: tx, queries: s.queries}); err != nil {
		return err
	}
	if s.beforeCommit != nil {
		if err := s.beforeCommit(ctx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return sqlFailure(ctx, err)
	}
	return nil
}

func (s *sqlStore) close() error {
	if s.closeConnection == nil {
		return nil
	}
	return s.closeConnection()
}

func (s *sqlCells) get(ctx context.Context, key cellKey) (cell, bool, error) {
	var out cell
	err := s.tx.QueryRowContext(ctx, s.queries.readCell, key.family, key.id).Scan(&out.data, &out.hash)
	if errors.Is(err, sql.ErrNoRows) {
		return cell{}, false, nil
	}
	if err != nil {
		return cell{}, false, sqlFailure(ctx, err)
	}
	return out, true, nil
}

func (s *sqlCells) put(ctx context.Context, key cellKey, value cell) error {
	if _, err := s.tx.ExecContext(ctx, s.queries.writeCell, key.family, key.id, value.data, value.hash); err != nil {
		return sqlFailure(ctx, err)
	}
	return nil
}

func (s *sqlCells) scan(ctx context.Context, family string, visit func(string, cell) error) error {
	rows, err := s.tx.QueryContext(ctx, s.queries.scanCells, family)
	if err != nil {
		return sqlFailure(ctx, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var value cell
		if err := rows.Scan(&id, &value.data, &value.hash); err != nil {
			return sqlFailure(ctx, err)
		}
		if err := visit(id, value); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return sqlFailure(ctx, err)
	}
	return nil
}

func (s *sqlCells) deleteRange(ctx context.Context, family, first, end string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, s.queries.removeRange, family, first, end)
	if err != nil {
		return 0, sqlFailure(ctx, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, sqlFailure(ctx, err)
	}
	return count, nil
}

func newLedgerTable(table, bytesType string) string {
	return "CREATE TABLE " + table + " (family TEXT NOT NULL, coordinate TEXT NOT NULL, payload " + bytesType +
		" NOT NULL, digest TEXT NOT NULL, PRIMARY KEY (family, coordinate))"
}

func sqlFailure(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	var sqliteError interface{ Code() int }
	if errors.As(err, &sqliteError) {
		switch sqliteError.Code() & 255 {
		case 11, 26:
			return errCorruptStore // SQLITE_CORRUPT and SQLITE_NOTADB.
		case 5, 6:
			return provider.ErrConflict // SQLITE_BUSY and SQLITE_LOCKED.
		}
	}
	var pgError interface{ SQLState() string }
	if errors.As(err, &pgError) {
		state := pgError.SQLState()
		if strings.HasPrefix(state, "XX") || strings.HasPrefix(state, "42") {
			return errCorruptStore
		}
		if state == "40001" || state == "55P03" || state == "40P01" {
			return provider.ErrConflict
		}
	}
	return errUnavailableStore
}

func validateLedger(ctx context.Context, rows cells, meta catalog) error {
	if _, err := loadSnapshot(ctx, rows, meta); err != nil {
		return err
	}
	if _, err := listRecords(ctx, rows, meta); err != nil {
		return err
	}
	if err := scanAudit(ctx, rows, meta, func(provider.AuditEvent) {
		// Admission validates each retained event without delivering it.
	}); err != nil {
		return err
	}
	return scanDecisions(ctx, rows, func(provider.RuntimeDecision) {
		// Admission validates each decision without delivering it.
	})
}

type durableLedger struct {
	*ledger

	lease        *ownerLease
	acquireOwner func(context.Context) (*leaseResources, error)
}

type leaseResources struct {
	check func(context.Context) error
	open  func(context.Context) (storage, error)
	close func() error
}

type ownerLease struct {
	store     *durableLedger
	resources *leaseResources
	closed    atomic.Bool
	target    string
}

var errOwnerLost = fault.New(fault.Operational, "runtime-store-owner-lost", nil)

//nolint:ireturn // The runtime composes the provider's ownership lease.
func (s *durableLedger) Acquire(ctx context.Context, target string) (provider.OwnerLease, error) {
	if !validTarget(target) {
		return nil, errInvalidScope
	}
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()
	if s.lease != nil || s.closed {
		return nil, provider.ErrConflict
	}
	resources, err := s.acquireOwner(ctx)
	if err != nil {
		return nil, err
	}
	lease := &ownerLease{store: s, resources: resources, target: target}
	s.lease, s.open, s.checkOwner = lease, resources.open, lease.check
	return lease, nil
}

func (s *durableLedger) MatchesOwner(lease provider.OwnerLease) bool {
	owner, ok := lease.(*ownerLease)
	return ok && owner != nil && owner.store == s && !owner.Closed()
}

func (s *durableLedger) AdmitRuntime(ctx context.Context, target, run string) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	ownsTarget := s.lease != nil && !s.lease.Closed() && s.lease.target == target
	s.release()
	if !ownsTarget {
		return errOwnerRequired
	}
	return s.admit(ctx, target, run, true)
}

func (l *ownerLease) AssertOwner() error {
	// The provider interface has no context. Keep it bounded independently
	// of the control plane's outer supervision budget.
	ctx, cancel := context.WithTimeout(context.Background(), defaultStoreTimeout)
	defer cancel()
	if err := l.store.acquire(ctx); err != nil {
		return err
	}
	defer l.store.release()
	return l.check(ctx)
}

func (l *ownerLease) check(ctx context.Context) error {
	if l.Closed() {
		return errOwnerLost
	}
	return l.resources.check(ctx)
}
func (l *ownerLease) Closed() bool { return l.closed.Load() }

func (l *ownerLease) Close() error {
	s := l.store
	if err := s.acquire(context.Background()); err != nil {
		return err
	}
	defer s.release()
	if l.Closed() {
		return nil
	}
	if !s.closed && s.engine != nil {
		if err := s.engine.close(); err != nil {
			return err
		}
	}
	if err := l.resources.close(); err != nil {
		return err
	}
	s.closed = true
	l.closed.Store(true)
	return nil
}
