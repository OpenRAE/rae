// Package store supplies the runtime control-plane stores and offline maintenance.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	formatVersion = 1
	maxGeneration = 1<<53 - 1
	durableDepth  = 128
	maxCellBytes  = 64 << 20

	metaFamily     = "metadata"
	metaID         = "ledger"
	snapshotFamily = "snapshot"
	snapshotID     = "current"
	recordFamily   = "operation"
	claimFamily    = "claim"
	auditFamily    = "audit"
	decisionFamily = "decision"
)

// DurableStore supplies a store and the lease provider for that same store.
type DurableStore interface {
	provider.AtomicStore
	provider.LeaseProvider
	MatchesOwner(lease provider.OwnerLease) bool
}

type catalog struct {
	Version       int    `json:"version"`
	Target        string `json:"target"`
	Run           string `json:"run"`
	Revision      int64  `json:"revision"`
	Generation    int64  `json:"generation"`
	AuditSequence int64  `json:"audit_sequence"`
	Stopped       bool   `json:"stopped"`
}

type cellKey struct{ family, id string }

type cell struct {
	data []byte
	hash string
}

type cells interface {
	get(ctx context.Context, key cellKey) (cell, bool, error)
	put(ctx context.Context, key cellKey, value cell) error
	scan(ctx context.Context, family string, visit func(string, cell) error) error
	deleteRange(ctx context.Context, family, first, end string) (int64, error)
}

type storage interface {
	transact(ctx context.Context, apply func(cells) error) error
	close() error
}

type ledger struct {
	gate         chan struct{}
	engine       storage
	identity     provider.LedgerIdentity
	capabilities provider.Capabilities
	open         func(context.Context) (storage, error)
	checkOwner   func(context.Context) error
	target, run  string
	closed       bool
}

