package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// The tests in this file port implementations/python/tests/test_issue_1829_delivery_tool_gates.py.

// deliveryToolCall is the probe request of the port with another tool call id.
func deliveryToolCall(port backend.DeliveryToolActionPort, call string) runtimecontract.ToolActionRequest {
	request := deliveryToolRequest(port)
	request.ToolCallID = call
	return request
}

// deliveryExpiredSDL ends the shared-time deadline at tick four, before the delivery reaches the clock.
func deliveryExpiredSDL() []string {
	replacements := deliveryTemporalSDL()
	last := len(replacements) - 1
	replacements[last] = strings.Replace(replacements[last], "    end: {tick: 5}\n", "    end: {tick: 4}\n", 1)
	return replacements
}

// deliveryConflictingSDL declares that two probe tools change the same node state.
func deliveryConflictingSDL() []string {
	replacements := deliveryToolSDL()
	replacements[1] = strings.Replace(replacements[1], "    failure_classes: [backend_error, unknown]\n", `    failure_classes: [backend_error, unknown]
    interactions:
      - interaction_class: shared_state_change
        target: nodes.web
        rationale: Both tools update the same declared node state.
        shared_state_refs: [nodes.web]
`, 1)
	return replacements
}

// Python: test_expired_deadline_yields_no_dispatch_grant.
func TestRuntimeExpiredDeliveryToolDeadlineYieldsNoDispatchGrant(t *testing.T) {
	var refusal error
	rig := newDeliveryToolRigFor(t, deliveryExpiredSDL(), nil)
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
		if err != nil || !decision.Admitted {
			refusal = errors.Join(err, errors.New("tool admission refused: "+deref(decision.Refusal)))
			return deliveryOutcome("failed"), nil
		}
		grant, err := port.Dispatch(ctx, *decision.ActionInstanceID)
		if err != nil || deref(grant.Refusal) != refuseTemporalUnmet {
			refusal = errors.Join(err, errors.New("dispatch was not refused as an unmet guarantee: "+deref(grant.Refusal)))
		}
		return deliveryOutcome("succeeded"), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || refusal != nil {
		t.Fatal(err, refusal)
	}
	events := rig.behavior(t)
	if len(events) == 0 {
		t.Fatal("the withheld tool left no history")
	}
	terminal := events[len(events)-1]
	assessments := asList(terminal["temporal_assessments"])
	if asObject(terminal["invocation_tool_context"])["settlement"] != "withheld" || len(assessments) == 0 || asObject(assessments[0])["status"] == "met" {
		t.Fatalf("the expired tool settled as %v", terminal)
	}
}

// Python: test_each_tool_gate_refuses_before_dispatch.
func TestRuntimeEachDeliveryToolGateRefusesBeforeDispatch(t *testing.T) {
	for _, gate := range []string{"crossing", "sink"} {
		for _, stage := range []string{deliveryToolStageAdmit, deliveryToolStageDispat} {
			t.Run(gate+"/"+stage, func(t *testing.T) { checkRuntimeEachDeliveryToolGateRefusesBeforeDispatch(t, gate, stage) })
		}
	}
}

func checkRuntimeEachDeliveryToolGateRefusesBeforeDispatch(t *testing.T, gate string, stage string) {
	t.Helper()
	var failure error
	rig := newDeliveryToolRigFor(t, deliveryToolSDL(), nil)
	sink := &controlIngressFlowResolver{owner: rig.owner, template: controlIngressFlowTemplate(t),
		test: controlIngressFlowCase{want: "deny", capability: "deny"}}
	deny := func() {
		if gate == "crossing" {
			requireType[*deliveryToolPolicy](t, rig.owner.crossing).denyAdmission = true
			return
		}
		rig.owner.flow, rig.owner.requireFlow = sink, true
	}
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		failure = refuseAtStage(ctx, rig, port, stage, deny)
		return deliveryOutcome("succeeded"), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	if gate == "sink" && (sink.calls == 0 || sink.setupErr != nil) {
		t.Fatalf("the sink refusal did not come from a deny relation: %d calls, %v", sink.calls, sink.setupErr)
	}
	for _, event := range rig.behavior(t) {
		if asObject(event["action_result"])["status"] == "succeeded" {
			t.Fatalf("a refused gate recorded a succeeded tool: %v", event)
		}
	}
}

