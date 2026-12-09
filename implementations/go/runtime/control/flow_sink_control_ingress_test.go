package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const privateControlSinkFailure = "synthetic private final-sink policy detail"

type controlIngressFlowCase struct {
	name, want, capability, history, mismatch string
	resolverError, invalidResolution          bool
}

func TestRuntimeControlIngressRefusesNonPermittingFinalSink(t *testing.T) {
	template := controlIngressFlowTemplate(t)
	for _, test := range controlIngressFlowCases() {
		t.Run(test.name, func(t *testing.T) {
			checkControlIngressFinalSink(t, template, test)
		})
	}
}

func controlIngressFlowCases() []controlIngressFlowCase {
	return []controlIngressFlowCase{
		{name: "matching permit", want: policyPermit},
		{name: "capability denies", want: policyDeny, capability: policyDeny},
		{name: "capability unsupported", want: policyUnsupported, capability: policyUnsupported},
		{name: "history stale", want: "stale", history: "stale"},
		{name: "history unresolved", want: policyUnresolved, history: policyUnresolved},
		{name: "different history head", want: policyUnresolved, mismatch: "heads"},
		{name: "resolver error", want: policyUnresolved, resolverError: true},
		{name: "invalid typed resolution", want: policyUnresolved, invalidResolution: true},
		{name: "different crossing decision", want: policyUnresolved, mismatch: "decision"},
		{name: "different audience", want: policyUnresolved, mismatch: "audience"},
	}
}

func controlIngressFlowTemplate(t *testing.T) string {
	t.Helper()
	template, err := os.ReadFile("../../contract/admission/testdata/flow-resolution.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(template)
}

func TestRuntimeActionAndStatusRefuseNonPermittingFinalSink(t *testing.T) {
	template := controlIngressFlowTemplate(t)
	cases := controlIngressFlowCases()[1:]
	cases = append(cases, controlIngressFlowCase{name: "different sink kind", want: policyUnresolved, mismatch: "sink-kind"})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Run("governed action", func(t *testing.T) {
				checkActionFinalSinkRefusal(t, template, test)
			})
			t.Run("status view", func(t *testing.T) {
				checkStatusFinalSinkRefusal(t, template, test)
			})
		})
	}
}

func checkActionFinalSinkRefusal(t *testing.T, template string, test controlIngressFlowCase) {
	t.Helper()
	owner := governedProductionTestOwner(t)
	identity, request, _, backend := prepareGovernedTestAction(t, owner, "", nil)
	resolver := &controlIngressFlowResolver{owner: owner, template: template, test: test}
	owner.flow, owner.requireFlow = resolver, true
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkApplicableFinalSink(t, owner, resolver, "action-argument")
	checkGovernedCut(t, backend, receipt, policyDeny, stateFailed, 0, 2)
	operation, _ := receipt.OperationId.Value()
	assertFinalSinkOperationRefusal(t, owner, identity, test.want, operation, receipt)
}

func checkStatusFinalSinkRefusal(t *testing.T, template string, test controlIngressFlowCase) {
	t.Helper()
	fixture := prepareStatusFinalSink(t, template, test)
	view, _, err := fixture.service.ReadStatus(t.Context(), fixture.identity, fixture.identity.participant, fixture.scope)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || view != nil || fixture.backend.calls != 0 {
		t.Fatalf("the refused status view returned the wrong result or reached the backend: %v", err)
	}
	checkApplicableFinalSink(t, fixture.owner, fixture.resolver, "participant-output")
	assertFinalSinkOperationRefusal(t, fixture.owner, fixture.identity, test.want, "", err.Error())
}

type statusFinalSinkFixture struct {
	owner    *runtimeOwner
	identity governedTestIdentity
	backend  *governedTestBackend
	resolver *controlIngressFlowResolver
	service  ParticipantService
	scope    ParticipantViewScope
}

func prepareStatusFinalSink(t *testing.T, template string, test controlIngressFlowCase) statusFinalSinkFixture {
	t.Helper()
	owner := governedProductionTestOwner(t)
	identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	owner.target.manifest = crossingManifest(t, "participant_ingress_admission", "participant_egress_projection", "participant_transformation")
	resolver := &controlIngressFlowResolver{owner: owner, template: template, test: test}
	owner.flow, owner.requireFlow = resolver, true
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	action, ok := request.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("expected the governed action fixture")
	}
	return statusFinalSinkFixture{owner: owner, identity: identity, backend: backend, resolver: resolver, service: service,
		scope: ParticipantViewScope{IdempotencyKey: "final-sink-status", Evidence: &action.evidence}}
}

