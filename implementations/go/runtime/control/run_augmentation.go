package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const runAugmentationPreviews = "augmentation_previews"

//nolint:ireturn // The provider owns all retained decision values.
func runDecisionWithPreviews(program provider.RuntimeDecision, previews map[PlanPhase]string) (provider.RuntimeDecision, error) {
	if len(previews) == 0 {
		return program, nil
	}
	document, err := transportObject(json.RawMessage(program.JSON()))
	if err != nil {
		return nil, err
	}
	document[runAugmentationPreviews] = previews
	return runtimeDecisionFrom(document)
}

func readRunAugmentationPreviews(proposed, retained provider.RuntimeDecision) (map[PlanPhase]string, error) {
	document, err := transportObject(json.RawMessage(retained.JSON()))
	if err != nil {
		return nil, err
	}
	var previews map[PlanPhase]string
	if decodeErr := encodeTo(document[runAugmentationPreviews], &previews); decodeErr != nil {
		return nil, decodeErr
	}
	delete(document, runAugmentationPreviews)
	without, err := runtimeDecisionFrom(document)
	if err != nil || provider.ValidateIdenticalDecision(proposed, without) != nil {
		return nil, provider.ErrConflict
	}
	return previews, nil
}

func (p *runtimeOwner) previewRunAugmentation(ctx context.Context, program planProgram, previous binding.RuntimeSnapshotV1) (map[PlanPhase]string, error) {
	previews := map[PlanPhase]string{}
	if !p.negotiatesAugmentation() {
		return previews, nil
	}
	var cumulative admission.MaterializationCompilation
	for _, phase := range []PlanPhase{Provisioning, Evaluation, Orchestration} {
		effect, err := p.runAugmentationEffect(program, phase)
		if err != nil {
			return nil, err
		}
		if effect.materialization == nil {
			continue
		}
		preview, err := p.previewRunPhase(ctx, program, phase, effect, previous)
		if err != nil {
			return nil, err
		}
		if len(previews) == 0 {
			cumulative = preview.previous
		}
		cumulative, err = p.composeAugmentationContent(preview.previous, cumulative, preview.expected)
		if err != nil {
			return nil, err
		}
		previews[phase] = preview.preview
	}
	return previews, nil
}

func (p *runtimeOwner) negotiatesAugmentation() bool {
	versions, _ := p.target.manifest.SupportedContractVersions.Value()
	return slices.Contains(versions, augmentationContract)
}

func (p *runtimeOwner) checkRunPreviewBinding(program planProgram, phase PlanPhase) error {
	if !p.negotiatesAugmentation() || program.previews[phase] != "" {
		return nil
	}
	effect, err := p.runAugmentationEffect(program, phase)
	if err != nil || effect.materialization != nil {
		return provider.ErrConflict
	}
	return nil
}

func (p *runtimeOwner) runAugmentationEffect(program planProgram, phase PlanPhase) (effectRequest, error) {
	plan := phaseDocument(program.registered.plan, phase)
	document, err := transportObject(plan)
	if err != nil {
		return effectRequest{}, err
	}
	if phase != Provisioning && !phaseHasEffect(document) {
		return effectRequest{}, nil
	}
	mode, err := p.planMaterialization(phase, plan)
	if err != nil || mode == nil || !mode.augmentation {
		return effectRequest{}, invalidCommand()
	}
	if orchestration, ok := plan.(binding.OrchestrationPlanV1); ok {
		workflow, programErr := p.workflowProgram(orchestration)
		if programErr != nil {
			return effectRequest{}, programErr
		}
		if workflow != nil {
			operations, _ := workflow.install.Operations.Value()
			if len(operations) == 0 {
				return effectRequest{}, nil
			}
			plan = workflow.install
		}
	}
	plan, err = mode.planForOperation(plan, operationID(), "attempt:"+operationID())
	return effectRequest{kind: string(phase), plan: plan, materialization: mode}, err
}

func phaseHasEffect(document map[string]any) bool {
	operations, _ := document["operations"].([]any)
	demands, _ := document["observation_demands"].([]any)
	return len(demands) != 0 || slices.ContainsFunc(operations, func(candidate any) bool {
		operation, _ := candidate.(map[string]any)
		return operation[keyAction] != actionUnchanged
	})
}

func (p *runtimeOwner) previewRunPhase(ctx context.Context, program planProgram, phase PlanPhase,
	effect effectRequest, previous binding.RuntimeSnapshotV1) (preparedMaterialization, error) {
	if phase == Provisioning && program.registered.plan.Model().View().HasTimeModel {
		if err := p.checkTimeAugmentation(ctx, effect, previous); err != nil {
			return preparedMaterialization{}, err
		}
	}
	if provisioning, ok := effect.plan.(binding.ProvisioningPlanV1); ok {
		if err := p.bindProvisioningEffect(planCommand{plan: program.registered}, provisioning, &effect); err != nil {
			return preparedMaterialization{}, err
		}
		if err := p.selectPreparedProvisioning(ctx, &effect, previous); err != nil {
			return preparedMaterialization{}, err
		}
	}
	return boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (preparedMaterialization, error) {
		return p.prepareMaterializationContent(ctx, effect, previous)
	})
}

func (p *runtimeOwner) checkTimeAugmentation(ctx context.Context, effect effectRequest, previous binding.RuntimeSnapshotV1) error {
	initializer, _ := p.target.components.Time.(backend.AugmentationPreparer)
	plan, err := p.admitMaterializationDocument(effect.materialization.contract, effect.plan)
	if err != nil {
		return err
	}
	preview, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (preparedMaterialization, error) {
		return p.requestAugmentationPreparation(ctx, initializer, plan, previous)
	})
	if err != nil || preview.required {
		return invalidCommand()
	}
	return nil
}
