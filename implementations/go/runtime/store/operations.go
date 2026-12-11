package store

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type claimPointer struct {
	Operation string `json:"operation"`
}

func operationID(record provider.OperationRecord) string {
	id, _ := record.Receipt().OperationId.Value()
	return id
}

func inScope(meta catalog, context provider.OperationAdmissionContext) bool {
	return context.TargetScope == meta.Target && context.RunScope == meta.Run
}

func claimKey(identity provider.ClaimIdentity) cellKey {
	encoded := strconv.Quote(identity.ActorID) + ":" + strconv.Quote(identity.OperationKind) + ":" + strconv.Quote(identity.IdempotencyKey)
	return cellKey{claimFamily, digest.SHA256([]byte(encoded))}
}

//nolint:ireturn // Only the provider can decode and construct records.
func decodedRecord(entry cell, id string, meta catalog) (provider.OperationRecord, error) {
	if err := check(entry); err != nil {
		return nil, err
	}
	record, err := provider.DecodeOperationRecord(entry.data)
	if err != nil || operationID(record) != id || !inScope(meta, record.AdmissionContext()) {
		return nil, errCorruptStore
	}
	return record, nil
}

//nolint:ireturn // The record may be absent.
func recordByID(ctx context.Context, rows cells, meta catalog, id string) (provider.OperationRecord, error) {
	entry, found, err := rows.get(ctx, cellKey{recordFamily, id})
	if err != nil || !found {
		return nil, err
	}
	return decodedRecord(entry, id, meta)
}

//nolint:ireturn // The record may be absent.
func findClaim(ctx context.Context, rows cells, meta catalog, identity provider.ClaimIdentity) (provider.OperationRecord, error) {
	if identity.IdempotencyKey == "" {
		return nil, nil //nolint:nilnil // An absent retry key cannot identify an existing claim.
	}
	var pointer claimPointer
	found, err := readValue(ctx, rows, claimKey(identity), &pointer)
	if err != nil || !found {
		return nil, err
	}
	record, err := recordByID(ctx, rows, meta, pointer.Operation)
	if err != nil {
		return nil, err
	}
	if record == nil || record.ClaimIdentity() != identity {
		return nil, errCorruptStore
	}
	return record, nil
}

func persistRecord(ctx context.Context, rows cells, meta catalog, record provider.OperationRecord) error {
	if record == nil || !inScope(meta, record.AdmissionContext()) {
		return errScopeConflict
	}
	id := operationID(record)
	if err := putClaim(ctx, rows, meta, record.ClaimIdentity(), id); err != nil {
		return err
	}
	if err := putEncoded(ctx, rows, cellKey{recordFamily, id}, record.JSON()); err != nil {
		return err
	}
	return appendOperationChange(ctx, rows, id)
}

func putClaim(ctx context.Context, rows cells, meta catalog, claim provider.ClaimIdentity, id string) error {
	if claim.IdempotencyKey == "" {
		return nil
	}
	current, err := findClaim(ctx, rows, meta, claim)
	if err != nil {
		return err
	}
	if current == nil {
		return putValue(ctx, rows, claimKey(claim), claimPointer{Operation: id})
	}
	if operationID(current) != id {
		return provider.ErrIdempotencyConflict
	}
	return nil
}

