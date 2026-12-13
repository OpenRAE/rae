package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

func validateRecordCarriers(input operationWire, context OperationAdmissionContext) error {
	owner, err := recordValidator()
	if err != nil {
		return err
	}
	for _, document := range []struct {
		id      string
		carrier any
	}{
		{"operation-receipt-v1", input.Receipt},
		{"operation-status-v1", input.Status},
	} {
		if carrierErr := localCarrier(owner, document.id, document.carrier); carrierErr != nil {
			return carrierErr
		}
	}
	return validateOptionalCarriers(owner, input, context)
}

func validateOptionalCarriers(owner *admission.Validator, input operationWire, context OperationAdmissionContext) error {
	if input.Invocation != nil {
		if err := validateInvocation(owner, input); err != nil {
			return err
		}
	}
	if input.Workflow != nil {
		if err := validateWorkflow(owner, input, context); err != nil {
			return err
		}
	}
	if input.Inject != nil {
		if err := validateInjectRecord(owner, input); err != nil {
			return err
		}
	} else if input.InjectOutcome != nil {
		return invalidRecord()
	}
	if input.ParticipantResult != nil && !validParticipantResult(owner, input, context) {
		return invalidRecord()
	}
	return nil
}

func validParticipantResult(owner *admission.Validator, input operationWire, context OperationAdmissionContext) bool {
	var projection struct {
		Contract string          `json:"contract_id"`
		Payload  json.RawMessage `json:"payload"`
	}
	state, _ := input.Status.State.Value()
	kind := context.OperationKind
	if len(input.ParticipantResult) > 8<<20 || decodeDecisionFields(input.ParticipantResult, &projection) != nil {
		return false
	}
	switch projection.Contract {
	case "participant-scheduling-dispatch/v1", schedulingPassV1:
		return validSchedulingLink(input, context, projection.Contract, projection.Payload)
	case toolActionContract:
		return validToolActionRecord(owner, input, context, input.ParticipantResult)
	case deliveryInvocationContract:
		return validDeliveryInvocationRecord(owner, input, context)
	case "participant-status-view-v1", "participant-context-view-v1", "participant-history-view-v1", "participant-inject-delivery-v1":
		return kind == participantCrossingKind && state == stateSucceeded && owner.CheckPortable(projection.Contract, projection.Payload, recordLimits()) == nil
	case "mixed-control-episode-admission-v1":
		var proof struct {
			Policy json.RawMessage `json:"policy"`
			Cut    struct {
				RequestRef                                                  string
				EffectiveOrder                                              int64
				ActiveAuthorityBasisRefs, AuthorizedScopeRefs, EvidenceRefs []string
			} `json:"cut"`
		}
		if kind != participantActionKind || state != stateSucceeded || decodeDecisionFields(projection.Payload, &proof) != nil ||
			!validText(proof.Cut.RequestRef, 256) || proof.Cut.EffectiveOrder < 0 || proof.Cut.EffectiveOrder > 1_000_000 ||
			!validParticipantProofRefs(proof.Cut.ActiveAuthorityBasisRefs) || !validParticipantProofRefs(proof.Cut.AuthorizedScopeRefs) ||
			!validParticipantProofRefs(proof.Cut.EvidenceRefs) {
			return false
		}
		document, err := ingress.Parse(proof.Policy, recordLimits(), ingress.Object)
		if err != nil {
			return false
		}
		_, err = admission.AdmitFragment(owner, admission.ParticipantControlPolicy, document, recordLimits())
		return err == nil
	case participantCancellationContract:
		return kind == participantControlKind && validCancellationLink(input.ResultHistoryHeads, string(state), projection.Payload)
	case "participant-control-effect-realization":
		return kind == participantControlKind && context.ParentOperationID != nil && strings.HasPrefix(input.IdempotencyKey, "control-effect:") &&
			validControlEffectRealization(owner, projection.Payload, string(state))
	default:
		return false
	}
}

func validControlEffectRealization(owner *admission.Validator, raw json.RawMessage, state string) bool {
	value, err := ingress.Parse(raw, recordLimits(), ingress.Object)
	if err != nil {
		return false
	}
	fields, _ := value.(map[string]any)
	if state != stateSucceeded && state != stateFailed || state == stateSucceeded && fields["disposition"] != "applied" ||
		state == stateFailed && fields["disposition"] != stateFailed {
		return false
	}
	_, err = admission.AdmitFragment(owner, admission.ControlRealizationBinding, fields, recordLimits())
	return err == nil
}