func refuseAtStage(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort, stage string, deny func()) error {
	if stage == deliveryToolStageAdmit {
		deny()
	}
	decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil {
		return err
	}
	if stage == deliveryToolStageAdmit {
		if decision.Admitted {
			return errors.New("a denied gate admitted the tool")
		}
		return nil
	}
	if !decision.Admitted {
		return errors.New("tool admission refused: " + deref(decision.Refusal))
	}
	deny()
	grant, err := port.Dispatch(ctx, *decision.ActionInstanceID)
	if err != nil || grant.Accepted {
		return errors.Join(err, errors.New("a denied gate granted the dispatch"))
	}
	return nil
}

// Python: test_conflicting_effects_reserve_capacity_until_known_settlement.
func TestRuntimeConflictingDeliveryToolsReserveCapacityUntilKnownSettlement(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "completed", true: "uncertain"}[uncertain], func(t *testing.T) {
			var failure error
			rig := newDeliveryToolRigFor(t, deliveryConflictingSDL(), nil)
			rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
				failure = dispatchConflictingTools(ctx, t, rig, port, uncertain)
				return deliveryOutcome("succeeded"), nil
			}
			receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
			if err != nil || failure != nil {
				t.Fatal(err, failure)
			}
			want := map[bool]string{false: stateSucceeded, true: stateIndeterminate}[uncertain]
			if events := rig.behavior(t); len(events) != 6 || rig.state(t, receipt) != want {
				t.Fatalf("%d history events and state %q, want 6 and %q", len(events), rig.state(t, receipt), want)
			}
		})
	}
}

// unresolvedConflictBlocks reports the first effect unknown and requires the
// conflicting dispatch to stay blocked.
func unresolvedConflictBlocks(ctx context.Context, port backend.DeliveryToolActionPort, first, second string) error {
	if unknown, err := port.ReportUnknown(ctx, first, "timeout"); err != nil || !unknown.Accepted {
		return errors.Join(err, errors.New("unknown report refused"))
	}
	if blocked, _ := port.Dispatch(ctx, second); deref(blocked.Refusal) != refuseUnresolved {
		return errors.New("an unresolved effect did not block the conflicting dispatch: " + deref(blocked.Refusal))
	}
	return nil
}

func dispatchConflictingTools(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort, uncertain bool) error {
	t.Helper()
	first, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !first.Admitted {
		return errors.Join(err, errors.New("first admission refused: "+deref(first.Refusal)))
	}
	second, err := port.AdmitWithEvidence(ctx, deliveryToolCall(port, "second"), rig.evidence)
	if err != nil || !second.Admitted {
		return errors.Join(err, errors.New("second admission refused: "+deref(second.Refusal)))
	}
	grant, err := port.Dispatch(ctx, *first.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return errors.Join(err, errors.New("first dispatch refused: "+deref(grant.Refusal)))
	}
	if blocked, _ := port.Dispatch(ctx, *second.ActionInstanceID); deref(blocked.Refusal) != refuseSemanticConflict {
		return errors.New("a conflicting dispatch was not refused: " + deref(blocked.Refusal))
	}
	if uncertain {
		return unresolvedConflictBlocks(ctx, port, grant.ActionInstanceID, *second.ActionInstanceID)
	}
	if completed, completeErr := port.Complete(ctx, grant.ActionInstanceID, deliveryToolOutcome(t, rig.owner, port, grant)); completeErr != nil || !completed.Accepted {
		return errors.Join(completeErr, errors.New("completion refused"))
	}
	next, err := port.Dispatch(ctx, *second.ActionInstanceID)
	if err != nil || !next.Accepted {
		return errors.Join(err, errors.New("the settled conflict still blocks: "+deref(next.Refusal)))
	}
	if completed, completeErr := port.Complete(ctx, next.ActionInstanceID, deliveryToolOutcome(t, rig.owner, port, next)); completeErr != nil || !completed.Accepted {
		return errors.Join(completeErr, errors.New("second completion refused"))
	}
	return nil
}

