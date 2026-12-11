package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlUnorderedRequiredWritersCannotCommitOrDispatch(t *testing.T) {
	owner := governedProductionTestOwner(t)
	identity, request, policy, component := prepareGovernedTestAction(t, owner, "", nil)
	owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
	resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
		retainMonitorResult: true,
		stateProposals:      map[string]string{"fact": "state-fact", "rule": "state-rule"},
	})
	close(resolver.release)
	receipt, err := owner.Submit(t.Context(), identity, request)
	if err != nil {
		t.Fatal(err)
	}
	checkGovernedCut(t, component, receipt, "", stateFailed, 0, 2)
	checkUnorderedStateProposals(t, resolver.witness.snapshot.AuthorizedStateProposals)
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	if len(history[governedTestParticipant]) != 0 {
		t.Fatal("competing state proposals left a committed evaluation")
	}
}

func TestRuntimeControlParentRefusalRetainsOnlyEvaluationState(t *testing.T) {
	for _, disposition := range []string{policyDeny, policyWithhold} {
		t.Run(disposition, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, policy, backend := prepareGovernedTestAction(t, owner, "", nil)
			owner.crossing = &disjointCrossingPolicy{governedTestPolicy: policy}
			resolver := installLiveAdviceFixture(t, owner, liveAdviceOptions{
				retainMonitorResult: true,
				stateProposals:      map[string]string{"fact": "state-tentative", "rule": "state-on-release"},
				configureStages: func(stage *controlStageCut, fixture *controlStageFixture) {
					rule := stage.installed.Stages["rule"]
					rule.CommitOn = new("parent-release")
					stage.installed.Stages["rule"] = rule
					controlChild(fixture.results["rule"], keyPayload)[keyDisposition] = disposition
				},
			})
			close(resolver.release)
			receipt, err := owner.Submit(t.Context(), identity, request)
			if err != nil {
				t.Fatal(err)
			}
			checkGovernedCut(t, backend, receipt, "", stateFailed, 0, 2)
			evaluation := committedGovernedEvaluation(t, owner, disposition)
			proposals := controlIndexedRows(evaluation["state_proposals"], keyInvocationID)
			invocations := controlList(evaluation["invocations"])
			fact, _ := invocations[0].(map[string]any)
			proposal := proposals[controlText(fact, keyInvocationID)]
			rule := controlIndexedRows(evaluation["results"], keySlotID)["rule"]
			if len(proposals) != 1 || proposal["commit_on"] != evaluationDomain || controlChild(proposal, "after")["ref"] != "state-tentative" ||
				controlChild(rule, "next_provider_state")["ref"] != "state-on-release" {
				t.Fatal("parent refusal did not retain only the evaluation-phase state proposal")
			}
		})
	}
}

func committedGovernedEvaluation(t *testing.T, owner *runtimeOwner, disposition string) map[string]any {
	t.Helper()
	snapshot, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ := snapshot.Snapshot.ParticipantControlEvaluationHistory.Value()
	rows := history[governedTestParticipant]
	if len(rows) != 1 {
		t.Fatalf("committed %d evaluations, want 1", len(rows))
	}
	evaluation, err := transportObject(rows[0])
	if err != nil || controlChild(evaluation, "composition")[keyDisposition] != disposition {
		t.Fatalf("expected disposition %q, got %v: %v", disposition, controlChild(evaluation, "composition")[keyDisposition], err)
	}
	return evaluation
}

func checkUnorderedStateProposals(t *testing.T, proposals map[string][]byte) {
	t.Helper()
	if len(proposals) != 2 {
		t.Fatalf("expected two independently authorized proposals, got %d", len(proposals))
	}
	writers := make(map[string]map[string]any, len(proposals))
	for _, raw := range proposals {
		proposal, err := transportObject(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		writers[controlText(controlChild(proposal, "after"), "ref")] = proposal
	}
	fact, rule := writers["state-fact"], writers["state-rule"]
	if fact == nil || rule == nil || !sameWire(fact["scope"], rule["scope"]) || !sameWire(fact["before"], rule["before"]) ||
		fact["predecessor_invocation_id"] != nil || rule["predecessor_invocation_id"] != nil {
		t.Fatal("the two required stages did not propose independent writes from the same state and scope")
	}
}

func TestRuntimeControlStageUsesTentativeStateOnlyFromItsDeclaredPredecessor(t *testing.T) {
	owner, _ := emptyOwner(t)
	stage, fixture, cut := controlReferenceStages(t, owner)
	configureStateWritingStages(t, owner, &stage, fixture)
	rows, err := owner.evaluateControlStages(t.Context(), &stage)
	if err != nil {
		t.Fatal(err)
	}
	first, later := stage.outputs["fact"], stage.outputs["rule"]
	input := controlChild(later.call, "state_input")
	if input["source"] != "tentative" || input["predecessor_invocation_id"] != first.call[keyInvocationID] ||
		!sameWire(input["state"], first.result["next_provider_state"]) {
		t.Fatal("later provider stage lost the predecessor's tentative state")
	}
	built, err := buildControlV2(stage, cut, rows, policyPermit)
	if err != nil || len(controlList(built.document["state_proposals"])) != 2 {
		t.Fatalf("eligible evaluation did not propose the serial update: %v", err)
	}
	built, err = buildControlV2(stage, cut, rows, policyDeny)
	if err != nil || len(controlList(built.document["state_proposals"])) != 1 {
		t.Fatalf("denied parent did not discard its parent-release update: %v", err)
	}

	stage, fixture, _ = controlReferenceStages(t, owner)
	configureStateWritingStages(t, owner, &stage, fixture)
	fixture.results["fact"]["next_provider_state"] = nil
	if _, err := owner.evaluateControlStages(t.Context(), &stage); err != nil || len(fixture.calls) != 2 || stage.outputs["rule"].result[keyStatus] != controlMissing {
		t.Fatalf("provider ran without a declared tentative state: %v, calls %v", err, fixture.calls)
	}
}

func configureStateWritingStages(t *testing.T, owner *runtimeOwner, stage *controlStageCut, fixture *controlStageFixture) {
	t.Helper()
	rule := stage.slots["rule"]
	rule["dependencies"] = append(controlList(rule["dependencies"]), map[string]any{keySlotID: "fact", keyKind: "ifc-fact"})
	first, last := stage.installed.Stages["fact"], stage.installed.Stages["rule"]
	first.CommitOn, last.CommitOn, last.StatePredecessorSlotID = new(evaluationDomain), new("parent-release"), new("fact")
	stage.installed.Stages["fact"], stage.installed.Stages["rule"] = first, last
	fixture.results["fact"]["next_provider_state"] = witnessReference("provider-state", "state-tentative-first", controlWitnessDigest)
	fixture.results["rule"]["next_provider_state"] = witnessReference("provider-state", "state-tentative-last", controlWitnessDigest)
	digest, err := commitmentOf(stage.document["selection"])
	if err != nil {
		t.Fatal(err)
	}
	controlChild(stage.document, "applicability")["selection_digest"] = digest
	stage.request, err = admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, stage.document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
}