var (
	runIdentifier        = regexp.MustCompile(`^run:[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	memoryIdentity       atomic.Int64 //nolint:gochecknoglobals // Memory ledger identities must be unique within the process.
	errUnsupportedFormat = fault.New(fault.EvidenceIntegrity, "runtime-store-format-unsupported", nil)
	errCorruptStore      = fault.New(fault.EvidenceIntegrity, "runtime-store-integrity", nil)
	errUnavailableStore  = fault.New(fault.Operational, "runtime-store-unavailable", nil)
	errScopeConflict     = fault.New(fault.Conflict, "runtime-store-scope-conflict", nil)
	errInvalidScope      = fault.New(fault.InvalidInput, "runtime-store-scope-invalid", nil)
	errOwnerRequired     = fault.New(fault.Conflict, "runtime-store-owner-required", nil)
)

// NewMemory creates an independent in-process runtime store.
//
//nolint:ireturn // The runtime composes the provider interface.
func NewMemory() provider.AtomicStore {
	s := newLedger(provider.LedgerIdentity{Kind: "in-memory-ledger", Coordinates: []any{memoryIdentity.Add(1)}}, false)
	s.engine = &memory{data: make(map[cellKey]cell)}
	return s
}

func newLedger(identity provider.LedgerIdentity, durable bool) *ledger {
	facts := []profile.Capability{profile.StoreAtomicClaims, profile.StoreAtomicTerminal, profile.StoreRevisionCAS, profile.StoreAudit, profile.StoreScopeBound}
	if durable {
		facts = append(facts, profile.StoreDurable, profile.StoreOwnerLease)
	} else {
		facts = append(facts, profile.StoreEphemeral)
	}
	capabilities, _ := profile.NewStoreCapabilities(facts)
	return &ledger{gate: make(chan struct{}, 1), identity: identity, capabilities: capabilities}
}

func (s *ledger) Identity() provider.LedgerIdentity {
	return provider.LedgerIdentity{Kind: s.identity.Kind, Coordinates: slices.Clone(s.identity.Coordinates)}
}
func (s *ledger) Capabilities() provider.Capabilities { return s.capabilities }

func (s *ledger) acquire(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			s.release()
			return err
		}
		return nil
	}
}
func (s *ledger) release() { <-s.gate }

func (s *ledger) AdmitRuntime(ctx context.Context, target, run string) error {
	return s.admit(ctx, target, run, true)
}

func (s *ledger) admit(ctx context.Context, target, run string, bind bool) error {
	if !validTarget(target) || !runIdentifier.MatchString(run) {
		return errInvalidScope
	}
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer s.release()
	if s.closed || s.target != "" {
		return provider.ErrConflict
	}
	if s.checkOwner != nil {
		if err := s.checkOwner(ctx); err != nil {
			return err
		}
	}
	if err := s.openEngine(ctx); err != nil {
		return err
	}
	if err := s.engine.transact(ctx, func(rows cells) error {
		return bindCatalog(ctx, rows, target, run, bind, s.open != nil)
	}); err != nil {
		return s.releaseFailedAdmission(err)
	}
	s.target, s.run = target, run
	return nil
}

func (s *ledger) releaseFailedAdmission(admissionErr error) error {
	if s.open == nil {
		return admissionErr
	}
	if err := s.engine.close(); err != nil {
		return errors.Join(admissionErr, err)
	}
	s.engine = nil
	return admissionErr
}

func (s *ledger) openEngine(ctx context.Context) error {
	if s.engine != nil {
		return nil
	}
	if s.open == nil {
		return errOwnerRequired
	}
	var err error
	s.engine, err = s.open(ctx)
	return err
}

func bindCatalog(ctx context.Context, rows cells, target, run string, bind, durable bool) error {
	meta, found, err := readCatalog(ctx, rows)
	if err != nil {
		return err
	}
	if !found && durable {
		return errCorruptStore
	}
	if meta.Target == target && meta.Run == run {
		return validateLedger(ctx, rows, meta)
	}
	if meta.Target != "" || !bind {
		return errScopeConflict
	}
	if err := validateLedger(ctx, rows, meta); err != nil {
		return err
	}
	meta.Version, meta.Target, meta.Run = formatVersion, target, run
	return writeCatalog(ctx, rows, meta)
}

func validTarget(target string) bool {
	name, ok := strings.CutPrefix(target, "target:")
	return ok && name != "" && utf8.ValidString(target) && utf8.RuneCountInString(target) <= 256 &&
		!strings.ContainsRune(target, 0)
}

func (s *ledger) withState(ctx context.Context, use func(cells, catalog) error) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer s.release()
	if s.closed || s.engine == nil || s.target == "" {
		return errOwnerRequired
	}
	if s.checkOwner != nil {
		if err := s.checkOwner(ctx); err != nil {
			return err
		}
	}
	return s.engine.transact(ctx, func(rows cells) error {
		meta, found, err := readCatalog(ctx, rows)
		if err != nil {
			return err
		}
		if !found || meta.Target != s.target || meta.Run != s.run {
			return errCorruptStore
		}
		return use(rows, meta)
	})
}

func (s *ledger) Close() error {
	if err := s.acquire(context.Background()); err != nil {
		return err
	}
	defer s.release()
	if s.closed {
		return nil
	}
	if s.engine != nil {
		if err := s.engine.close(); err != nil {
			return err
		}
	}
	s.closed = true
	return nil
}

func encode(data []byte) (cell, error) {
	if _, err := ingress.Parse(data, ingress.Limits{MaxBytes: maxCellBytes, MaxDepth: durableDepth}, ingress.Object); err != nil {
		return cell{}, fault.New(fault.InvalidInput, "runtime-store-payload-invalid", nil)
	}
	return cell{data: bytes.Clone(data), hash: digest.SHA256(data)}, nil
}

func check(entry cell) error {
	if len(entry.data) > maxCellBytes || digest.SHA256(entry.data) != entry.hash {
		return errCorruptStore
	}
	if _, err := ingress.Parse(entry.data, ingress.Limits{MaxBytes: maxCellBytes, MaxDepth: durableDepth}, ingress.Object); err != nil {
		return errCorruptStore
	}
	return nil
}

func putValue(ctx context.Context, rows cells, key cellKey, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fault.New(fault.InvalidInput, "runtime-store-payload-invalid", nil)
	}
	return putEncoded(ctx, rows, key, raw)
}

func putEncoded(ctx context.Context, rows cells, key cellKey, raw []byte) error {
	entry, err := encode(raw)
	if err != nil {
		return err
	}
	return rows.put(ctx, key, entry)
}

func readValue(ctx context.Context, rows cells, key cellKey, value any) (bool, error) {
	entry, found, err := rows.get(ctx, key)
	if err != nil || !found {
		return false, err
	}
	return true, decodeValue(entry, value)
}

func decodeValue(entry cell, value any) error {
	if err := check(entry); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(entry.data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return errCorruptStore
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errCorruptStore
	}
	return nil
}

func readCatalog(ctx context.Context, rows cells) (catalog, bool, error) {
	entry, found, err := rows.get(ctx, cellKey{metaFamily, metaID})
	if err != nil || !found {
		return catalog{}, found, err
	}
	var meta catalog
	if decodeErr := decodeValue(entry, &meta); decodeErr != nil {
		return catalog{}, true, decodeErr
	}
	canonical, err := json.Marshal(meta)
	if err != nil || !bytes.Equal(entry.data, canonical) {
		return catalog{}, true, errCorruptStore
	}
	if meta.Version != formatVersion {
		return catalog{}, true, errUnsupportedFormat
	}
	if (meta.Target == "") != (meta.Run == "") || (meta.Target != "" && (!validTarget(meta.Target) || !runIdentifier.MatchString(meta.Run))) ||
		meta.Revision < 0 || meta.Generation < 0 || meta.Generation > maxGeneration || meta.AuditSequence < 0 {
		return catalog{}, true, errCorruptStore
	}
	return meta, true, nil
}

func writeCatalog(ctx context.Context, rows cells, meta catalog) error {
	return putValue(ctx, rows, cellKey{metaFamily, metaID}, meta)
}

type memory struct{ data map[cellKey]cell }
type memoryTransaction struct{ base, changes map[cellKey]cell }

func (m *memory) transact(ctx context.Context, apply func(cells) error) error {
	tx := &memoryTransaction{base: m.data, changes: make(map[cellKey]cell)}
	if err := apply(tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for key, value := range tx.changes {
		if value.data == nil {
			delete(m.data, key)
		} else {
			m.data[key] = value
		}
	}
	return nil
}
func (*memory) close() error { return nil }
func (m *memoryTransaction) get(_ context.Context, key cellKey) (cell, bool, error) {
	if value, ok := m.changes[key]; ok {
		return value, value.data != nil, nil
	}
	value, ok := m.base[key]
	return value, ok, nil
}
func (m *memoryTransaction) put(_ context.Context, key cellKey, value cell) error {
	m.changes[key] = value
	return nil
}
func (m *memoryTransaction) scan(ctx context.Context, family string, visit func(string, cell) error) error {
	keys := make(map[string]bool)
	for key := range m.base {
		if key.family == family {
			keys[key.id] = true
		}
	}
	for key := range m.changes {
		if key.family == family {
			keys[key.id] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		value, found, _ := m.get(ctx, cellKey{family, key})
		if !found {
			continue
		}
		if err := visit(key, value); err != nil {
			return err
		}
	}
	return nil
}

func (m *memoryTransaction) deleteRange(ctx context.Context, family, first, end string) (int64, error) {
	var deleted int64
	err := m.scan(ctx, family, func(id string, _ cell) error {
		if id >= first && id < end {
			// Sealed cells always have data. An empty cell records a deletion.
			m.changes[cellKey{family, id}] = cell{}
			deleted++
		}
		return nil
	})
	return deleted, err
}

var snapshotValidator = sync.OnceValues(newSnapshotValidator) //nolint:gochecknoglobals // The immutable validator is shared across stores.