type participantCancellationLink struct {
	Participant     string      `json:"participant_address"`
	Episode         string      `json:"episode_id"`
	Occurrence      string      `json:"occurrence_ref"`
	Disposition     string      `json:"disposition"`
	TargetKind      string      `json:"target_kind"`
	TargetRef       string      `json:"target_ref"`
	TargetRevision  json.Number `json:"target_revision"`
	TargetOperation *string     `json:"target_operation_id"`
	BindingDigest   *string     `json:"binding_digest"`
	Prevention      *int64      `json:"prevention_snapshot_revision"`
}

func validCancellationLink(heads map[string]*string, state string, raw []byte) bool {
	var link participantCancellationLink
	if decodeDecisionFields(raw, &link) != nil || !validText(link.Participant, 256) || !validText(link.Episode, 256) ||
		!validText(link.Occurrence, 256) || !validText(link.TargetRef, 256) {
		return false
	}
	revision, err := link.TargetRevision.Int64()
	if err != nil || revision < 1 || revision > 1_000_000 {
		return false
	}
	if state == stateRunning {
		return len(heads) == 0 && validBoundCancellation(link)
	}
	head := heads["participant_control_history:"+link.Participant]
	if head == nil || *head != link.Occurrence {
		return false
	}
	return validPublishedCancellation(state, link)
}

func validPublishedCancellation(state string, link participantCancellationLink) bool {
	if link.Disposition == "rejected" {
		return state == stateFailed && link.TargetOperation == nil && link.BindingDigest == nil && link.Prevention == nil
	}
	if state != stateSucceeded || link.Disposition != stateAccepted {
		return false
	}
	switch link.TargetKind {
	case "proposal", "decision":
		return link.TargetOperation == nil && link.BindingDigest == nil && (link.Prevention == nil || *link.Prevention >= 0)
	case "admitted-action", "attempt":
		return link.Prevention == nil && (link.TargetOperation == nil && link.BindingDigest == nil ||
			validBoundCancellation(link))
	default:
		return false
	}
}

func validBoundCancellation(link participantCancellationLink) bool {
	return link.Disposition == stateAccepted && (link.TargetKind == "admitted-action" || link.TargetKind == "attempt") &&
		link.Prevention == nil && link.TargetOperation != nil && validText(*link.TargetOperation, 256) &&
		link.BindingDigest != nil && validDigest(*link.BindingDigest)
}

func validParticipantProofRefs(references []string) bool {
	if len(references) == 0 || len(references) > 256 {
		return false
	}
	seen := make(map[string]bool, len(references))
	for _, ref := range references {
		if seen[ref] || !validText(ref, 256) {
			return false
		}
		seen[ref] = true
	}
	return true
}

type injectRecordContext struct{ occurrence, request []byte }

func (c injectRecordContext) InjectClaims() [][]byte   { return [][]byte{c.occurrence} }
func (c injectRecordContext) InjectOccurrence() []byte { return c.occurrence }
func (c injectRecordContext) OperationRequest() []byte { return c.request }

func validateInjectRecord(owner *admission.Validator, input operationWire) error {
	claimedOperation, _ := input.Inject.OperationId.Value()
	claimedAuthority, _ := input.Inject.Admission.Value()
	id, _ := input.Receipt.OperationId.Value()
	authority, _ := input.Receipt.Context.Value()
	request, _ := input.Inject.Request.Value()
	key, _ := request.RequestKey.Value()
	commitment, _ := claimedAuthority.RequestCommitment.Value()
	domain, _ := input.Receipt.Domain.Value()
	if claimedOperation != id || !sameWire(claimedAuthority, authority) ||
		key != input.IdempotencyKey || commitment != input.RequestFingerprint ||
		domain != orchestrationDomain || input.Invocation != nil && input.Invocation.Native {
		return invalidRecord()
	}
	occurrence, err := json.Marshal(input.Inject)
	if err != nil {
		return invalidRecord()
	}
	context := injectRecordContext{occurrence: occurrence}
	if _, validateErr := owner.Validate("inject-occurrence-v1", occurrence, recordLimits(), context); validateErr != nil {
		return invalidRecord()
	}
	state, _ := input.Status.State.Value()
	if input.InjectOutcome == nil {
		if state == stateSucceeded {
			return invalidRecord()
		}
		return nil
	}
	if input.Invocation == nil || input.InjectEvidence == nil {
		return invalidRecord()
	}
	context.request, err = json.Marshal(input.Invocation.Request)
	if err != nil {
		return invalidRecord()
	}
	response, _ := input.InjectOutcome.Response.Value()
	if !slices.ContainsFunc(input.Invocation.Responses, func(retained binding.BackendOperationResponseV1) bool {
		return sameWire(response, retained)
	}) {
		return invalidRecord()
	}
	outcome, err := json.Marshal(input.InjectOutcome)
	if err != nil {
		return invalidRecord()
	}
	if _, err := owner.Validate("inject-occurrence-outcome-v1", outcome, recordLimits(), context); err != nil {
		return invalidRecord()
	}
	return validateInjectEvidence(owner, *input.InjectEvidence, *input.Inject, *input.InjectOutcome, string(state))
}