// deliveryDwellSDL ports Python dwell_payload: a continuous dwell over the
// whole window, observed at the red view.
func deliveryDwellSDL() []string {
	replacements := deliveryTemporalSDL()
	replacements[1] = strings.NewReplacer(
		"        temporal_kind: deadline\n", "        temporal_kind: dwell\n",
		"        event_points: [end, deadline]\n", "        event_points: [start, end]\n",
		"        duration_ref: finish-by-five\n", "        duration_ref: finish-by-five\n        window_ref: finish-by-five\n",
		"event_point: end, evidence_mode: event}", "event_point: start, evidence_mode: continuous, condition_precondition_id: present, observation_boundary_ref: red-view}",
	).Replace(replacements[1])
	for i := 0; i+1 < len(replacements); i += 2 {
		switch replacements[i] {
		case "    observable_refs: [content.briefing]\n":
			replacements[i+1] = strings.Replace(replacements[i+1], "tool_affordances.probe]", "tool_affordances.probe, nodes.web]", 1)
		case "        disclosure_rule: disclosures.briefing.v1\n":
			replacements[i+1] += `      - information_ref: nodes.web
        boundary_class: observable_resource
        disposition: observable
        visibility_basis: Declared condition coverage.
`
		case "temporal_constraints:\n":
			replacements[i+1] = strings.NewReplacer("    constraint_kind: deadline\n", "    constraint_kind: window\n",
				"    end: {tick: 5}\n", "    start: {tick: 0}\n    end: {tick: 5}\n").Replace(replacements[i+1])
		}
	}
	return replacements
}

// dwellProof is the continuous coverage proof of a dwell context in the given mode.
func dwellProof(shared map[string]any, input runtimecontract.ParticipantActionInput, mode string) map[string]any {
	start := maps.Clone(asObject(shared["bound_start"]))
	if mode == "gap" {
		start["tick"] = json.Number("1")
	}
	evidenceMode := "continuous"
	if mode == "sampled" {
		evidenceMode = "sampled"
	}
	return map[string]any{"context": shared, "observation_boundary_address": input.ObservationBoundaryAddress, "evidence_mode": evidenceMode,
		"condition_precondition_id": "present", "evidence_refs": []any{input.ObservationBoundaryEvidenceRefs[0]},
		"coverage": []any{map[string]any{"start": start, "end": shared["bound_end"], "condition_holds": mode != "false"}}}
}

// Python: test_dwell_requires_exact_continuous_coverage_before_dispatch.
func TestRuntimeDeliveryToolDwellRequiresExactContinuousCoverage(t *testing.T) {
	for _, mode := range []string{"valid", "missing", "gap", "false", "sampled"} {
		t.Run(mode, func(t *testing.T) { checkRuntimeDeliveryToolDwellRequiresExactContinuousCoverage(t, mode) })
	}
}

func checkRuntimeDeliveryToolDwellRequiresExactContinuousCoverage(t *testing.T, mode string) {
	t.Helper()
	var failure error
	var granted []runtimecontract.ToolActionReceipt
	rig := newDeliveryToolRigFor(t, deliveryDwellSDL(), nil)
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		granted, failure = dispatchDwell(ctx, t, rig, port, mode)
		return deliveryOutcome("succeeded"), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	if len(granted) != map[bool]int{true: 1}[mode == "valid"] {
		t.Fatalf("%d grants in mode %s", len(granted), mode)
	}
	if mode == "valid" && len(granted[0].Binding.Input().TemporalEvidence) == 0 {
		t.Fatal("the granted binding dropped its dwell proof")
	}
	requireValidDeliverySnapshot(t, rig)
	events := rig.behavior(t)
	assessments := asList(events[len(events)-1]["temporal_assessments"])
	if len(assessments) == 0 || (asObject(assessments[0])["status"] == "met") != (mode == "valid") {
		t.Fatalf("terminal assessment %v in mode %s", assessments, mode)
	}
}