func assertFinalSinkOperationRefusal(t *testing.T, owner *runtimeOwner, identity governedTestIdentity, disposition, expectedID string, public any) {
	t.Helper()
	ctx := t.Context()
	audit, err := owner.store.ReadAudit(ctx)
	if err != nil || len(audit) == 0 {
		t.Fatalf("no audit was retained: %v", err)
	}
	refused := audit[len(audit)-1]
	if refused.Allowed || refused.Reason != "flow-sink-denied" || refused.Details["flow_final_disposition"] != disposition ||
		expectedID != "" && refused.OperationID != expectedID {
		t.Fatalf("unexpected final-sink audit reason %s and details %v", refused.Reason, refused.Details)
	}
	status, err := owner.Operation(ctx, identity, refused.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	assertFinalSinkRefusalEvidence(t, owner, identity.participant, refused.OperationID, status, refused, public)
}

func assertFinalSinkRefusalEvidence(t *testing.T, owner *runtimeOwner, participant, operation string, status binding.OperationStatusV1,
	audit provider.AuditEvent, public any) {
	t.Helper()
	state, _ := status.State.Value()
	findings, _ := status.Diagnostics.Value()
	if state != stateFailed || len(findings) != 2 {
		t.Fatalf("final-sink refusal status = %s with %d findings", state, len(findings))
	}
	code, _ := findings[0].Code.Value()
	address, _ := findings[0].Address.Value()
	terminalCode, _ := findings[1].Code.Value()
	if code != "runtime.participant-flow-sink-denied" || address != "/"+participant || terminalCode != "runtime.control-plane.operation-failed" {
		t.Fatalf("final-sink refusal recorded diagnostic %q at %q", code, address)
	}
	ctx := t.Context()
	records, err := owner.store.LoadRecords(ctx)
	if err != nil || records[operation] == nil || provider.OperationData(records[operation]).ParticipantResult != nil {
		t.Fatalf("final-sink refusal lost the operation or retained a payload: %v", err)
	}
	cut, err := owner.store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	histories, _ := cut.Snapshot.ParticipantCrossingHistory.Value()
	behavior, _ := cut.Snapshot.ParticipantBehaviorHistory.Value()
	if len(histories[participant]) != 2 || len(behavior) != 0 {
		t.Fatal("final-sink refusal recorded a delivery or participant action")
	}
	if bytes.Contains(marshalControlWitness([]any{public, status, audit, histories}), []byte(privateControlSinkFailure)) {
		t.Fatal("the final-sink refusal disclosed private callback details")
	}
}

func checkControlIngressFinalSink(t *testing.T, template string, test controlIngressFlowCase) {
	t.Helper()
	owner := governedProductionTestOwner(t)
	actor, proposal, evidence, _ := prepareProposalIngress(t, owner, policyPermit)
	resolver := &controlIngressFlowResolver{owner: owner, template: template, test: test}
	owner.flow, owner.requireFlow = resolver, true
	baseline, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, proposal, evidence, "control-ingress-final-sink")
	if err != nil {
		t.Fatal(err)
	}
	checkApplicableFinalSink(t, owner, resolver, participantCrossingKind)
	assertControlIngressFlowOutcome(t, owner, actor, receipt, baseline, test.want)
}

func checkApplicableFinalSink(t *testing.T, owner *runtimeOwner, resolver *controlIngressFlowResolver, kind string) {
	t.Helper()
	if resolver.setupErr != nil || resolver.calls != 1 || resolver.kind != kind {
		t.Fatalf("public entry point did not reach the configured final sink: fixture error %v, calls %d, kind %s", resolver.setupErr, resolver.calls, resolver.kind)
	}
	if !resolver.test.resolverError && !resolver.test.invalidResolution {
		if _, err := owner.validator.Validate("participant-flow-control-relation-v1", marshalControlWitness(resolver.resolution.Relation),
			snapshotLimits(), resolver.resolution.Context); err != nil {
			t.Fatalf("test fixture failed independent final-sink admission: %v", err)
		}
	}
}

type controlIngressFlowResolver struct {
	owner      *runtimeOwner
	template   string
	test       controlIngressFlowCase
	resolution FlowSinkResolution
	setupErr   error
	calls      int
	kind       string
}

func (r *controlIngressFlowResolver) ResolveFlowSinkDecision(_ context.Context, request FlowSinkRequest) (FlowSinkResolution, error) {
	r.calls++
	r.kind = request.SinkKind
	if r.test.resolverError {
		return FlowSinkResolution{}, errors.New(privateControlSinkFailure)
	}
	if r.test.invalidResolution {
		return FlowSinkResolution{}, nil
	}
	r.resolution, r.setupErr = r.buildResolution(request)
	return r.resolution, r.setupErr
}

