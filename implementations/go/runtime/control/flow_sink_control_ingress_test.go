package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const privateControlSinkFailure = "synthetic private final-sink policy detail"

type controlIngressFlowCase struct {
	name, want, capability, history, mismatch string
	resolverError, invalidResolution          bool
}

func TestRuntimeControlIngressRefusesNonPermittingFinalSink(t *testing.T) {
	template, err := os.ReadFile("../../contract/admission/testdata/flow-resolution.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []controlIngressFlowCase{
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
	} {
		t.Run(test.name, func(t *testing.T) {
			checkControlIngressFinalSink(t, template, test)
		})
	}
}

func checkControlIngressFinalSink(t *testing.T, template []byte, test controlIngressFlowCase) {
	t.Helper()
	owner := governedProductionTestOwner(t)
	actor, proposal, evidence, _ := prepareProposalIngress(t, owner, policyPermit)
	resolver := &controlIngressFlowResolver{owner: owner, template: string(template), test: test}
	owner.flow, owner.requireFlow = resolver, true
	baseline, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.RecordParticipantControl(t.Context(), actor, actor.participant, proposal, evidence, "control-ingress-final-sink")
	if err != nil || resolver.setupErr != nil || resolver.calls != 1 || resolver.kind != participantCrossingKind {
		t.Fatalf("control ingress did not reach the configured final sink: %v, fixture error %v, calls %d, kind %s",
			err, resolver.setupErr, resolver.calls, resolver.kind)
	}
	if !test.resolverError && !test.invalidResolution {
		if _, err := owner.validator.Validate("participant-flow-control-relation-v1", marshalControlWitness(resolver.resolution.Relation),
			snapshotLimits(), resolver.resolution.Context); err != nil {
			t.Fatalf("test fixture failed independent final-sink admission: %v", err)
		}
	}
	assertControlIngressFlowOutcome(t, owner, actor, receipt, baseline, test.want)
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
	switch r.test.mismatch {
	case "decision":
		decisionID = "crossing-decision.foreign"
	case "audience":
		audience = "audience:wrong-control-sink"
	case "heads":
		heads = []string{"history-head:stale.1"}
	}
	fixture := strings.NewReplacer("participants.red.operator", request.Intent.ParticipantAddress, "episode-1", request.Intent.EpisodeID,
		"audience:red-operator", audience, "crossing-decision.1", decisionID).Replace(r.template)
	var golden flowSinkEvidenceFixture
	if decodeErr := json.Unmarshal([]byte(fixture), &golden); decodeErr != nil {
		return FlowSinkResolution{}, decodeErr
	}
	if bindErr := r.test.bindSinkCoordinates(&golden, request.SinkKind, heads); bindErr != nil {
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