type responseContext struct{ request, control []byte }

func (c responseContext) OperationRequest() []byte { return c.request }
func (c responseContext) OperationControl() []byte { return c.control }

type backendMessage struct {
	Kind        string `json:"kind"`
	ControlID   string `json:"control_id"`
	Disposition string `json:"disposition"`
}

func validateInvocation(owner *admission.Validator, input operationWire) error {
	inv := input.Invocation
	if !validInvocationAuthority(input) {
		return invalidRecord()
	}
	request, err := json.Marshal(inv.Request)
	if err != nil || owner.CheckPortable("backend-operation-request-v1", request, recordLimits()) != nil {
		return invalidRecord()
	}
	controls, err := indexControls(owner, inv)
	if err != nil {
		return err
	}
	if err := validateResponses(owner, inv, request, controls); err != nil {
		return err
	}
	if inv.Delivery != nil && !validInvocationDelivery(inv) {
		return invalidRecord()
	}
	return validateMixedInvocation(owner, inv, request)
}

func validInvocationAuthority(input operationWire) bool {
	inv := input.Invocation
	reqBinding, _ := inv.Request.Binding.Value()
	reqContext, _ := reqBinding.Context.Value()
	receiptContext, _ := input.Receipt.Context.Value()
	reqID, _ := reqBinding.OperationId.Value()
	receiptID, _ := input.Receipt.OperationId.Value()
	state, _ := input.Status.State.Value()
	return reqID == receiptID && sameWire(reqContext, receiptContext) &&
		(!inv.Native || inv.Delivery == nil) &&
		(!inv.Consumed || state != stateAccepted) && (inv.Consumed || state != stateRunning) &&
		(!inv.Consumed || inv.Reserved || inv.ReleaseCommitment != nil) &&
		(inv.ReleaseCommitment == nil || validDigest(*inv.ReleaseCommitment))
}

func validInvocationDelivery(inv *InvocationState) bool {
	boundDelivery := inv.Delivery
	if !validText(boundDelivery.Namespace, 256) || !validText(boundDelivery.WorkflowQueue, 256) || !validText(boundDelivery.WorkflowID, 256) ||
		len(inv.Responses) == 0 {
		return false
	}
	// The initial response has already been checked against the normalized
	// request. Use its digest to bind the delivery to that same request.
	digest, _ := inv.Responses[0].RequestDigest.Value()
	bound, _ := inv.Request.Binding.Value()
	id, _ := bound.OperationId.Value()
	invocation, _ := bound.InvocationId.Value()
	deployment, _ := bound.DeploymentId.Value()
	worker, _ := bound.WorkerId.Value()
	owner, _ := bound.OwnerGeneration.Value()
	generation, _ := bound.ExecutionGeneration.Value()
	ownerGeneration, ownerErr := owner.Int64()
	executionGeneration, generationErr := generation.Int64()
	budget, _ := inv.Request.Budget.Value()
	remaining, _ := budget.RemainingMs.Value()
	remainingMS, budgetErr := remaining.Int64()
	ref := boundDelivery.Reference
	return ownerErr == nil && generationErr == nil && budgetErr == nil &&
		ref.SchemaVersion == "raes-engine-operation/v1" && ref.OperationID == id && ref.InvocationID == invocation &&
		ref.DeploymentID == deployment && ref.WorkerID == worker && ref.OwnerGeneration == ownerGeneration &&
		ref.ExecutionGeneration == executionGeneration && ref.RequestDigest == digest &&
		ref.ExecutionBudget.Milliseconds() == remainingMS && validWorkerBudget(ref.ExecutionBudget) &&
		validWorkerBudget(ref.ControlBudget) && delivery.ValidOperationQueue(ref.EffectQueue) && delivery.ValidOperationQueue(ref.ControlQueue)
}

