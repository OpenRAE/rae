package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const runGuaranteesVersion = "runtime-run-guarantees/v1"

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func (p *runtimeOwner) runGuaranteeDecision() (provider.RuntimeDecision, error) {
	body, err := json.Marshal(map[string]any{
		keySchemaVersion: runGuaranteesVersion, "run_scope": p.scope,
		keyRequiredGuarantees: append([]string{}, p.guarantees...),
	})
	if err != nil {
		return nil, err
	}
	return provider.DecodeRuntimeDecision(body)
}

func (p *runtimeOwner) bindRunGuarantees(ctx context.Context) error {
	candidate, err := p.runGuaranteeDecision()
	if err != nil {
		return err
	}
	decisions, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return err
	}
	for _, decision := range decisions {
		if decision == nil {
			return fault.New(fault.EvidenceIntegrity, "runtime-decision-invalid", nil)
		}
		if decision.SchemaVersion() == runGuaranteesVersion {
			return provider.ValidateIdenticalDecision(decision, candidate)
		}
	}
	if len(p.guarantees) == 0 {
		return nil
	}
	_, err = storeCall(ctx, p, func(ctx context.Context) (bool, error) {
		return p.store.ClaimRuntimeDecision(ctx, candidate)
	})
	return err
}