func (r *controlIngressFlowResolver) buildResolution(request FlowSinkRequest) (FlowSinkResolution, error) {
	decisionEnvelope, err := transportObject(request.Crossing.Decision)
	if err != nil {
		return FlowSinkResolution{}, err
	}
	decisionID := controlText(controlChild(decisionEnvelope, "occurrence"), "decision_id")
	audience, heads := request.Intent.AudienceScopeRef, request.ExpectedHistoryHeadRefs
	sinkKind := request.SinkKind
	switch r.test.mismatch {
	case "decision":
		decisionID = "crossing-decision.foreign"
	case "audience":
		audience = "audience:wrong-control-sink"
	case "heads":
		heads = []string{"history-head:stale.1"}
	case "sink-kind":
		sinkKind = "participant-output"
		if request.SinkKind == sinkKind {
			sinkKind = "action-argument"
		}
	}
	fixture := strings.NewReplacer("participants.red.operator", request.Intent.ParticipantAddress, "episode-1", request.Intent.EpisodeID,
		"audience:red-operator", audience, "crossing-decision.1", decisionID).Replace(r.template)
	var golden flowSinkEvidenceFixture
	if decodeErr := json.Unmarshal([]byte(fixture), &golden); decodeErr != nil {
		return FlowSinkResolution{}, decodeErr
	}
	if bindErr := r.test.bindSinkCoordinates(&golden, sinkKind, heads); bindErr != nil {
		return FlowSinkResolution{}, bindErr
	}
	witness, err := newFlowSinkWitness(r.owner, golden)
	return FlowSinkResolution{Relation: golden.Relation, Context: witness}, err
}

func (t controlIngressFlowCase) bindSinkCoordinates(golden *flowSinkEvidenceFixture, sinkKind string, heads []string) error {
	golden.Sink.Kind = sinkKind
	golden.ActionResolution.Sink, golden.CapabilityResolution.Sink, golden.HistoryResolution.Sink = golden.Sink, golden.Sink, golden.Sink
	golden.HistoryResolution.Heads = heads
	if t.capability != "" {
		golden.CapabilityResolution.Disposition = t.capability
	}
	if t.history != "" {
		golden.HistoryResolution.Disposition = t.history
	}
	doc, err := transportObject(golden.Relation)
	if err != nil {
		return err
	}
	sink := controlIndexedRows(doc["sink_decisions"], "decision_id")["sink-decision.1"]
	controlChild(sink, "sink")["sink_kind"] = sinkKind
	sink["expected_history_head_refs"] = heads
	if t.capability != "" || t.history != "" {
		sink["final_disposition"], sink["reason_code"] = t.want, "participant-flow-sink-"+t.want
	}
	return encodeTo(doc, &golden.Relation)
}

func assertControlIngressFlowOutcome(t *testing.T, owner *runtimeOwner, actor policyTestIdentity, receipt binding.OperationReceiptV1,
	baseline provider.SnapshotState, disposition string) {
	t.Helper()
	ctx := t.Context()
	id, _ := receipt.OperationId.Value()
	snapshot, err := owner.store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state, err := owner.Operation(ctx, actor, id)
	if err != nil {
		t.Fatal(err)
	}
	controls, _ := snapshot.Snapshot.ParticipantControlHistory.Value()
	crossings, _ := snapshot.Snapshot.ParticipantCrossingHistory.Value()
	audit, err := owner.store.ReadAudit(ctx)
	if err != nil || len(audit) != 1 || audit[0].OperationID != id || len(crossings[actor.participant]) != 2 || snapshot.Revision != baseline.Revision+1 {
		t.Fatalf("control ingress did not retain the exact crossing, operation, and audit: %v", err)
	}
	wantState, wantControls, wantReason := stateFailed, 0, "flow-sink-refused"
	if disposition == policyPermit {
		wantState, wantControls, wantReason = stateSucceeded, 1, ""
	}
	status, _ := state.State.Value()
	if string(status) != wantState || len(controls) != wantControls || len(controls[actor.participant]) != wantControls || audit[0].Reason != wantReason ||
		audit[0].Details["flow_final_disposition"] != disposition {
		t.Fatalf("sink disposition %q produced status %s, %d controls and audit %v", disposition, status, len(controls[actor.participant]), audit[0].Details)
	}
	public := marshalControlWitness([]any{receipt, state, audit, crossings})
	if bytes.Contains(public, []byte(privateControlSinkFailure)) {
		t.Fatal("the final-sink refusal disclosed private callback details")
	}
}