func dispatchDwell(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort, mode string) ([]runtimecontract.ToolActionReceipt, error) {
	t.Helper()
	decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !decision.Admitted {
		return nil, errors.Join(err, errors.New("tool admission refused: "+deref(decision.Refusal)))
	}
	input := decision.Binding.Input()
	shared := asObject(asObject(input.TemporalContexts[0].Document())["shared_time"])
	var proofs []admission.Fragment
	if mode != "missing" {
		proof, proofErr := admission.AdmitFragment(rig.owner.validator, admission.ParticipantTemporalEvidence, dwellProof(shared, input, mode), snapshotLimits())
		if proofErr != nil {
			return nil, proofErr
		}
		proofs = append(proofs, proof)
	}
	receipt, err := port.DispatchWithEvidence(ctx, *decision.ActionInstanceID, proofs)
	if err != nil || receipt.Accepted != (mode == "valid") {
		return nil, errors.Join(err, errors.New("dwell dispatch acceptance differs from the reference: "+deref(receipt.Refusal)))
	}
	if again, againErr := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence); againErr != nil || !sameDecision(again, decision) {
		return nil, errors.New("the admission retry changed after dispatch")
	}
	if !receipt.Accepted {
		return nil, nil
	}
	if completed, completeErr := port.Complete(ctx, receipt.ActionInstanceID, deliveryToolOutcome(t, rig.owner, port, receipt)); completeErr != nil || !completed.Accepted {
		return nil, errors.Join(completeErr, errors.New("completion refused"))
	}
	return []runtimecontract.ToolActionReceipt{receipt}, nil
}

func requireValidDeliverySnapshot(t *testing.T, rig *deliveryToolRig) {
	t.Helper()
	raw, err := json.Marshal(rig.store.snapshot.Snapshot)
	if err != nil || rig.owner.validator.CheckPortable("runtime-snapshot-v1", raw, snapshotLimits()) != nil {
		t.Fatal("the recorded delivery tool history is not a valid snapshot")
	}
}

// deliveryToolTransform is a policy transformation of the admitted tool
// action. It derives the governed action from the request that the cut
// resolver saw, as Python resolve_operation derives it from the carrier.
type deliveryToolTransform struct {
	rig    *deliveryToolRig
	change func(*runtimecontract.ParticipantActionInput)

	governed runtimecontract.ParticipantActionRequest
	result   admission.Fragment
}

func (x *deliveryToolTransform) resolve(intent CrossingIntent, answer *CrossingResolution) error {
	subject := asObject(intent.Subject.Document())
	if subject[keySubjectKind] != "participant-action-admission" || x.result != nil && sameWire(subject, x.result.Document()) {
		return nil
	}
	input := x.rig.resolver.admitted.Input()
	x.change(&input)
	governed, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		return err
	}
	wire, err := admissionWire(governed)
	if err != nil {
		return err
	}
	digest, err := commitmentOf(wire)
	if err != nil {
		return err
	}
	result := maps.Clone(subject)
	result[keySubjectDigest], result[keySubjectRef] = digest, textOf(subject[keySubjectRef])+":governed"
	if x.result, err = admission.AdmitFragment(x.rig.owner.validator, admission.CrossingSubject, result, snapshotLimits()); err != nil {
		return err
	}
	x.governed = governed
	answer.RequiredOperation = new("transformation")
	answer.Transformation = &CrossingTransformation{ResultSubject: x.result, RuleRef: "rule:tool-evidence", RuleRevision: "1",
		ResultMarkingRefs: slices.Clone(intent.ObjectMarkingRefs)}
	return nil
}

//nolint:ireturn // The fixture implements the runtime transformation interface.
func (f *deliveryToolPolicy) TransformAction(context.Context, CrossingIntent, admission.Fragment, runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error) {
	if f.transform == nil || f.transform.governed == nil {
		return nil, errors.New("no transformation was resolved")
	}
	return f.transform.governed, nil
}

// Python: test_transformation_preserves_child_identity_and_returns_exact_binding.
func TestRuntimeDeliveryToolTransformationPreservesChildIdentity(t *testing.T) {
	for _, replaceIdentity := range []bool{false, true} {
		t.Run(map[bool]string{false: "same-identity", true: "replaced-identity"}[replaceIdentity], func(t *testing.T) {
			var failure error
			rig := newDeliveryToolRigFor(t, deliveryToolSDL(), nil)
			requireType[*deliveryToolPolicy](t, rig.owner.crossing).transform = &deliveryToolTransform{rig: rig, change: func(input *runtimecontract.ParticipantActionInput) {
				input.EvidenceRefs = slices.Clone(input.ObservationBoundaryEvidenceRefs[:1])
				if replaceIdentity {
					input.ActionInstanceID += "-derived"
				}
			}}
			rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
				failure = transformedTool(ctx, t, rig, port, replaceIdentity)
				return deliveryOutcome("succeeded"), nil
			}
			if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
				t.Fatal(err, failure)
			}
			if recorded := len(rig.behavior(t)) != 0; recorded == replaceIdentity {
				t.Fatalf("history recorded %v with a replaced identity %v", recorded, replaceIdentity)
			}
		})
	}
}

