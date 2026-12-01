package control

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func (p *runtimeOwner) SubmitInject(ctx context.Context, identity Identity, request binding.InjectTriggerRequestV1) (binding.OperationReceiptV1, error) {
	if err := p.authorize(ctx, identity, orchestrationDomain); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	scopes := identityScopes(identity)
	if !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope) {
		return binding.OperationReceiptV1{}, fault.New(fault.Authorization, "runtime-inject-forbidden", nil)
	}
	raw, err := p.checkedInjectRequest(request)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	commitment, err := p.requestCommitment(orchestrationDomain, request, nil)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	key, _ := request.RequestKey.Value()
	claim, err := p.bindClaim(identity, orchestrationDomain, key, commitment)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	candidate, err := p.newClaim(claim, stateAccepted)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if stored, replayErr := p.providerReplay(ctx, candidate, commitment.exact); replayErr != nil || stored != nil {
		if replayErr != nil {
			return binding.OperationReceiptV1{}, replayErr
		}
		return p.retryInject(identity, raw, stored)
	}
	effect, err := p.buildInjectEffect(ctx, request, candidate, commitment)
	if err != nil {
		return p.refusedInjectReceipt(candidate)
	}
	return p.submitProviderEffect(ctx, identity, effect)
}

func (p *runtimeOwner) checkedInjectRequest(request binding.InjectTriggerRequestV1) ([]byte, error) {
	if admission.CheckTransport(request, snapshotLimits()) != nil {
		return nil, invalidCommand()
	}
	raw, err := json.Marshal(request)
	if err != nil || p.validator.CheckPortable("inject-trigger-request-v1", raw, snapshotLimits()) != nil {
		return nil, invalidCommand()
	}
	target, _ := request.TargetScope.Value()
	run, _ := request.RunScope.Value()
	if target != p.targetRef() || run != p.scope {
		return nil, provider.ErrConflict
	}
	return raw, nil
}

type injectRetryContext struct {
	occurrence []byte
	actor      string
}

func (c injectRetryContext) InjectOccurrence() []byte { return c.occurrence }
func (c injectRetryContext) ActorID() string          { return c.actor }

func (p *runtimeOwner) retryInject(identity Identity, request []byte, retained provider.OperationRecord) (binding.OperationReceiptV1, error) {
	occurrence := provider.OperationData(retained).Inject
	if occurrence == nil {
		return binding.OperationReceiptV1{}, provider.ErrIdempotencyConflict
	}
	raw, err := json.Marshal(occurrence)
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	if _, err := p.validator.Validate("inject-trigger-request-v1", request, snapshotLimits(), injectRetryContext{raw, identity.ActorRef()}); err != nil {
		return binding.OperationReceiptV1{}, provider.ErrIdempotencyConflict
	}
	return retained.Receipt(), nil
}

func (p *runtimeOwner) buildInjectEffect(ctx context.Context, request binding.InjectTriggerRequestV1,
	candidate provider.OperationRecord, commitment requestCommitment) (effectRequest, error) {
	contracts, _ := p.target.manifest.SupportedContractVersions.Value()
	if !componentPresent(p.inject) || !componentPresent(p.evidence) || componentPresent(p.distributed) ||
		!componentPresent(p.target.components.Orchestrator) {
		return effectRequest{}, invalidCommand()
	}
	if _, err := backend.RequireInjectOccurrenceProvider(p.target.components.Operations, contracts); err != nil {
		return effectRequest{}, err
	}
	reference, _ := request.Plan.Value()
	expectedDigest, _ := reference.Digest.Value()
	registered, found := p.injectPlans.Load(expectedDigest)
	plan, ok := registered.(planning.ExecutionPlan)
	if !found || !ok || !p.validPlanScope(plan) {
		return effectRequest{}, invalidCommand()
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return effectRequest{}, err
	}
	id, _ := candidate.Receipt().OperationId.Value()
	proposed, err := boundedCall(ctx, p, execution.Effect, p.supervision.Admission, func(ctx context.Context) (InjectAdmission, error) {
		var detached binding.InjectTriggerRequestV1
		if encodeErr := encodeTo(request, &detached); encodeErr != nil {
			return InjectAdmission{}, encodeErr
		}
		snapshot, snapshotErr := isolatedSnapshot(baseline.Snapshot)
		if snapshotErr != nil {
			return InjectAdmission{}, snapshotErr
		}
		return p.inject.Admit(ctx, detached, candidate.AdmissionContext(), id, baseline.Revision, snapshot)
	})
	if err != nil {
		return effectRequest{}, err
	}
	if admissionErr := p.checkInjectAdmission(request, candidate, baseline, plan, proposed); admissionErr != nil {
		return effectRequest{}, admissionErr
	}
	demands, _ := plan.Orchestration().ObservationDemands.Value()
	steps, err := p.planObservationCut(ctx, Orchestration, plan.Orchestration(), true)
	if err != nil {
		return effectRequest{}, err
	}
	key, _ := request.RequestKey.Value()
	return effectRequest{kind: orchestrationDomain, key: key, revision: &baseline.Revision, commitment: commitment,
		plan: plan.Orchestration(), inject: &proposed.Occurrence, capture: len(demands) > 0, observations: steps}, nil
}

