package store

import (
	"context"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type decisionBatchLedger interface {
	claimRuntimeDecisions(ctx context.Context, candidates []provider.RuntimeDecision, expected map[string]struct{}) (bool, error)
}

// ClaimRuntimeDecisions appends one bounded decision batch against the exact retained ID set.
// A replay of identical decisions succeeds without writing or testing the expected set.
func ClaimRuntimeDecisions(ctx context.Context, ledger provider.AtomicStore, candidates []provider.RuntimeDecision, expectedIDs []string) (bool, error) {
	transaction, ok := ledger.(decisionBatchLedger)
	if !ok {
		return false, fault.New(fault.InvalidInput, "runtime-decision-batch-store-unsupported", nil)
	}
	if err := validateDecisionBatch(candidates); err != nil {
		return false, err
	}
	expected := make(map[string]struct{}, len(expectedIDs))
	for _, id := range expectedIDs {
		expected[id] = struct{}{}
	}
	return transaction.claimRuntimeDecisions(ctx, candidates, expected)
}

func validateDecisionBatch(candidates []provider.RuntimeDecision) error {
	invalid := fault.New(fault.InvalidInput, "runtime-decision-batch-invalid", nil)
	if len(candidates) < 1 || len(candidates) > 64 {
		return invalid
	}
	ids := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if candidate == nil {
			return invalid
		}
		if _, duplicate := ids[candidate.ID()]; duplicate {
			return invalid
		}
		decoded, err := provider.DecodeRuntimeDecision(candidate.JSON())
		if err != nil || provider.ValidateIdenticalDecision(decoded, candidate) != nil {
			return invalid
		}
		ids[candidate.ID()] = struct{}{}
	}
	return nil
}

func (s *ledger) claimRuntimeDecisions(ctx context.Context, candidates []provider.RuntimeDecision, expected map[string]struct{}) (bool, error) {
	wrote := false
	err := s.withState(ctx, func(rows cells, _ catalog) error {
		retained := map[string]provider.RuntimeDecision{}
		if err := scanDecisions(ctx, rows, func(decision provider.RuntimeDecision) { retained[decision.ID()] = decision }); err != nil {
			return err
		}
		missing, err := newDecisionBatch(candidates, retained)
		if err != nil || len(missing) == 0 {
			return err
		}
		if !maps.EqualFunc(expected, retained, func(struct{}, provider.RuntimeDecision) bool { return true }) {
			return provider.ErrConflict
		}
		for _, candidate := range missing {
			if err := putEncoded(ctx, rows, cellKey{decisionFamily, candidate.ID()}, candidate.JSON()); err != nil {
				return err
			}
		}
		wrote = true
		return nil
	})
	return wrote && err == nil, err
}

func newDecisionBatch(candidates []provider.RuntimeDecision, retained map[string]provider.RuntimeDecision) ([]provider.RuntimeDecision, error) {
	missing := make([]provider.RuntimeDecision, 0, len(candidates))
	for _, candidate := range candidates {
		existing, found := retained[candidate.ID()]
		if !found {
			missing = append(missing, candidate)
			continue
		}
		if err := provider.ValidateIdenticalDecision(existing, candidate); err != nil {
			return nil, err
		}
	}
	return missing, nil
}