func transformedTool(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort, replaceIdentity bool) error {
	t.Helper()
	decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if replaceIdentity {
		if decision.Admitted || err == nil && deref(decision.Refusal) != refuseAuthorityDenied {
			return errors.Join(err, errors.New("a replaced identity was not refused as authority denied: "+deref(decision.Refusal)))
		}
		return nil
	}
	if err != nil || !decision.Admitted {
		return errors.Join(err, errors.New("transformed admission refused: "+deref(decision.Refusal)))
	}
	if input := decision.Binding.Input(); !slices.Equal(input.EvidenceRefs, input.ObservationBoundaryEvidenceRefs[:1]) {
		return errors.New("the decision did not return the governed binding")
	}
	grant, err := port.Dispatch(ctx, *decision.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return errors.Join(err, errors.New("transformed dispatch refused: "+deref(grant.Refusal)))
	}
	if same, sameErr := sameAdmission(grant.Binding, decision.Binding); sameErr != nil || !same {
		return errors.New("the grant changed the governed binding")
	}
	completed, err := port.Complete(ctx, grant.ActionInstanceID, deliveryToolOutcome(t, rig.owner, port, grant))
	if err != nil || !completed.Accepted {
		return errors.Join(err, errors.New("transformed completion refused"))
	}
	return nil
}

// Python: test_crossing_resolver_cannot_rewrite_runtime_owned_temporal_bounds.
// A Go resolver cannot alias the carrier, so the rewrite comes as a policy
// transformation of the shared-time bounds.
func TestRuntimeDeliveryToolResolverCannotRewriteTemporalBounds(t *testing.T) {
	var failure error
	rig := newDeliveryToolRigFor(t, deliveryTemporalSDL(), nil)
	rewrite := &deliveryToolTransform{rig: rig}
	requireType[*deliveryToolPolicy](t, rig.owner.crossing).transform = rewrite
	rewrite.change = func(input *runtimecontract.ParticipantActionInput) {
		document, err := transportObject(input.TemporalContexts[0].Document())
		if err != nil {
			failure = err
			return
		}
		shared := asObject(document["shared_time"])
		asObject(shared[keyBinding])["end"] = map[string]any{"tick": json.Number("1000")}
		asObject(shared["bound_end"])["tick"] = json.Number("1000")
		rewritten, err := admission.AdmitFragment(rig.owner.validator, admission.ParticipantTemporalContext, document, snapshotLimits())
		if err != nil {
			failure = err
			return
		}
		input.TemporalContexts = []admission.Fragment{rewritten}
	}
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
		if decision.Admitted {
			failure = errors.Join(err, errors.New("a rewritten temporal bound was admitted"))
		}
		return deliveryOutcome("succeeded"), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	if rewrite.governed == nil {
		t.Fatal("the policy did not resolve the rewrite")
	}
	if events := rig.behavior(t); len(events) != 0 {
		t.Fatalf("a refused rewrite recorded history %v", events)
	}
}

// lostToolAckStore loses the acknowledgement of one committed tool transition in the given state.
type lostToolAckStore struct {
	provider.AtomicStore

	state string
	lost  bool
}

func (s *lostToolAckStore) CommitParticipantTransition(ctx context.Context, transition provider.Transition) (provider.SnapshotState, error) {
	state, err := s.AtomicStore.CommitParticipantTransition(ctx, transition)
	recorded, _ := transition.Record.Status().State.Value()
	if err == nil && !s.lost && deliveryToolChild(transition.Record) && string(recorded) == s.state {
		s.lost = true
		return provider.SnapshotState{}, errors.New("synthetic lost acknowledgement")
	}
	return state, err
}

