package control

import (
	"context"
	"encoding/json"
	"maps"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

var phaseSchemas = sync.OnceValues(func() (*validation.Validator, error) { //nolint:gochecknoglobals // Published schemas are immutable and shared.
	return validation.New(nil)
})

type retainedPhase struct {
	plan      *registeredPlan
	canonical string
}

type phaseDocumentCommand struct {
	owner *runtimeOwner
	phase PlanPhase
	plan  any
}

func (phaseDocumentCommand) operationCommand() {
	// Only the owner can issue an effect-free document command.
}

// PlanDocumentCommand admits a phase document against its owner's retained
// planner provenance. Only an effect-free phase needs no planner handle.
// Effect-bearing fields never acquire authority from JSON.
//
//nolint:ireturn // Command is the existing sealed runtime protocol.
func PlanDocumentCommand(ctx context.Context, plane ControlPlane, phase PlanPhase, document []byte) (Command, error) {
	owner, err := admittedOwner(plane)
	if err != nil {
		return nil, err
	}
	if checkErr := owner.readyForRequest(ctx); checkErr != nil {
		return nil, checkErr
	}
	value, canonical, err := normalizedPhaseDocument(phase, document)
	if err != nil {
		return nil, err
	}
	key := string(phase) + ":" + digest.SHA256([]byte(canonical))
	if found, exists := owner.phasePlans.Load(key); exists {
		retained, ok := found.(retainedPhase)
		if !ok || retained.plan == nil || retained.canonical != canonical {
			return nil, invalidCommand()
		}
		refresh, _ := value["inventory_refresh"].(bool)
		return PlanCommand(retained.plan, phase, refresh)
	}
	if phaseHasWork(value) {
		return nil, fault.New(fault.Authorization, "runtime-plan-not-planner-authorized", nil)
	}
	carrier, err := phaseCarrier(phase, value)
	if err != nil {
		return nil, err
	}
	return phaseDocumentCommand{owner: owner, phase: phase, plan: carrier}, nil
}

func normalizedPhaseDocument(phase PlanPhase, raw []byte) (map[string]any, string, error) {
	if phase != Provisioning && phase != Orchestration && phase != Evaluation {
		return nil, "", invalidCommand()
	}
	schemas, err := phaseSchemas()
	if err != nil {
		return nil, "", err
	}
	value, err := schemas.Defaulted(string(phase)+"-plan-v1", raw, snapshotLimits())
	if err != nil {
		return nil, "", invalidCommand()
	}
	document, ok := value.(map[string]any)
	if !ok {
		return nil, "", invalidCommand()
	}
	// The reference DTO constructors also supply their empty collection factories.
	fields := []string{"operations", "diagnostics", "observation_demands"}
	if phase == Provisioning {
		fields = append(fields, "realization_constraints")
	} else {
		fields = append(fields, "startup_order")
	}
	for _, field := range fields {
		if _, present := document[field]; !present {
			document[field] = []any{}
		}
	}
	// Refresh is a submission modifier of the exact registered provisioning
	// plan. Normalize only that modifier for provenance, retaining it in value.
	authority := document
	if phase == Provisioning {
		authority = maps.Clone(document)
		authority["inventory_refresh"] = false
	}
	encoded, err := json.Marshal(authority)
	if err != nil {
		return nil, "", invalidCommand()
	}
	canonical, err := canonjson.JCS(encoded)
	if err != nil {
		return nil, "", invalidCommand()
	}
	return document, string(canonical), nil
}

func phaseHasWork(document map[string]any) bool {
	if document["materialization_source"] != nil || document["preparation"] != nil ||
		document["augmentation_scope_required"] == true || document["inventory_refresh"] == true {
		return true
	}
	for _, field := range []string{"operations", "observation_demands"} {
		items, _ := document[field].([]any)
		if len(items) != 0 {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) retainPhaseDocuments(plan *registeredPlan) error {
	type phaseRegistration struct {
		key   string
		value retainedPhase
	}
	pending := make([]phaseRegistration, 0, 3)
	for _, phase := range []PlanPhase{Provisioning, Orchestration, Evaluation} {
		raw, err := json.Marshal(phaseDocument(plan.plan, phase))
		if err != nil {
			return invalidCommand()
		}
		_, canonical, err := normalizedPhaseDocument(phase, raw)
		if err != nil {
			return err
		}
		key := string(phase) + ":" + digest.SHA256([]byte(canonical))
		pending = append(pending, phaseRegistration{key: key, value: retainedPhase{plan: plan, canonical: canonical}})
	}
	for _, registration := range pending {
		p.phasePlans.LoadOrStore(registration.key, registration.value)
	}
	return nil
}

func phaseCarrier(phase PlanPhase, document map[string]any) (any, error) {
	source := maps.Clone(document)
	if safe, ok := source["safe_states"].([]any); ok && len(safe) == 0 {
		delete(source, "safe_states")
	}
	if source["purpose"] == "execution" {
		delete(source, "purpose")
	}
	for _, key := range []string{"inventory_refresh", "augmentation_scope_required"} {
		if source[key] == false {
			delete(source, key)
		}
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return nil, invalidCommand()
	}

	switch phase {
	case Provisioning:
		var plan binding.ProvisioningPlanV1
		if err := json.Unmarshal(raw, &plan); err != nil {
			return nil, invalidCommand()
		}
		return plan, nil
	case Orchestration:
		var plan binding.OrchestrationPlanV1
		if err := json.Unmarshal(raw, &plan); err != nil {
			return nil, invalidCommand()
		}
		return plan, nil
	case Evaluation:
		var plan binding.EvaluationPlanV1
		if err := json.Unmarshal(raw, &plan); err != nil {
			return nil, invalidCommand()
		}
		return plan, nil
	default:
		return nil, invalidCommand()
	}
}

func (p *runtimeOwner) submitPhaseDocument(ctx context.Context, identity Identity, command phaseDocumentCommand, request Request) (binding.OperationReceiptV1, error) {
	if command.owner != p || command.plan == nil {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	if err := p.authorize(ctx, identity, string(command.phase)); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	commitment, err := p.requestCommitment(string(command.phase), command.plan, request.BaseSnapshot)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	effect := effectRequest{kind: string(command.phase), base: request.BaseSnapshot, key: request.IdempotencyKey, commitment: commitment, plan: command.plan}
	effect.materialization, err = p.planMaterialization(command.phase, command.plan)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	// A preparation needs its registered planner handle even when operations are empty.
	if plan, ok := command.plan.(binding.ProvisioningPlanV1); ok && declared(plan.Preparation) {
		return binding.OperationReceiptV1{}, invalidCommand()
	}
	bound := planCommand{phase: command.phase}
	if plan, ok := command.plan.(binding.ProvisioningPlanV1); ok {
		bound.refresh, _ = plan.InventoryRefresh.Value()
	}
	if err := p.bindPlanEffect(bound, &effect); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.submitPlanEffect(ctx, identity, effect, command.phase)
}