func listRecords(ctx context.Context, rows cells, meta catalog) (map[string]provider.OperationRecord, error) {
	out := make(map[string]provider.OperationRecord)
	claims := make(map[string]string)
	err := rows.scan(ctx, recordFamily, func(id string, entry cell) error {
		record, err := decodedRecord(entry, id, meta)
		if err != nil {
			return err
		}
		out[id] = record
		identity := record.ClaimIdentity()
		if identity.IdempotencyKey != "" {
			key := claimKey(identity).id
			if claims[key] != "" {
				return errCorruptStore
			}
			claims[key] = id
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rows.scan(ctx, claimFamily, func(id string, entry cell) error {
		var pointer claimPointer
		if decodeErr := decodeValue(entry, &pointer); decodeErr != nil || pointer.Operation == "" || pointer.Operation != claims[id] {
			return errCorruptStore
		}
		delete(claims, id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(claims) != 0 {
		return nil, errCorruptStore
	}
	return out, nil
}

func (s *ledger) LoadRecords(ctx context.Context) (map[string]provider.OperationRecord, error) {
	var out map[string]provider.OperationRecord
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		var err error
		out, err = listRecords(ctx, rows, meta)
		return err
	})
	return out, err
}

func (s *ledger) SaveRecord(ctx context.Context, record provider.OperationRecord) error {
	if record == nil {
		return provider.ErrConflict
	}
	return s.withState(ctx, func(rows cells, meta catalog) error {
		if !inScope(meta, record.AdmissionContext()) {
			return errScopeConflict
		}
		old, err := recordByID(ctx, rows, meta, operationID(record))
		if err != nil {
			return err
		}
		if old == nil {
			return admitNewRecord(ctx, rows, meta, record, provider.ClaimOptions{})
		}
		if err := provider.ValidateOperationTransition(old, record); err != nil {
			return err
		}
		if provider.RecordsEqual(old, record) {
			return nil
		}
		return persistRecord(ctx, rows, meta, record)
	})
}

//nolint:ireturn // The store returns the provider-owned sealed record.
func (s *ledger) FindByIdempotency(ctx context.Context, key string, scope *provider.OperationAdmissionContext) (provider.OperationRecord, error) {
	if scope == nil {
		return nil, errInvalidScope
	}
	identity, err := provider.IdempotencyClaimIdentity(*scope, key)
	if err != nil {
		return nil, err
	}
	var out provider.OperationRecord
	err = s.withState(ctx, func(rows cells, meta catalog) error {
		if !inScope(meta, *scope) {
			return errScopeConflict
		}
		var lookupErr error
		out, lookupErr = findClaim(ctx, rows, meta, identity)
		return lookupErr
	})
	return out, err
}

//nolint:ireturn // The store returns the provider-owned sealed record.
func (s *ledger) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if candidate == nil {
		return nil, provider.ErrConflict
	}
	var out provider.OperationRecord
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		record, err := claimRecord(ctx, rows, meta, candidate, options)
		out = record
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

//nolint:ireturn // The store returns the provider-owned sealed record.
func claimRecord(ctx context.Context, rows cells, meta catalog, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if !inScope(meta, candidate.AdmissionContext()) {
		return nil, errScopeConflict
	}
	incumbent, err := findClaim(ctx, rows, meta, candidate.ClaimIdentity())
	if err != nil {
		return nil, err
	}
	if incumbent != nil {
		if replayErr := provider.ValidateIdempotencyReplay(incumbent, candidate, options.LegacyRequestFingerprint); replayErr != nil {
			return nil, replayErr
		}
		return incumbent, nil
	}
	old, err := recordByID(ctx, rows, meta, operationID(candidate))
	if err != nil {
		return nil, err
	}
	if old != nil {
		if provider.RecordsEqual(old, candidate) {
			return old, nil
		}
		return nil, provider.ErrConflict
	}
	if err := admitNewRecord(ctx, rows, meta, candidate, options); err != nil {
		return nil, err
	}
	return candidate, nil
}

func admitNewRecord(ctx context.Context, rows cells, meta catalog, candidate provider.OperationRecord, options provider.ClaimOptions) error {
	existing, err := listRecords(ctx, rows, meta)
	if err != nil {
		return err
	}
	// The provider admission predicate needs the revision and the retained claims.
	state := provider.ClaimState{
		Snapshot: provider.SnapshotState{Revision: meta.Revision},
		Records:  slices.Collect(maps.Values(existing)), EffectAdmissionStopped: meta.Stopped,
	}
	if err := provider.ValidateNewClaim(candidate, state, options); err != nil {
		return err
	}
	return persistRecord(ctx, rows, meta, candidate)
}

func (s *ledger) LoadRuntimeDecisions(ctx context.Context) ([]provider.RuntimeDecision, error) {
	var out []provider.RuntimeDecision
	err := s.withState(ctx, func(rows cells, _ catalog) error {
		return scanDecisions(ctx, rows, func(d provider.RuntimeDecision) { out = append(out, d) })
	})
	return out, err
}

//nolint:ireturn // Only the provider can decode a sealed runtime decision.
func decodeDecision(entry cell, id string) (provider.RuntimeDecision, error) {
	if err := check(entry); err != nil {
		return nil, err
	}
	decision, err := provider.DecodeRuntimeDecision(entry.data)
	if err != nil || decision.ID() != id {
		return nil, errCorruptStore
	}
	return decision, nil
}

func scanDecisions(ctx context.Context, rows cells, visit func(provider.RuntimeDecision)) error {
	return rows.scan(ctx, decisionFamily, func(id string, entry cell) error {
		decision, err := decodeDecision(entry, id)
		if err != nil {
			return err
		}
		visit(decision)
		return nil
	})
}

func (s *ledger) ClaimRuntimeDecision(ctx context.Context, candidate provider.RuntimeDecision) (bool, error) {
	if candidate == nil {
		return false, provider.ErrConflict
	}
	inserted := false
	err := s.withState(ctx, func(rows cells, _ catalog) error {
		key := cellKey{decisionFamily, candidate.ID()}
		entry, found, err := rows.get(ctx, key)
		if err != nil {
			return err
		}
		if found {
			existing, err := decodeDecision(entry, key.id)
			if err != nil {
				return err
			}
			return provider.ValidateIdenticalDecision(existing, candidate)
		}
		inserted = true
		return putEncoded(ctx, rows, key, candidate.JSON())
	})
	return inserted && err == nil, err
}

func (s *ledger) AdmitExecutionGeneration(ctx context.Context) (int64, error) {
	var generation int64
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		if meta.Generation >= maxGeneration {
			return provider.ErrConflict
		}
		meta.Generation++
		generation = meta.Generation
		return writeCatalog(ctx, rows, meta)
	})
	if err != nil {
		return 0, err
	}
	return generation, nil
}

func (s *ledger) EffectAdmissionStopped(ctx context.Context) (bool, error) {
	stopped := false
	err := s.withState(ctx, func(_ cells, meta catalog) error { stopped = meta.Stopped; return nil })
	return stopped, err
}

func (s *ledger) StopEffectAdmission(ctx context.Context, event provider.AuditEvent) error {
	return s.withState(ctx, func(rows cells, meta catalog) error {
		if meta.Stopped {
			return nil
		}
		if err := appendAudit(ctx, rows, &meta, event); err != nil {
			return err
		}
		meta.Stopped = true
		return writeCatalog(ctx, rows, meta)
	})
}