// Python: test_lost_completion_ack_reconciles_once_without_duplicate_history.
// completeDeliveryToolTwice admits, dispatches and completes one tool action,
// then sends the same completion again. It gives the invocation status and
// the first failure.
func completeDeliveryToolTwice(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort) (string, error) {
	t.Helper()
	decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !decision.Admitted {
		return "failed", errors.Join(err, errors.New("tool admission refused"))
	}
	grant, err := port.Dispatch(ctx, *decision.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return "failed", errors.Join(err, errors.New("dispatch refused"))
	}
	outcome := deliveryToolOutcome(t, rig.owner, port, grant)
	var failure error
	for range 2 {
		if completed, completeErr := port.Complete(ctx, grant.ActionInstanceID, outcome); completeErr != nil || !completed.Accepted {
			failure = errors.Join(completeErr, errors.New("completion was not reconciled"))
		}
	}
	return "succeeded", failure
}

func TestRuntimeLostDeliveryToolCompletionAckReconcilesOnce(t *testing.T) {
	var failure error
	rig := newDeliveryToolRigFor(t, deliveryToolSDL(), nil)
	store := &lostToolAckStore{AtomicStore: rig.owner.store, state: stateSucceeded}
	rig.owner.store = store
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		var status string
		status, failure = completeDeliveryToolTwice(ctx, t, rig, port)
		return deliveryOutcome(status), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	if events := rig.behavior(t); !store.lost || len(events) != 3 {
		t.Fatalf("lost acknowledgement %v left %d history events", store.lost, len(events))
	}
}

// Python: test_lost_dwell_dispatch_ack_retains_proofs_and_settles_unknown_once.
// Python refuses the grant after the lost acknowledgement. The Go owner
// confirms the durable commit (confirmCommit) and grants the dispatch. The
// defect case is the same: the running child keeps its proof and settles
// as indeterminate exactly once.
func TestRuntimeLostDwellDispatchAckRetainsProofsAndSettlesUnknownOnce(t *testing.T) {
	var failure error
	var child string
	rig := newDeliveryToolRigFor(t, deliveryDwellSDL(), nil)
	store := &lostToolAckStore{AtomicStore: rig.owner.store, state: stateRunning}
	rig.owner.store = store
	rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
		if err != nil || !decision.Admitted {
			failure = errors.Join(err, errors.New("tool admission refused"))
			return deliveryOutcome("failed"), nil
		}
		child = *decision.ActionInstanceID
		input := decision.Binding.Input()
		proof, err := admission.AdmitFragment(rig.owner.validator, admission.ParticipantTemporalEvidence,
			dwellProof(asObject(asObject(input.TemporalContexts[0].Document())["shared_time"]), input, "valid"), snapshotLimits())
		if err != nil {
			failure = err
			return deliveryOutcome("failed"), nil //nolint:nilerr // The fake reports the failure as a failed outcome.
		}
		if receipt, dispatchErr := port.DispatchWithEvidence(ctx, child, []admission.Fragment{proof}); dispatchErr != nil || !receipt.Accepted {
			failure = errors.Join(dispatchErr, errors.New("a confirmed dispatch commit was not granted"))
		}
		return deliveryOutcome("succeeded"), nil
	}
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	record := rig.store.records[child]
	state, _ := record.Status().State.Value()
	events := rig.behavior(t)
	if !store.lost || state != stateIndeterminate || len(events) != 3 || asObject(events[2]["invocation_tool_context"])["settlement"] != toolIndeterminate {
		t.Fatalf("child %q with %d history events %v", state, len(events), events)
	}
	payload, err := toolPayload(provider.OperationData(record).ParticipantResult)
	if err != nil || len(asList(asObject(asObject(payload[keyDeliveryTool])[keyAdmission])[keyTemporalEvidence])) == 0 {
		t.Fatalf("the settled child dropped its dwell proof: %v", err)
	}
}