func validWorkerBudget(budget time.Duration) bool {
	return budget >= time.Millisecond && budget <= (1<<31-1)*time.Millisecond && budget%time.Millisecond == 0
}

func indexControls(owner *admission.Validator, inv *InvocationState) (map[string]binding.BackendOperationControlV1, error) {
	controls := make(map[string]binding.BackendOperationControlV1, len(inv.Controls))
	requestBinding, _ := inv.Request.Binding.Value()
	for _, control := range inv.Controls {
		id, _ := control.ControlId.Value()
		bound, _ := control.Binding.Value()
		if _, exists := controls[id]; exists || !sameOperationBinding(requestBinding, bound) || localCarrier(owner, "backend-operation-control-v1", control) != nil {
			return nil, invalidRecord()
		}
		controls[id] = control
	}
	if !validControlIDs(controls, inv.Delivered) || !validControlIDs(controls, inv.Automatic) ||
		!validControlCounts(controls, inv.Automatic) {
		return nil, invalidRecord()
	}
	return controls, nil
}

func sameOperationBinding(left, right any) bool {
	if sameWire(left, right) {
		return true
	}
	expected, err := delivery.BindingDigest(left)
	actual, actualErr := delivery.BindingDigest(right)
	return err == nil && actualErr == nil && expected == actual
}