func (p *runtimeOwner) checkInjectAdmission(request binding.InjectTriggerRequestV1, candidate provider.OperationRecord,
	baseline provider.SnapshotState, planned planning.ExecutionPlan, proposed InjectAdmission) error {
	plan := planned.Orchestration()
	id, _ := candidate.Receipt().OperationId.Value()
	actualID, _ := proposed.Occurrence.OperationId.Value()
	actualRevision, _ := proposed.Occurrence.StoreRevision.Value()
	original, _ := proposed.Occurrence.Request.Value()
	expectedRequest, err := commitmentOf(request)
	actualRequest, hashErr := commitmentOf(original)
	if err != nil || hashErr != nil || expectedRequest != actualRequest || actualID != id ||
		actualRevision != strconv.FormatInt(baseline.Revision, 10) || !sameWire(plan, proposed.Plan) {
		return invalidCommand()
	}
	raw, _ := request.Placement.Value()
	placement, err := decodeInjectSchedule(raw)
	if err != nil || placement.Kind == "schedule" && !matchesInjectSchedule(planned, request, proposed.Occurrence, placement) {
		return invalidCommand()
	}
	var planID string
	if raw, present := plan.OperationId.Value(); present && json.Unmarshal(raw, &planID) != nil {
		return invalidCommand()
	}
	reference, _ := request.Plan.Value()
	artifactID, _ := reference.ArtifactId.Value()
	if planID != "" && planID != artifactID {
		return invalidCommand()
	}
	purpose, specified := plan.Purpose.Value()
	augmentation, _ := plan.AugmentationScopeRequired.Value()
	if (specified && purpose != executionPhase) || declared(plan.MaterializationSource) || augmentation ||
		!injectPlanSelectsTargets(plan, request) {
		return invalidCommand()
	}
	data := provider.OperationData(candidate)
	data.Inject = &proposed.Occurrence
	_, err = provider.NewOperationRecord(data)
	return err
}

type injectSchedule struct {
	Kind   string `json:"kind"`
	Event  string `json:"event"`
	Script string `json:"script"`
	Story  string `json:"story"`
}

func decodeInjectSchedule(raw []byte) (injectSchedule, error) {
	var schedule injectSchedule
	err := json.Unmarshal(raw, &schedule)
	return schedule, err
}

func matchesInjectSchedule(plan planning.ExecutionPlan, request binding.InjectTriggerRequestV1,
	occurrence binding.InjectOccurrenceV1, placement injectSchedule) bool {
	view := plan.Model().View()
	scenario, _ := occurrence.Scenario.Value()
	contract, _ := scenario.ContractId.Value()
	name, _ := scenario.ArtifactId.Value()
	pin, _ := scenario.Digest.Value()
	digest, err := sdl.CanonicalDigest(view.Original)
	if err != nil || contract != "instantiated-scenario-v1" || name != view.Name || pin != digest {
		return false
	}
	inject, _ := request.Inject.Value()
	coordinates := map[string]struct{ kind, child string }{
		placement.Event: {"event", inject}, placement.Script: {"script", placement.Event}, placement.Story: {"story", placement.Script},
	}
	if len(coordinates) != 3 {
		return false
	}
	for _, resource := range view.Resources {
		if expected, selected := coordinates[resource.Address]; selected && resource.Kind == expected.kind && slices.Contains(resource.OrderingDependencies, expected.child) {
			delete(coordinates, resource.Address)
		}
	}
	return len(coordinates) == 0
}

func injectPlanSelectsTargets(plan binding.OrchestrationPlanV1, request binding.InjectTriggerRequestV1) bool {
	inject, _ := request.Inject.Value()
	refs, _ := request.Bindings.Value()
	bindings := make(map[string]string, len(refs))
	for _, ref := range refs {
		address, _ := ref.Binding.Value()
		node, _ := ref.Node.Value()
		bindings[address] = node
	}
	foundInject := false
	operations, _ := plan.Operations.Value()
	for _, op := range operations {
		address, _ := op.Address.Value()
		kind, _ := op.ResourceType.Value()
		payload, _ := op.Payload.Value()
		var spec struct {
			Source any    `json:"source"`
			Inject string `json:"inject_address"`
		}
		if address == inject {
			foundInject = kind == "inject" && json.Unmarshal(payload["spec"], &spec) == nil && spec.Source != nil
		}
		if node, selected := bindings[address]; selected {
			var selectedNode string
			if kind != "inject-binding" || json.Unmarshal(payload["node_address"], &selectedNode) != nil || selectedNode != node ||
				json.Unmarshal(payload["spec"], &spec) != nil || spec.Inject != inject {
				return false
			}
			delete(bindings, address)
		}
	}
	return foundInject && len(bindings) == 0
}

func (p *runtimeOwner) revalidateInject(ctx context.Context, occurrence binding.InjectOccurrenceV1, attempt providerAttempt) error {
	_, err := boundedCall(ctx, p, execution.Effect, min(attempt.remaining(), p.supervision.Admission), func(ctx context.Context) (struct{}, error) {
		var detached binding.InjectOccurrenceV1
		if err := encodeTo(occurrence, &detached); err != nil {
			return struct{}{}, err
		}
		snapshot, err := isolatedSnapshot(attempt.baseline.Snapshot)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, p.inject.Revalidate(ctx, detached, snapshot)
	})
	return err
}

func normalizedInjectOccurrence(occurrence binding.InjectOccurrenceV1) (any, error) {
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(occurrence)
	if err != nil {
		return nil, err
	}
	return schemas.Defaulted("inject-occurrence-v1", raw, snapshotLimits())
}

func (p *runtimeOwner) refusedInjectReceipt(candidate provider.OperationRecord) (binding.OperationReceiptV1, error) {
	receipt := candidate.Receipt()
	if err := setField(&receipt.Accepted, false); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	finding := portableDiagnostic{"runtime.inject.admission-refused", runtimeDomain, "/runtime.control-plane.inject",
		"The authored inject, target, admission or execution contract could not be admitted.", severityError}
	if err := setField(&receipt.Diagnostics, []portableDiagnostic{finding}); err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return receipt, nil
}