// failingToolClaimStore fails one claim of a tool child, before or after the claim commits.
type failingToolClaimStore struct {
	provider.AtomicStore

	afterCommit, failed bool
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (s *failingToolClaimStore) ClaimRecord(ctx context.Context, candidate provider.OperationRecord, options provider.ClaimOptions) (provider.OperationRecord, error) {
	if s.failed || !deliveryToolChild(candidate) {
		return s.AtomicStore.ClaimRecord(ctx, candidate, options)
	}
	s.failed = true
	if s.afterCommit {
		if _, err := s.AtomicStore.ClaimRecord(ctx, candidate, options); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("synthetic admission acknowledgement failure")
}

// Python: test_admission_store_failure_never_leaves_an_untracked_live_child.
func TestRuntimeDeliveryToolAdmissionStoreFailureLeavesNoLiveChild(t *testing.T) {
	for _, afterCommit := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-commit", true: "after-commit"}[afterCommit], func(t *testing.T) {
			var failure error
			rig := newDeliveryToolRigFor(t, deliveryToolSDL(), nil)
			store := &failingToolClaimStore{AtomicStore: rig.owner.store, afterCommit: afterCommit}
			rig.owner.store = store
			rig.runtime.script = func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
				decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
				if decision.Admitted != afterCommit {
					failure = errors.Join(err, fmt.Errorf("admitted %v after a claim failure with commit %v (refusal %q)", decision.Admitted, afterCommit, deref(decision.Refusal)))
				}
				return deliveryOutcome("succeeded"), nil
			}
			if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
				t.Fatal(err, failure)
			}
			states := deliveryToolStates(rig.store)
			if events := rig.behavior(t); !store.failed || len(events) != map[bool]int{false: 0, true: 3}[afterCommit] || states[stateAccepted]+states[stateRunning] != 0 {
				t.Fatalf("%d history events and record states %v", len(events), states)
			}
		})
	}
}

// blockedCutFixture holds the cut resolver until the test releases it.
type blockedCutFixture struct {
	*deliveryCutFixture

	entered, release chan struct{}
}

func (b *blockedCutFixture) ResolveInvocationCut(ctx context.Context, invocation binding.ParticipantDeliveryInvocationContextV1,
	request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (LiveCut, error) {
	close(b.entered)
	<-b.release
	return b.deliveryCutFixture.ResolveInvocationCut(ctx, invocation, request, snapshot)
}

// Python: test_timeout_revokes_a_child_waiting_on_foreign_authority.
func TestRuntimeDeliveryTimeoutRevokesAChildWaitingOnForeignAuthority(t *testing.T) {
	var port backend.DeliveryToolActionPort
	var answers []runtimecontract.ToolActionDecision
	finished := make(chan struct{})
	rig := newDeliveryToolRigFor(t, deliveryToolSDL(), nil)
	blocked := &blockedCutFixture{deliveryCutFixture: rig.resolver, entered: make(chan struct{}), release: make(chan struct{})}
	rig.owner.delivery.resolver = blocked
	// The budget outlasts the path to the resolver under the race detector.
	rig.owner.supervision.Execution, rig.owner.supervision.Admission = 10*time.Second, time.Minute
	rig.runtime.script = func(ctx context.Context, active backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		defer close(finished)
		port = active
		decision, _ := active.AdmitWithEvidence(ctx, deliveryToolRequest(active), rig.evidence)
		answers = append(answers, decision)
		return deliveryOutcome("succeeded"), nil
	}
	receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
	released := false
	release := func() {
		if !released {
			released = true
			close(blocked.release)
		}
	}
	defer release()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocked.entered:
	default:
		t.Fatalf("the child never waited on the cut resolver: state %q, %d calls, %v, answers %v", rig.state(t, receipt), rig.runtime.calls, rig.runtime.err, answers)
	}
	if state := rig.state(t, receipt); state != stateIndeterminate || !port.Closed() {
		t.Fatalf("timed-out invocation %q with an open port %v", state, !port.Closed())
	}
	release()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("the released child did not finish")
	}
	if len(answers) != 1 || answers[0].Admitted {
		t.Fatalf("the revoked child was admitted: %v", answers)
	}
	if events := rig.behavior(t); len(events) != 0 {
		t.Fatalf("the revoked child recorded history %v", events)
	}
}

// Python: test_shared_time_plan_requires_the_installed_exact_delivery_driver.
func TestRuntimeSharedTimePlanRequiresTheInstalledDeliveryDriver(t *testing.T) {
	owner, _, plan := plannerRuntimeConfigured(t, directedDeliverySource(t, deliveryTemporalSDL()...), func(manifest *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, manifest, components)
		withParticipantRuntime(t, manifest)
		supportDeliveryTools(t, manifest, nil)
		component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
		if err != nil {
			t.Fatal(err)
		}
		components.Participant = component
	})
	if _, err := owner.RegisterPlannerProducedPlan(t.Context(), plan); !isTemporalDriverRefusal(err) {
		t.Fatalf("a shared-time plan without a driver was registered: %v", err)
	}
	rig := newDeliveryToolRigFor(t, deliveryTemporalSDL(), nil)
	if err := rig.owner.requireTemporalDrivers(rig.model); err != nil {
		t.Fatalf("the installed delivery driver did not drive the shared-time action: %v", err)
	}
	if actions := rig.owner.deliveryToolDriverActions(rig.model); !slices.Equal(actions, []string{deliveryToolAction}) {
		t.Fatalf("driver actions %v", actions)
	}
	rig.owner.delivery = nil
	if err := rig.owner.requireTemporalDrivers(rig.model); !isTemporalDriverRefusal(err) {
		t.Fatalf("a removed driver still drove the shared-time action: %v", err)
	}
}

