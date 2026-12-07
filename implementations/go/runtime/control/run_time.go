package control

import (
	"context"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

func (p *runtimeOwner) advanceTimePhase(ctx context.Context, identity Identity, program planProgram, row runPhaseRow) (runPhaseRow, error) {
	model := program.registered.plan.Model()
	view := model.View()
	if !view.HasTimeModel {
		row.State = stateSucceeded
		return row, nil
	}
	if err := p.authorize(ctx, identity, "time.initialize"); err != nil {
		return row, err
	}
	declaration, err := compiledTimeDeclaration(model)
	if err != nil || declaration == nil || !componentPresent(p.target.components.Time) {
		return row, timeUnavailable()
	}
	key, err := planPhaseKey(program, row.Phase)
	if err != nil {
		return row, err
	}
	commitment, err := p.requestCommitment(compositionPhaseKind, map[string]any{keyPhase: "time.initialize", "declaration": *declaration}, nil)
	if err != nil {
		return row, err
	}
	effect := effectRequest{kind: compositionPhaseKind, domain: provisioningDomain, key: key, commitment: commitment,
		apply: p.initializeSharedTime(*declaration, view.TimeModel)}
	if p.negotiatesAugmentation() {
		provisioning, prepErr := p.runAugmentationEffect(program, Provisioning)
		if prepErr != nil {
			return row, prepErr
		}
		effect.checkAdmission = func(ctx context.Context, previous binding.RuntimeSnapshotV1) error {
			return p.checkTimeAugmentation(ctx, provisioning, previous)
		}
	}
	receipt, _, err := p.submitEffect(ctx, identity, effect)
	if err != nil {
		return row, err
	}
	return p.readRunPhaseReceipt(ctx, identity, row, receipt)
}

func (p *runtimeOwner) initializeSharedTime(declaration binding.TimeModelV1, model processor.CompiledTimeModel) applyEffect {
	return func(ctx context.Context, baseline binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
		if declared(baseline.TimeModelState) {
			return p.reuseSharedTime(baseline, declaration, model)
		}
		working, err := isolatedSnapshot(baseline)
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		var modelCopy binding.TimeModelV1
		if encodeErr := encodeTo(declaration, &modelCopy); encodeErr != nil {
			return runtimecontract.ApplyResult{}, encodeErr
		}
		applied, err := p.target.components.Time.Initialize(ctx, modelCopy, working)
		if err != nil {
			return runtimecontract.ApplyResult{}, err
		}
		return p.validateSharedTimeInitialization(ctx, baseline, applied, declaration, model)
	}
}

func (p *runtimeOwner) reuseSharedTime(baseline binding.RuntimeSnapshotV1, declaration binding.TimeModelV1, model processor.CompiledTimeModel) (runtimecontract.ApplyResult, error) {
	state, err := p.timeState(baseline)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if _, matches := timeStateMatchesDeclaration(state, declaration, model.Clocks, model.ProgressionPolicies); !matches {
		return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
	}
	return runtimecontract.ApplyResult{Success: true, Snapshot: baseline}, nil
}

func (p *runtimeOwner) validateSharedTimeInitialization(ctx context.Context, baseline binding.RuntimeSnapshotV1, applied runtimecontract.ApplyResult, declaration binding.TimeModelV1, model processor.CompiledTimeModel) (runtimecontract.ApplyResult, error) {
	check := applied.Snapshot
	if !applied.Success {
		if !sameWire(check, baseline) {
			return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
		}
		return applied, nil
	}
	check.TimeModelState = baseline.TimeModelState
	if !sameWire(check, baseline) || ctx.Err() != nil {
		return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
	}
	state, err := p.timeState(applied.Snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if _, matches := timeStateMatchesDeclaration(state, declaration, model.Clocks, model.ProgressionPolicies); !matches {
		return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
	}
	readbackSnapshot, err := isolatedSnapshot(applied.Snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	observed, err := p.target.components.Time.State(ctx, readbackSnapshot)
	if err != nil || !sameWire(state, observed) {
		return runtimecontract.ApplyResult{}, timeEvidenceMismatch()
	}
	return applied, nil
}