func validControlIDs(controls map[string]binding.BackendOperationControlV1, ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if _, exists := controls[id]; !exists || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func validControlCounts(controls map[string]binding.BackendOperationControlV1, automatic []string) bool {
	manual := map[string]int{}
	for id, control := range controls {
		action, _ := control.Action.Value()
		if slices.Contains(automatic, id) {
			if action == "cancel" {
				return false
			}
			continue
		}
		manual[action]++
	}
	return manual["observe"] <= 64 && manual["cancel"] <= 32 && manual["reconcile"] <= 32
}

type responseTranscript struct {
	sequence               int64
	acknowledged, terminal bool
	controls               map[[2]string]bool
}

func validateResponses(owner *admission.Validator, inv *InvocationState, request []byte, controls map[string]binding.BackendOperationControlV1) error {
	transcript := responseTranscript{controls: make(map[[2]string]bool)}
	ordinary := 0
	for _, response := range inv.Responses {
		message, err := transcript.advance(response, inv.Consumed)
		if err != nil {
			return err
		}
		control, err := transcript.controlEvidence(message, controls, inv.Delivered)
		if err != nil {
			return err
		}
		data, err := json.Marshal(response)
		if err != nil {
			return invalidRecord()
		}
		if _, validateErr := owner.Validate("backend-operation-response-v1", data, recordLimits(), responseContext{request: request, control: control}); validateErr != nil {
			return invalidRecord()
		}
		action, _ := controls[message.ControlID].Action.Value()
		operatorRecovery := (action == "cancel" || action == "reconcile") && !slices.Contains(inv.Automatic, message.ControlID)
		if message.Kind != responseOutcome && !operatorRecovery {
			ordinary++
		}
	}
	if ordinary > 768 {
		return invalidRecord()
	}
	return nil
}

func (transcript *responseTranscript) advance(response binding.BackendOperationResponseV1, consumed bool) (backendMessage, error) {
	var message backendMessage
	sequence, _ := response.Sequence.Value()
	number, err := sequence.Int64()
	body, _ := response.Message.Value()
	if err != nil || number <= transcript.sequence || json.Unmarshal(body, &message) != nil {
		return backendMessage{}, invalidRecord()
	}
	transcript.sequence = number
	if !transcript.permit(message, consumed) {
		return backendMessage{}, invalidRecord()
	}
	return message, nil
}

func (transcript *responseTranscript) permit(message backendMessage, consumed bool) bool {
	if transcript.terminal && message.Kind != "control" && message.Kind != "reconciliation" {
		return false
	}
	switch message.Kind {
	case "admission":
		if transcript.acknowledged {
			return false
		}
		transcript.terminal = message.Disposition == "refused"
	case "acknowledgement":
		if transcript.acknowledged || !consumed {
			return false
		}
		transcript.acknowledged = message.Disposition == stateAccepted
		transcript.terminal = !transcript.acknowledged
	case "progress", responseOutcome:
		if !transcript.acknowledged {
			return false
		}
		transcript.terminal = message.Kind == responseOutcome
	}
	return true
}

func (transcript *responseTranscript) controlEvidence(message backendMessage, controls map[string]binding.BackendOperationControlV1, delivered []string) ([]byte, error) {
	if message.ControlID == "" {
		return nil, nil
	}
	control, found := controls[message.ControlID]
	key := [2]string{message.ControlID, message.Kind}
	if !found || !slices.Contains(delivered, message.ControlID) || transcript.controls[key] {
		return nil, invalidRecord()
	}
	transcript.controls[key] = true
	raw, err := json.Marshal(control)
	if err != nil {
		return nil, invalidRecord()
	}
	return raw, nil
}

func validateWorkflow(owner *admission.Validator, input operationWire, context OperationAdmissionContext) error {
	workflow := input.Workflow
	id, _ := input.Receipt.OperationId.Value()
	if !validText(workflow.RootOperationID, 256) || !validDigest(workflow.ProgramDigest) || workflow.Sequence < 0 {
		return invalidRecord()
	}
	switch workflow.Kind {
	case "root":
		if id != workflow.RootOperationID || workflow.PredecessorRevision != nil || workflow.Response != nil || workflow.DispatchStarted != nil {
			return invalidRecord()
		}
	case workflowCheckpoint:
		if !validWorkflowCheckpoint(workflow, context.ParentOperationID) {
			return invalidRecord()
		}
	case "response":
		if workflow.PredecessorRevision != nil || workflow.Response == nil || workflow.Dispatch == nil || input.Invocation == nil || workflow.DispatchStarted != nil {
			return invalidRecord()
		}
	default:
		return invalidRecord()
	}
	if err := validateWorkflowDispatch(owner, workflow); err != nil {
		return err
	}
	state, _ := input.Status.State.Value()
	if err := validateWorkflowContinuation(workflow, string(state)); err != nil {
		return err
	}
	return validateWorkflowResponse(owner, workflow, string(state))
}

func validateWorkflowContinuation(workflow *WorkflowState, state string) error {
	if len(workflow.Continuation) == 0 {
		return nil
	}
	if workflow.Kind != workflowCheckpoint || state != stateSucceeded {
		return invalidRecord()
	}
	parsed, err := ingress.Parse(workflow.Continuation, recordLimits(), ingress.Object)
	header, _ := parsed.(map[string]any)
	if err != nil || header["schema_version"] != "runtime-workflow-continuation/v1" {
		return invalidRecord()
	}
	return nil
}

func validWorkflowCheckpoint(workflow *WorkflowState, parent *string) bool {
	if workflow.PredecessorRevision == nil || *workflow.PredecessorRevision < 0 ||
		parent == nil || *parent != workflow.RootOperationID {
		return false
	}
	if workflow.Dispatch != nil {
		predecessor, _ := workflow.Dispatch.PredecessorRevision.Value()
		revision, err := predecessor.Int64()
		if err != nil || revision != *workflow.PredecessorRevision {
			return false
		}
	}
	return true
}

func validateWorkflowDispatch(owner *admission.Validator, workflow *WorkflowState) error {
	if workflow.Dispatch == nil {
		return nil
	}
	root, _ := workflow.Dispatch.RootOperationId.Value()
	program, _ := workflow.Dispatch.ProgramDigest.Value()
	if root != workflow.RootOperationID || program != workflow.ProgramDigest {
		return invalidRecord()
	}
	return localCarrier(owner, "workflow-step-dispatch-v1", *workflow.Dispatch)
}

func validateWorkflowResponse(owner *admission.Validator, workflow *WorkflowState, state string) error {
	if workflow.Response == nil {
		return nil
	}
	if workflow.Dispatch == nil || workflow.Kind == workflowCheckpoint && state != stateSucceeded ||
		workflow.DispatchStarted != nil && !*workflow.DispatchStarted {
		return invalidRecord()
	}
	if err := localCarrier(owner, "workflow-step-response-v1", *workflow.Response); err != nil {
		return err
	}
	dispatch, err := json.Marshal(workflow.Dispatch)
	if err != nil {
		return invalidRecord()
	}
	checksum, err := admission.WorkflowStepDispatchDigest(owner, dispatch)
	retained, _ := workflow.Response.DispatchDigest.Value()
	responded, _ := workflow.Response.DispatchId.Value()
	expected, _ := workflow.Dispatch.DispatchId.Value()
	observed, _ := workflow.Response.Observations.Value()
	digests, _ := workflow.Dispatch.ObservationDigests.Value()
	if err != nil || checksum != retained || responded != expected || !maps.Equal(observed, digests) {
		return invalidRecord()
	}
	return nil
}

// ValidateInvocationTransition checks immutable invocation authority and audit binding.
func ValidateInvocationTransition(expected, record OperationRecord, audit AuditEvent) error {
	if expected == nil || record == nil || expected.ClaimIdentity() != record.ClaimIdentity() ||
		expected.RequestFingerprint() != record.RequestFingerprint() ||
		expected.LegacyRequestCommitment() != record.LegacyRequestCommitment() ||
		!sameWire(expected.Receipt(), record.Receipt()) {
		return ErrConflict
	}
	id, _ := record.Receipt().OperationId.Value()
	updated, _ := record.Status().UpdatedAt.Value()
	ctx := record.AdmissionContext()
	if audit.OperationID != id || audit.Target != ctx.TargetScope {
		return ErrConflict
	}
	before, after := OperationData(expected), OperationData(record)
	if audit.Action == "operation_workflow_dispatch" {
		return validateWorkflowDispatchGrant(before, after, audit, ctx.ActorID)
	}
	if !recordEvidenceExtends(ctx, before, after, audit) {
		return ErrConflict
	}
	switch audit.Action {
	case "operation_supervision":
		return validateSupervisionTransition(before, after, audit)
	case "operation_worker_control", "operation_worker_response":
		return validateWorkerTransition(before, after, audit)
	case "authorize_participant_action":
		return validateParticipantAuthorization(ctx, before, after, audit)
	}
	if audit.Timestamp != updated || audit.Identity != ctx.ActorID {
		return ErrConflict
	}
	if RecordsEqual(expected, record) || validAuditedOperationProgress(before, after, audit.Action) {
		return nil
	}
	return ErrConflict
}

func recordEvidenceExtends(scope OperationAdmissionContext, before, after OperationRecordData, audit AuditEvent) bool {
	return (!schedulingLinkContract(before.ParticipantResult) || sameWire(before.ParticipantResult, after.ParticipantResult)) && toolActionExtends(before.ParticipantResult, after.ParticipantResult) && deliveryToolExtends(before, after) &&
		deliveryInvocationExtends(before.ParticipantResult, after.ParticipantResult) && invocationExtends(before.Invocation, after.Invocation) && workflowExtends(before.Workflow, after.Workflow) &&
		sameWire(before.Inject, after.Inject) && (before.InjectOutcome == nil || sameWire(before.InjectOutcome, after.InjectOutcome)) &&
		(before.InjectEvidence == nil || sameWire(before.InjectEvidence, after.InjectEvidence)) &&
		(claimCancellationLink(scope, before) == nil || validCancellationClaimTransition(scope, before, after, audit))
}

func validCancellationClaimTransition(scope OperationAdmissionContext, before, after OperationRecordData, audit AuditEvent) bool {
	prior, _ := before.Status.State.Value()
	if prior != stateRunning || sameWire(before.ParticipantResult, after.ParticipantResult) {
		return true
	}
	state, _ := after.Status.State.Value()
	if scope.ParentOperationID != nil && strings.HasPrefix(before.IdempotencyKey, "control-effect:") &&
		audit.Action == "record_participant_control_realization" && (state == stateSucceeded || state == stateFailed) {
		var projection struct {
			Contract string `json:"contract_id"`
		}
		return json.Unmarshal(after.ParticipantResult, &projection) == nil && projection.Contract == "participant-control-effect-realization"
	}
	return state == stateCancelled && audit.Action == participantControlKind+"_terminal" && after.ParticipantResult == nil
}

func validateParticipantAuthorization(scope OperationAdmissionContext, before, after OperationRecordData, audit AuditEvent) error {
	state, _ := before.Status.State.Value()
	updated, _ := before.Status.UpdatedAt.Value()
	heads := after.ResultHistoryHeads
	after.ResultHistoryHeads = before.ResultHistoryHeads
	if !audit.Allowed || audit.Reason != "authorized" ||
		audit.Identity != scope.ActorID || audit.Timestamp != updated || state != stateRunning ||
		before.Invocation != nil && before.Invocation.MixedBinding == nil || before.Workflow != nil || len(before.ResultHistoryHeads) != 0 ||
		!sameWire(before, after) || !authorizationAdvances(scope.OperationKind, before.DecisionHistoryHeads, heads) {
		return ErrConflict
	}
	return nil
}

// authorizationAdvances binds each authorization to its own cut. Governed
// action ingress is a participant crossing and advances its crossing head.
// A mixed lifecycle action advances only its composition head.
func authorizationAdvances(kind string, before, after map[string]*string) bool {
	crossing, advanced := advancesCrossingHead(before, after)
	switch kind {
	case participantCrossingKind:
		return advanced && crossing
	case participantActionKind:
		return advanced && !crossing
	default:
		return false
	}
}

const mixedHistory = "mixed_composition_history"

// advancesCrossingHead reports whether the advanced cut includes a
// participant crossing head, and whether after advances exactly one valid
// crossing or composition cut.
func advancesCrossingHead(before, after map[string]*string) (crossing, advanced bool) {
	if len(before) != len(after) {
		return false, false
	}
	changed := map[string]string{}
	for key, next := range after {
		previous, known := before[key]
		if !known {
			return false, false
		}
		if sameOptional(previous, next) {
			continue
		}
		history, participant, found := strings.Cut(key, ":")
		if !found || participant == "" || next == nil || changed[history] != "" {
			return false, false
		}
		if history != "participant_crossing_history" && history != "participant_control_evaluation_history" && history != mixedHistory {
			return false, false
		}
		changed[history] = participant
	}
	participant, evaluation := changed["participant_crossing_history"], changed["participant_control_evaluation_history"]
	if participant == "" {
		// A mixed lifecycle authorization advances only its composition cut.
		return false, evaluation == "" && changed[mixedHistory] != ""
	}
	return true, evaluation == "" || evaluation == participant
}

func validAuditedOperationProgress(before, after OperationRecordData, action string) bool {
	return validOperationStateTransition(before, after) || action == "operation_invocation" && validInvocationProgress(before, after)
}

func validInvocationProgress(before, after OperationRecordData) bool {
	prior, _ := before.Status.State.Value()
	next, _ := after.Status.State.Value()
	if before.Invocation == nil || after.Invocation == nil || prior != next || prior != stateRunning && prior != stateAccepted {
		return false
	}
	before.Invocation = after.Invocation
	before.Status.UpdatedAt = after.Status.UpdatedAt
	return sameWire(before, after)
}

func validateWorkflowDispatchGrant(before, after OperationRecordData, audit AuditEvent, actor string) error {
	prior, next := before.Workflow, after.Workflow
	state, _ := before.Status.State.Value()
	updated, _ := after.Status.UpdatedAt.Value()
	if prior == nil || next == nil || prior.Kind != workflowCheckpoint ||
		prior.DispatchStarted == nil || *prior.DispatchStarted || next.DispatchStarted == nil || !*next.DispatchStarted ||
		state != stateRunning || !audit.Allowed || audit.Identity != actor || audit.Timestamp != updated {
		return ErrConflict
	}
	next.DispatchStarted = prior.DispatchStarted
	before.Status.UpdatedAt = after.Status.UpdatedAt
	if !sameWire(before, after) {
		return ErrConflict
	}
	return nil
}

func validOperationStateTransition(before, after OperationRecordData) bool {
	prior, _ := before.Status.State.Value()
	next, _ := after.Status.State.Value()
	switch prior {
	case stateAccepted:
		return next == stateRunning || next == stateCancelled || next == stateIndeterminate
	case stateRunning:
		return next == stateSucceeded || next == stateFailed || next == stateCancelled || next == stateIndeterminate
	default:
		return false
	}
}

func workflowExtends(before, after *WorkflowState) bool {
	if before == nil || after == nil || before.Kind != workflowCheckpoint {
		return sameWire(before, after)
	}
	next := *after
	if before.Response == nil {
		next.Response = nil
	}
	if len(before.Continuation) == 0 {
		next.Continuation = nil
	}
	return sameWire(before, &next)
}

func validateWorkerTransition(before, after OperationRecordData, audit AuditEvent) error {
	prior, next := before.Invocation, after.Invocation
	if !audit.Allowed || !validText(audit.Timestamp, 64) || prior == nil || next == nil ||
		prior.Delivery == nil || prior.Delivery.Reference.WorkerID != audit.Identity || !prior.Consumed ||
		prior.Reserved != next.Reserved || !sameOptional(prior.ReleaseCommitment, next.ReleaseCommitment) ||
		len(prior.Controls) != len(next.Controls) || len(prior.Automatic) != len(next.Automatic) {
		return ErrConflict
	}
	before.Invocation, after.Invocation = nil, nil
	if !sameWire(before, after) {
		return ErrConflict
	}
	delivered := len(next.Delivered) - len(prior.Delivered)
	responses := len(next.Responses) - len(prior.Responses)
	if audit.Action == "operation_worker_control" && delivered == 1 && responses == 0 ||
		audit.Action == "operation_worker_response" && delivered == 0 && responses == 1 {
		return nil
	}
	return ErrConflict
}

func validateSupervisionTransition(before, after OperationRecordData, audit AuditEvent) error {
	if !audit.Allowed || before.Invocation == nil || after.Invocation == nil || !validText(audit.Timestamp, 64) {
		return ErrConflict
	}
	prior, next := before.Invocation, after.Invocation
	before.Invocation, after.Invocation = nil, nil
	if !sameWire(before, after) || prior.Consumed != next.Consumed || prior.Reserved != next.Reserved ||
		!sameOptional(prior.ReleaseCommitment, next.ReleaseCommitment) || !sameWire(prior.Delivery, next.Delivery) {
		return ErrConflict
	}
	added := next.Controls[len(prior.Controls):]
	delivered := next.Delivered[len(prior.Delivered):]
	responses := next.Responses[len(prior.Responses):]
	automatic := next.Automatic[len(prior.Automatic):]
	if len(added) != 0 {
		actor, _ := added[0].ActorId.Value()
		id, _ := added[0].ControlId.Value()
		if len(added) == 1 && actor == audit.Identity && len(responses) == 0 &&
			(len(delivered) == 0 || slices.Equal(delivered, []string{id})) &&
			(len(automatic) == 0 || slices.Equal(automatic, []string{id})) {
			return nil
		}
		return ErrConflict
	}
	if len(delivered) != 0 || len(automatic) != 0 || len(responses) != 1 {
		return ErrConflict
	}
	return validateSupervisionObservation(next, responses[0], audit.Identity)
}

func validateSupervisionObservation(next *InvocationState, response binding.BackendOperationResponseV1, actorID string) error {
	body, _ := response.Message.Value()
	var message backendMessage
	if json.Unmarshal(body, &message) != nil {
		return ErrConflict
	}
	for _, control := range next.Controls {
		actor, _ := control.ActorId.Value()
		id, _ := control.ControlId.Value()
		action, _ := control.Action.Value()
		if actor == actorID && slices.Contains(next.Delivered, id) &&
			(message.ControlID == id || message.ControlID == "" && action == "observe") {
			return nil
		}
	}
	return ErrConflict
}

func invocationExtends(prior, next *InvocationState) bool {
	if prior == nil || next == nil {
		return prior == next
	}
	return sameWire(prior.Request, next.Request) && prior.Native == next.Native &&
		(!prior.Consumed || next.Consumed) && (prior.Reserved || !next.Reserved) &&
		(prior.ReleaseCommitment == nil || sameOptional(prior.ReleaseCommitment, next.ReleaseCommitment)) &&
		(prior.Delivery == nil && !prior.Consumed || sameWire(prior.Delivery, next.Delivery)) &&
		hasWirePrefix(prior.Responses, next.Responses) && hasWirePrefix(prior.Controls, next.Controls) &&
		hasWirePrefix(prior.Delivered, next.Delivered) && hasWirePrefix(prior.Automatic, next.Automatic) &&
		mixedInvocationExtends(prior, next)
}

func hasWirePrefix[T any](prior, next []T) bool {
	return len(prior) <= len(next) && slices.EqualFunc(prior, next[:len(prior)], func(a, b T) bool { return sameWire(a, b) })
}