// Python: test_plan_refuses_a_delivery_relation_the_port_cannot_execute.
func TestRuntimePlanRefusesADeliveryRelationThePortCannotExecute(t *testing.T) {
	t.Run("participant", func(t *testing.T) {
		rig := newDeliveryToolRigFor(t, deliveryTemporalSDL(), nil)
		model := compiledDeliverySource(t, directedDeliverySource(t, deliveryOtherParticipantSDL()...))
		installed, err := NewInjectDeliveryBinding(model, rig.resolver)
		if err != nil {
			t.Fatal(err)
		}
		rig.owner.delivery, _ = installed.(*injectDeliveryInstallation)
		_, selection := deliveryImplementation(t)
		raw, _, err := processor.ParticipantInvocationTools(model, "participant.behavior-specification.red-briefing", textOf(selection["manifest_ref"]), new(int64(4)), 2)
		var bindings []invocationToolBinding
		if err != nil || json.Unmarshal(raw, &bindings) != nil || len(bindings) != 1 || slices.Contains(bindings[0].Participants, directedParticipant) {
			t.Fatalf("the variant did not compile a relation for the other participant only: %v %s", err, raw)
		}
		if actions := rig.owner.deliveryToolDriverActions(model); len(actions) != 0 {
			t.Fatalf("an unreachable participant left driver actions %v", actions)
		}
		if err = rig.owner.requireTemporalDrivers(model); !isTemporalDriverRefusal(err) {
			t.Fatalf("an unreachable relation was driven: %v", err)
		}
	})
	t.Run("ambiguous-offer", func(t *testing.T) {
		rig := newDeliveryToolRigFor(t, deliveryTemporalSDL(), nil)
		supportDeliveryTools(t, &rig.owner.target.manifest, func(document map[string]any) {
			offers, _ := document["execution_bindings"].([]any)
			duplicate := maps.Clone(asObject(offers[0]))
			duplicate["binding_id"] = "overlapping-offer"
			document["execution_bindings"] = append(offers, duplicate)
		})
		if actions := rig.owner.deliveryToolDriverActions(rig.model); len(actions) != 0 {
			t.Fatalf("an ambiguous offer left driver actions %v", actions)
		}
		if err := rig.owner.requireTemporalDrivers(rig.model); !isTemporalDriverRefusal(err) {
			t.Fatalf("an ambiguous offer was driven: %v", err)
		}
	})
}

// deliveryOtherParticipantSDL ports the Python "participant" case: the
// probe affordance reaches only another participant of the specification.
func deliveryOtherParticipantSDL() []string {
	replacements := deliveryTemporalSDL()
	for i := 0; i+1 < len(replacements); i += 2 {
		switch replacements[i] {
		case "    observation_boundaries: [red-view]\nbehavior_specifications:":
			replacements[i+1] = strings.Replace(replacements[i+1], "\nbehavior_specifications:", `
  other-agent:
    affiliations: [red-team]
    observation_boundaries: [red-view]
    actions: [probe]
    authority_anchors: [entities.red-team]
    operating_scope: [nodes.web]
behavior_specifications:`, 1)
		case "    observation_boundary_refs: [red-view]\n    participant_inject_deliveries:":
			replacements[i+1] = strings.Replace(replacements[i+1], "observation_boundary_refs: [red-view]}", "observation_boundary_refs: [red-view], participant_refs: [other-agent]}", 1)
		}
	}
	return append(replacements, "    participant_refs: [red-agent]\n", "    participant_refs: [red-agent, other-agent]\n")
}

func isTemporalDriverRefusal(err error) bool {
	return isFaultCode(err, "runtime-participant-temporal-driver-unsupported")
}
